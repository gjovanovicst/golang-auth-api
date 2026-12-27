package scim

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestIDFilters(t *testing.T) {
	userQuery, err := parseUserFilter(`id eq "00000000-0000-0000-0000-000000000001"`)
	if err != nil {
		t.Fatal(err)
	}
	if userQuery.ID != "00000000-0000-0000-0000-000000000001" || userQuery.IDOp != "eq" {
		t.Fatalf("unexpected user ID filter: %+v", userQuery)
	}
	groupQuery, err := parseGroupFilter(`id ne "team-1" and displayName co "Eng"`)
	if err != nil {
		t.Fatal(err)
	}
	if groupQuery.ID != "team-1" || groupQuery.IDOp != "ne" || groupQuery.DisplayName != "Eng" {
		t.Fatalf("unexpected group ID filter: %+v", groupQuery)
	}
}

func TestSearchPageDefaults(t *testing.T) {
	start, count := searchPage(SearchRequest{})
	if start != 1 || count != 100 {
		t.Fatalf("defaults=(%d,%d), want (1,100)", start, count)
	}
	startValue, countValue := 4, 0
	start, count = searchPage(SearchRequest{StartIndex: &startValue, Count: &countValue})
	if start != 4 || count != 0 {
		t.Fatalf("explicit=(%d,%d), want (4,0)", start, count)
	}
	tooMany := 500
	start, count = searchPage(SearchRequest{StartIndex: &startValue, Count: &tooMany})
	if start != 4 || count != 200 {
		t.Fatalf("clamped=(%d,%d), want (4,200)", start, count)
	}
}

func TestIfMatchPreconditions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	updated := time.Now()
	version := scimVersion(updated)
	cases := []struct {
		name   string
		header string
		want   int
	}{
		{"missing", "", 0},
		{"exact", version, 0},
		{"strong equivalent", `"` + version[len(`W/"`):], 0},
		{"wildcard", "*", 0},
		{"list with match", `W/"other", ` + version, 0},
		{"mismatch", `W/"other"`, http.StatusPreconditionFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPatch, "/scim/v2/Users/x", nil)
			if tc.header != "" {
				c.Request.Header.Set("If-Match", tc.header)
			}
			err := checkIfMatch(c, updated)
			if tc.want == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			apiErr, ok := err.(*APIError)
			if !ok || apiErr.Status != tc.want || apiErr.SCIMType != "invalidVers" {
				t.Fatalf("error=%#v, want %d invalidVers", err, tc.want)
			}
		})
	}
}

func TestBulkAndSearchSelectionAreExplicitlyUnsupported(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(nil)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	handler.Bulk(c)
	if recorder.Code != http.StatusNotImplemented {
		t.Fatalf("bulk status=%d, want 501", recorder.Code)
	}
	if err := searchUnsupported(SearchRequest{Attributes: []string{"userName"}}); err == nil {
		t.Fatal("attribute selection was silently accepted")
	}
}
