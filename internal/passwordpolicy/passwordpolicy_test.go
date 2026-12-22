package passwordpolicy

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestPresetValues(t *testing.T) {
	nist := Lookup("nist")
	if nist == nil {
		t.Fatal("nist preset missing")
	}
	if nist.Policy.MinLength != 8 || nist.Policy.MaxLength != 64 {
		t.Fatalf("NIST lengths: %+v", nist.Policy)
	}
	if nist.Policy.RequireUpper || nist.Policy.RequireLower || nist.Policy.RequireDigit || nist.Policy.RequireSymbol {
		t.Fatalf("NIST must not require composition: %+v", nist.Policy)
	}
	if nist.Policy.HistoryCount != 0 || nist.Policy.MaxAgeDays != 0 {
		t.Fatalf("NIST must not require history/expiry: %+v", nist.Policy)
	}

	pci := Lookup("pci")
	if pci == nil {
		t.Fatal("pci preset missing")
	}
	if pci.Policy.MinLength != 12 || pci.Policy.MaxLength != 128 {
		t.Fatalf("PCI lengths: %+v", pci.Policy)
	}
	if !pci.Policy.RequireUpper || !pci.Policy.RequireLower || !pci.Policy.RequireDigit || !pci.Policy.RequireSymbol {
		t.Fatalf("PCI must require all four classes: %+v", pci.Policy)
	}
	if pci.Policy.HistoryCount != 4 || pci.Policy.MaxAgeDays != 90 {
		t.Fatalf("PCI history/expiry: %+v", pci.Policy)
	}

	if Lookup("custom") != nil || Lookup("") != nil || Lookup("unknown") != nil {
		t.Fatal("custom/empty/unknown must not resolve to a preset")
	}
	if len(List()) != 2 {
		t.Fatalf("expected 2 presets, got %d", len(List()))
	}
}

func TestWarningsExplainDifferences(t *testing.T) {
	nist := Lookup("nist")
	if warnings := Warnings(nist, nist.Policy); len(warnings) != 0 {
		t.Fatalf("identical policy must produce no warnings, got %v", warnings)
	}

	short := nist.Policy
	short.MaxLength = 32
	warnings := Warnings(nist, short)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "maximum length 32 is below") || !strings.Contains(warnings[0], "64") {
		t.Fatalf("expected a max-length warning, got %v", warnings)
	}

	composed := nist.Policy
	composed.RequireDigit = true
	composed.RequireSymbol = true
	if got := Warnings(nist, composed); len(got) != 2 {
		t.Fatalf("expected two composition warnings, got %v", got)
	}

	expiring := nist.Policy
	expiring.MaxAgeDays = 30
	if got := Warnings(nist, expiring); len(got) != 1 || !strings.Contains(got[0], "30") {
		t.Fatalf("expected an expiry warning, got %v", got)
	}

	pci := Lookup("pci")
	weak := pci.Policy
	weak.MinLength = 8
	weak.RequireUpper = false
	weak.HistoryCount = 0
	got := Warnings(pci, weak)
	if len(got) != 3 {
		t.Fatalf("expected three PCI warnings, got %v", got)
	}
	if Warnings(nil, pci.Policy) != nil {
		t.Fatal("nil preset must produce no warnings")
	}
}

func TestJSONShape(t *testing.T) {
	raw, err := JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	for _, token := range []string{`"nist"`, `"pci"`, `"minLength":8`, `"requireUpper":false`, `"maxAgeDays":90`} {
		if !strings.Contains(raw, token) {
			t.Fatalf("preset JSON missing %s: %s", token, raw)
		}
	}
}

// TestDocsTableMatchesPresets keeps docs/user/deploy/25-admin-gui.md honest: the table
// there is the operator-facing documentation of Presets.
func TestDocsTableMatchesPresets(t *testing.T) {
	raw, err := os.ReadFile("../../docs/user/deploy/25-admin-gui.md")
	if err != nil {
		t.Fatalf("read docs: %v", err)
	}

	nist := Lookup("nist").Policy
	pci := Lookup("pci").Policy
	want := map[string][2]string{
		"pw_min_length":     {strconv.Itoa(nist.MinLength), strconv.Itoa(pci.MinLength)},
		"pw_max_length":     {strconv.Itoa(nist.MaxLength), strconv.Itoa(pci.MaxLength)},
		"pw_require_upper":  {onOff(nist.RequireUpper), onOff(pci.RequireUpper)},
		"pw_require_lower":  {onOff(nist.RequireLower), onOff(pci.RequireLower)},
		"pw_require_digit":  {onOff(nist.RequireDigit), onOff(pci.RequireDigit)},
		"pw_require_symbol": {onOff(nist.RequireSymbol), onOff(pci.RequireSymbol)},
		"pw_history_count":  {strconv.Itoa(nist.HistoryCount), strconv.Itoa(pci.HistoryCount)},
		"pw_max_age_days":   {strconv.Itoa(nist.MaxAgeDays), strconv.Itoa(pci.MaxAgeDays)},
	}

	seen := make(map[string]bool, len(want))
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "| `pw_") {
			continue
		}
		columns := strings.Split(line, "|")
		if len(columns) < 5 {
			t.Fatalf("malformed table row: %q", line)
		}
		field := strings.Trim(strings.TrimSpace(columns[1]), "`")
		row, ok := want[field]
		if !ok {
			t.Fatalf("documentation has an unexpected field row %q", field)
		}
		if got := strings.TrimSpace(columns[2]); got != row[0] {
			t.Fatalf("%s NIST value: docs %q, preset %q", field, got, row[0])
		}
		if got := strings.TrimSpace(columns[3]); got != row[1] {
			t.Fatalf("%s PCI value: docs %q, preset %q", field, got, row[1])
		}
		seen[field] = true
	}

	for field := range want {
		if !seen[field] {
			t.Fatalf("documentation is missing the %s row", field)
		}
	}
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}
