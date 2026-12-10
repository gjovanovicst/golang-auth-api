package webhook

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// newTestRouter wires the handlers under test. The service is nil on purpose:
// every case here is rejected before the service is reached, which is exactly the
// contract the handlers promise for malformed input.
func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &Handler{}

	r.GET("/admin/webhooks/:id/deliveries", h.AdminListDeliveriesByEndpoint)
	r.GET("/admin/apps/:app_id/webhook-deliveries", h.AdminListDeliveriesByApp)
	r.POST("/admin/webhooks/deliveries/:id/redeliver", h.AdminRedeliverDelivery)
	r.POST("/admin/webhooks/:id/redeliver-failed", h.AdminRedeliverFailedDeliveries)
	r.GET("/app/:id/webhooks/:endpoint_id/deliveries", h.AppListDeliveries)

	return r
}

func TestDeliveryFilterRejectedByHandlers(t *testing.T) {
	r := newTestRouter()
	endpointID := "11111111-1111-1111-1111-111111111111"
	appID := "22222222-2222-2222-2222-222222222222"

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"endpoint list rejects unknown status", http.MethodGet, "/admin/webhooks/" + endpointID + "/deliveries?status=bogus"},
		{"endpoint list rejects bad date", http.MethodGet, "/admin/webhooks/" + endpointID + "/deliveries?from=yesterday"},
		{"endpoint list rejects inverted range", http.MethodGet, "/admin/webhooks/" + endpointID + "/deliveries?from=2026-12-10&to=2026-12-01"},
		{"app list rejects unknown status", http.MethodGet, "/admin/apps/" + appID + "/webhook-deliveries?status=bogus"},
		{"app list rejects bad date", http.MethodGet, "/admin/apps/" + appID + "/webhook-deliveries?to=nope"},
		{"app api rejects unknown status", http.MethodGet, "/app/" + appID + "/webhooks/" + endpointID + "/deliveries?status=bogus"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, http.StatusBadRequest, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "error") {
				t.Errorf("expected a JSON error body, got %q", w.Body.String())
			}
		})
	}
}

func TestRedeliverHandlersRejectInvalidIDs(t *testing.T) {
	r := newTestRouter()

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"redeliver rejects a non-uuid delivery id", http.MethodPost, "/admin/webhooks/deliveries/not-a-uuid/redeliver"},
		{"redeliver all rejects a non-uuid endpoint id", http.MethodPost, "/admin/webhooks/not-a-uuid/redeliver-failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, http.StatusBadRequest, w.Body.String())
			}
		})
	}
}

func TestRedeliverErrorMapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"unknown delivery is a 404", ErrDeliveryNotFound, http.StatusNotFound},
		{"deleted endpoint is a 404", ErrEndpointNotFound, http.StatusNotFound},
		{"inactive endpoint is a 409", ErrEndpointInactive, http.StatusConflict},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)

			writeRedeliverError(c, tt.err)

			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}
