package ai

import (
	"context"
	"encoding/json"
	"time"
)

// Event types emitted by Provider.StreamChat.
const (
	EventDelta    = "delta"
	EventToolCall = "tool_call"
	EventUsage    = "usage"
	EventDone     = "done"
)

// ImageAttachment is one image supplied with a user message. Data is raw image bytes; the
// provider adapter encodes it for the wire format. Images are not persisted by the assistant.
type ImageAttachment struct {
	MIME string
	Data []byte
}

// ChatMessage is one provider-neutral conversation message.
type ChatMessage struct {
	Role       string // system, user, assistant, tool
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
	Images     []ImageAttachment
}

// ToolCall is a model-requested tool invocation.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// ToolDefinition describes a callable tool to the provider.
type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema object
}

// ChatRequest is one provider-neutral chat/tool-loop request.
type ChatRequest struct {
	Messages    []ChatMessage
	Tools       []ToolDefinition
	MaxTokens   int
	Temperature *float64
	Stream      bool
}

// Usage reports provider token accounting.
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// StreamEvent is emitted to the caller while a stream is consumed.
type StreamEvent struct {
	Type         string
	Text         string
	ToolCall     *ToolCall
	Usage        *Usage
	Model        string
	FinishReason string
}

// Provider is a streaming chat + tool-calling provider adapter.
type Provider interface {
	Name() string
	StreamChat(ctx context.Context, req ChatRequest, emit func(StreamEvent) error) error
	// TestConnection performs a minimal provider request and returns the reported model.
	TestConnection(ctx context.Context) (model string, err error)
}

// ProviderConfig is the resolved provider configuration (secrets included server-side).
type ProviderConfig struct {
	Provider        string
	BaseURL         string
	Model           string
	APIKey          string
	APIVersion      string
	MaxOutputTokens int
	Temperature     float64
	TimeoutSeconds  int
}

// ProviderError is a sanitized provider failure (never contains the API key).
type ProviderError struct {
	Status  int
	Message string
}

func (e *ProviderError) Error() string {
	if e.Status > 0 {
		return "AI provider error (HTTP " + itoa(e.Status) + "): " + e.Message
	}
	return "AI provider error: " + e.Message
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Timeout returns the effective request timeout.
func (c ProviderConfig) Timeout() time.Duration {
	seconds := c.TimeoutSeconds
	if seconds <= 0 {
		seconds = 60
	}
	return time.Duration(seconds) * time.Second
}
