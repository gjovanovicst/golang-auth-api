package aitools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/google/uuid"
)

func TestWriteToolCatalogAndSecretFieldRejection(t *testing.T) {
	r := NewRegistryWithWriter(nil, NewGormWriter(nil, nil))
	want := []string{
		"update_application", "create_ip_rule", "delete_ip_rule", "unlock_user",
		"create_role", "create_tenant", "update_email_type", "add_email_suppression",
		"delete_email_suppression", "update_setting", "update_oidc_client",
		"toggle_webhook_endpoint", "set_audit_retention",
	}
	defs := map[string]ai.ToolDefinition{}
	for _, def := range r.Definitions() {
		defs[def.Name] = def
	}
	for _, name := range want {
		if !r.IsWriteTool(name) {
			t.Errorf("%s is not a write tool", name)
		}
		def, ok := defs[name]
		if !ok {
			t.Errorf("%s missing from definitions", name)
			continue
		}
		if def.Description == "" {
			t.Errorf("%s has no description", name)
		}
		lower := strings.ToLower(string(def.Parameters))
		for _, forbidden := range []string{"password", "client_secret", "smtp_password", "sendgrid", "webhook_secret", "totp", "recovery_code", "api_key"} {
			if strings.Contains(lower, forbidden) {
				t.Errorf("%s schema contains forbidden secret field %q", name, forbidden)
			}
		}
	}
	if !r.IsWriteTool("add_email_suppression") || r.IsWriteTool("list_tenants") {
		t.Fatal("write/read classification is wrong")
	}

	org := uuid.New()
	call := ai.ToolCall{Name: "add_email_suppression", Arguments: json.RawMessage(`{"app_id":"` + uuid.NewString() + `","email":"a@example.com","reason":"manual","smtp_password":"leak"}`)}
	if _, err := r.ProposeWrite(context.Background(), call, uuid.New(), org, uuid.New(), "sess"); err == nil {
		t.Fatal("secret argument field was accepted")
	}
	call = ai.ToolCall{Name: "add_email_suppression", Arguments: json.RawMessage(`{"app_id":"` + uuid.NewString() + `","email":"a@example.com","reason":"manual"}`)}
	proposal, err := r.ProposeWrite(context.Background(), call, uuid.New(), org, uuid.New(), "sess")
	if err != nil {
		t.Fatalf("valid proposal rejected: %v", err)
	}
	if proposal.Summary == "" || proposal.Target == "" || !json.Valid(proposal.Args) {
		t.Fatalf("incomplete proposal: %+v", proposal)
	}
	if _, err := r.Execute(context.Background(), call, org, uuid.New()); err == nil {
		t.Fatal("write tool executed directly instead of requiring confirmation")
	}
}

func TestDestructiveWriteRequiresTypedConfirmation(t *testing.T) {
	r := NewRegistryWithWriter(nil, NewGormWriter(nil, nil))
	org := uuid.New()
	call := ai.ToolCall{Name: "delete_ip_rule", Arguments: json.RawMessage(`{"rule_id":"` + uuid.NewString() + `"}`)}
	proposal, err := r.ProposeWrite(context.Background(), call, uuid.New(), org, uuid.New(), "sess")
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if !proposal.RequiresTypedConfirmation || proposal.ConfirmationWord != "DELETE" {
		t.Fatalf("destructive proposal is not typed-confirm: %+v", proposal)
	}
}
