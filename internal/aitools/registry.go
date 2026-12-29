// Package aitools provides the read-only tool registry used by the admin assistant.
//
// Every tool in this package is read-only, runs against the signed-in admin's active
// organization, and returns only explicit allowlisted fields. Raw model rows may contain
// password hashes, TOTP secrets, API key hashes, SMTP passwords, webhook signing keys,
// OIDC client secret hashes and webhook payload/response bodies; those fields must never
// be copied into a tool DTO.
package aitools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/google/uuid"
)

const (
	toolExecutionTimeout = 10 * time.Second
	maxToolResultBytes   = 32 * 1024
)

type toolFunc func(ctx context.Context, organizationID, adminID uuid.UUID, args json.RawMessage) (any, error)

type toolSpec struct {
	definition ai.ToolDefinition
	run        toolFunc
}

// Registry implements the assistant ToolRegistry with read-only, organization-scoped tools.
type Registry struct {
	reader     Reader
	writer     *GormWriter
	docs       *docsIndex
	docsErr    error
	order      []string
	specs      map[string]toolSpec
	writeOrder []string
	writes     map[string]writeToolSpec
}

func NewRegistry(reader Reader) *Registry {
	return newRegistry(reader, nil)
}

// NewRegistryWithWriter enables the allowlisted write tools. Without a writer only the
// read-only catalog is exposed.
func NewRegistryWithWriter(reader Reader, writer *GormWriter) *Registry {
	return newRegistry(reader, writer)
}

func newRegistry(reader Reader, writer *GormWriter) *Registry {
	r := &Registry{reader: reader, writer: writer, specs: make(map[string]toolSpec), writes: make(map[string]writeToolSpec)}
	r.docs, r.docsErr = loadDocs()
	r.registerDocsTools()
	r.registerReadTools()
	r.registerOperationsTools()
	if writer != nil {
		r.registerWriteTools()
	}
	return r
}

func (r *Registry) add(name, description string, properties map[string]any, required []string, run toolFunc) {
	params := objectSchema(properties, required...)
	r.specs[name] = toolSpec{
		definition: ai.ToolDefinition{Name: name, Description: description, Parameters: params},
		run:        run,
	}
	r.order = append(r.order, name)
}

// Definitions returns the tool catalog in a stable registration order.
func (r *Registry) Definitions() []ai.ToolDefinition {
	out := make([]ai.ToolDefinition, 0, len(r.order)+len(r.writeOrder))
	for _, name := range r.order {
		out = append(out, r.specs[name].definition)
	}
	for _, name := range r.writeOrder {
		out = append(out, r.writes[name].definition)
	}
	return out
}

// Execute runs one tool call, bounds its runtime and result size, and wraps the JSON in
// tool_data delimiters so the model treats it as data rather than instructions.
func (r *Registry) Execute(ctx context.Context, call ai.ToolCall, organizationID, adminID uuid.UUID) (string, error) {
	if _, isWrite := r.writes[call.Name]; isWrite {
		return "", errors.New("write tools must be proposed and confirmed")
	}
	spec, ok := r.specs[call.Name]
	if !ok {
		return "", fmt.Errorf("unknown tool %q", call.Name)
	}
	if organizationID == uuid.Nil {
		return "", errors.New("active organization is required")
	}
	tctx, cancel := context.WithTimeout(ctx, toolExecutionTimeout)
	defer cancel()
	value, err := spec.run(tctx, organizationID, adminID, call.Arguments)
	if err != nil {
		return "", err
	}
	payload, err := encodeToolResult(value)
	if err != nil {
		return "", err
	}
	return payload, nil
}

func encodeToolResult(value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", errors.New("tool result could not be encoded")
	}
	if len(payload) > maxToolResultBytes {
		return "", errors.New("tool result exceeds size limit")
	}
	return "<tool_data>\n" + string(payload) + "\n</tool_data>", nil
}

func decodeArgs(raw json.RawMessage, out any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("invalid tool arguments")
	}
	return nil
}

func objectSchema(properties map[string]any, required ...string) json.RawMessage {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	raw, _ := json.Marshal(schema)
	return raw
}

func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intProp(description string, minimum, maximum int) map[string]any {
	return map[string]any{"type": "integer", "description": description, "minimum": minimum, "maximum": maximum}
}

func enumProp(description string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": values}
}

// decodeOptionalUUID parses an optional UUID string and returns nil for empty input.
func decodeOptionalUUID(raw string) (*uuid.UUID, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid UUID")
	}
	return &id, nil
}
