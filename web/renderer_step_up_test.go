package web

import (
	"strings"
	"testing"
)

func TestStepUpTemplates(t *testing.T) {
	stepUp := renderTemplateForTest(t, "step_up", map[string]interface{}{
		"Theme":         "light",
		"Error":         "Re-authentication failed. Please try again.",
		"Return":        "/gui/admins?page=2",
		"AdminUsername": "alice",
		"TwoFAEnabled":  true,
		"TwoFAMethod":   "totp",
		"CSRFToken":     "csrf-token",
	})
	for _, want := range []string{
		"Confirm your identity", "alice", "totp", `action="/gui/step-up"`,
		`name="password"`, `name="return" value="/gui/admins?page=2"`,
		`name="_csrf" value="csrf-token"`, "Cancel and go back",
	} {
		if !strings.Contains(stepUp, want) {
			t.Fatalf("step-up page is missing %q", want)
		}
	}

	stepUp2FA := renderTemplateForTest(t, "step_up_2fa", map[string]interface{}{
		"Theme":       "light",
		"Error":       "Invalid verification code. <script>alert(1)</script>",
		"TempToken":   "pending-token",
		"TwoFAMethod": "email",
		"Return":      "/gui/admins",
		"CSRFToken":   "csrf-token",
	})
	for _, want := range []string{
		"Confirm your identity", `action="/gui/step-up/2fa"`,
		`name="temp_token" value="pending-token"`, `name="_csrf" value="csrf-token"`,
		"Use Recovery Code Instead", "Start over", "Cancel and go back",
		"Invalid verification code. &lt;script&gt;alert(1)&lt;/script&gt;",
	} {
		if !strings.Contains(stepUp2FA, want) {
			t.Fatalf("step-up 2FA page is missing %q", want)
		}
	}
	if strings.Contains(stepUp2FA, "<script>alert(1)</script>") {
		t.Fatal("step-up 2FA page rendered raw script markup")
	}
}
