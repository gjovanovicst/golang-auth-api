// Package passwordpolicy holds the named password-policy presets offered in the
// application form. The values are the single source of truth: the GUI fills the eight
// pw_* fields from the JSON this package produces, the server checks a saved policy
// against the selected preset, and a test reads the documentation table to prove the two
// cannot drift apart.
package passwordpolicy

import (
	"encoding/json"
	"fmt"
)

// Policy is the eight application-level password settings.
type Policy struct {
	MinLength     int  `json:"minLength"`
	MaxLength     int  `json:"maxLength"`
	RequireUpper  bool `json:"requireUpper"`
	RequireLower  bool `json:"requireLower"`
	RequireDigit  bool `json:"requireDigit"`
	RequireSymbol bool `json:"requireSymbol"`
	HistoryCount  int  `json:"historyCount"`
	MaxAgeDays    int  `json:"maxAgeDays"`
}

// Preset is a named, documented policy.
type Preset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Rationale string `json:"rationale"`
	Policy    Policy `json:"-"`
}

// Presets are the standards an operator can pick. "Custom" is not listed: it means
// "leave the fields alone".
var Presets = []Preset{
	{
		ID:   "nist",
		Name: "NIST 800-63B",
		Rationale: "SP 800-63B memorized secrets: at least 8 characters, allow at least 64, " +
			"no composition rules and no periodic expiry; block breached passwords instead — " +
			"enable the breached-password check for this application (off by default) and keep " +
			"the brute-force protection on to cover guessing.",
		Policy: Policy{
			MinLength:     8,
			MaxLength:     64,
			RequireUpper:  false,
			RequireLower:  false,
			RequireDigit:  false,
			RequireSymbol: false,
			HistoryCount:  0,
			MaxAgeDays:    0,
		},
	},
	{
		ID:   "pci",
		Name: "PCI-DSS",
		Rationale: "PCI DSS 4.0 requirement 8.3.6: at least 12 characters with mixed " +
			"character types, the last 4 passwords remembered, and a 90-day expiry as the " +
			"conservative reading of 8.3.9 (risk-based or MFA exemptions aside).",
		Policy: Policy{
			MinLength:     12,
			MaxLength:     128,
			RequireUpper:  true,
			RequireLower:  true,
			RequireDigit:  true,
			RequireSymbol: true,
			HistoryCount:  4,
			MaxAgeDays:    90,
		},
	},
}

// List returns the presets in display order.
func List() []Preset {
	out := make([]Preset, len(Presets))
	copy(out, Presets)
	return out
}

// Lookup returns the preset with the given id, or nil for "custom"/unknown ids.
func Lookup(id string) *Preset {
	for i := range Presets {
		if Presets[i].ID == id {
			return &Presets[i]
		}
	}
	return nil
}

// Warnings describes how an actual policy differs from a preset, in terms an operator
// can act on. An empty slice means the policy is the preset.
func Warnings(preset *Preset, actual Policy) []string {
	if preset == nil {
		return nil
	}
	want := preset.Policy
	var out []string

	if actual.MinLength != want.MinLength {
		out = append(out, fmt.Sprintf("minimum length is %d, the preset uses %d", actual.MinLength, want.MinLength))
	}
	if actual.MaxLength < want.MaxLength {
		out = append(out, fmt.Sprintf("maximum length %d is below the preset's %d; users with longer passphrases would be rejected", actual.MaxLength, want.MaxLength))
	} else if actual.MaxLength > want.MaxLength {
		out = append(out, fmt.Sprintf("maximum length is %d, the preset uses %d", actual.MaxLength, want.MaxLength))
	}

	flags := []struct {
		name          string
		actual, wants bool
	}{
		{"uppercase", actual.RequireUpper, want.RequireUpper},
		{"lowercase", actual.RequireLower, want.RequireLower},
		{"digit", actual.RequireDigit, want.RequireDigit},
		{"symbol", actual.RequireSymbol, want.RequireSymbol},
	}
	for _, flag := range flags {
		if flag.actual == flag.wants {
			continue
		}
		if flag.wants {
			out = append(out, fmt.Sprintf("the preset requires %s, the saved policy does not", flag.name))
		} else {
			out = append(out, fmt.Sprintf("the saved policy requires %s; the preset has no composition rules", flag.name))
		}
	}

	if actual.HistoryCount != want.HistoryCount {
		out = append(out, fmt.Sprintf("password history is %d, the preset uses %d", actual.HistoryCount, want.HistoryCount))
	}
	if actual.MaxAgeDays != want.MaxAgeDays {
		out = append(out, fmt.Sprintf("maximum age is %d days, the preset uses %d", actual.MaxAgeDays, want.MaxAgeDays))
	}

	return out
}

// JSON returns the presets as a JSON object keyed by id, in the shape the application
// form's script consumes: {"nist":{"id":"nist","name":...,"rationale":...,"minLength":8,...}}.
func JSON() (string, error) {
	payload := make(map[string]interface{}, len(Presets))
	for _, preset := range Presets {
		policy, err := json.Marshal(preset.Policy)
		if err != nil {
			return "", err
		}
		object := map[string]interface{}{
			"id":        preset.ID,
			"name":      preset.Name,
			"rationale": preset.Rationale,
		}
		if err := json.Unmarshal(policy, &object); err != nil {
			return "", err
		}
		payload[preset.ID] = object
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
