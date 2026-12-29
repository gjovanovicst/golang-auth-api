package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func probeRequest(handler *Handler, method, path string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, nil)
	switch path {
	case "/livez":
		handler.Livez(c)
	case "/readyz":
		handler.Readyz(c)
	}
	return w
}

func TestLivezIgnoresDependenciesAndDrainState(t *testing.T) {
	handler := NewHandler(nil, nil, "")
	handler.SetDraining()
	res := probeRequest(handler, http.MethodGet, "/livez")
	if res.Code != http.StatusOK {
		t.Fatalf("livez status = %d, want 200", res.Code)
	}
}

func TestReadyzReportsDraining(t *testing.T) {
	handler := NewHandler(nil, nil, "")
	handler.SetDraining()
	res := probeRequest(handler, http.MethodGet, "/readyz")
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d, want 503", res.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode readyz: %v", err)
	}
	if body["status"] != "draining" {
		t.Fatalf("readyz status = %q, want draining", body["status"])
	}
}

func TestReadyzIsNotReadyWithoutDatabase(t *testing.T) {
	handler := NewHandler(nil, nil, "")
	if handler.IsDraining() {
		t.Fatal("a new handler must not be draining")
	}
	res := probeRequest(handler, http.MethodGet, "/readyz")
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d, want 503", res.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode readyz: %v", err)
	}
	if body["status"] != "not_ready" {
		t.Fatalf("readyz status = %v, want not_ready", body["status"])
	}
}
