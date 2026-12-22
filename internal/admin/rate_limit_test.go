package admin

import "testing"

func TestParseRateLimitOverride(t *testing.T) {
	cases := []struct {
		raw  string
		want *int
	}{
		{raw: "", want: nil},
		{raw: "   ", want: nil},
		{raw: "abc", want: nil},
		{raw: "0", want: nil},
		{raw: "-5", want: nil},
		{raw: "10001", want: nil},
		{raw: "1", want: intPtr(1)},
		{raw: "60", want: intPtr(60)},
		{raw: " 120 ", want: intPtr(120)},
		{raw: "10000", want: intPtr(10000)},
	}

	for _, testCase := range cases {
		got := parseRateLimitOverride(testCase.raw)
		switch {
		case testCase.want == nil && got != nil:
			t.Fatalf("input %q: got %d, want nil", testCase.raw, *got)
		case testCase.want != nil && (got == nil || *got != *testCase.want):
			t.Fatalf("input %q: got %v, want %d", testCase.raw, got, *testCase.want)
		}
	}
}

func intPtr(value int) *int {
	return &value
}
