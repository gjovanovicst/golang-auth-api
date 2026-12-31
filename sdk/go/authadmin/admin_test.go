package authadmin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type recordedCall struct {
	method string
	path   string
	query  string
	header http.Header
}

type recordingTransport struct {
	mu     sync.Mutex
	calls  []recordedCall
	status int
	body   string
	header http.Header
}

func (r *recordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Body != nil {
		_, _ = io.Copy(io.Discard, request.Body)
		_ = request.Body.Close()
	}
	r.mu.Lock()
	r.calls = append(r.calls, recordedCall{
		method: request.Method,
		path:   request.URL.Path,
		query:  request.URL.RawQuery,
		header: request.Header.Clone(),
	})
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	body := r.body
	if body == "" {
		body = "{}"
	}
	header := r.header.Clone()
	if header == nil {
		header = http.Header{}
	}
	r.mu.Unlock()
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}, nil
}

func newAdminTestClient(t *testing.T, transport *recordingTransport) *Client {
	t.Helper()
	client, err := New(
		"http://auth.test",
		"test-admin-key",
		WithHTTPClient(&http.Client{Transport: transport}),
		WithOrganizationID("org-default"),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

func TestNewValidation(t *testing.T) {
	if _, err := New("not-a-url", "key"); err == nil {
		t.Fatal("expected an error for a relative base URL")
	}
	if _, err := New("http://localhost:8080", ""); err == nil {
		t.Fatal("expected an error for an empty admin key")
	}
}

func TestHeadersOrganizationScopeAndListQuery(t *testing.T) {
	transport := &recordingTransport{body: `{"data":[],"total":0}`}
	client := newAdminTestClient(t, transport)

	if _, err := client.ListOrganizations(context.Background(), ListOptions{Page: 2, PageSize: 5, Search: "acme"}); err != nil {
		t.Fatalf("ListOrganizations: %v", err)
	}
	call := transport.calls[0]
	if call.method != http.MethodGet || call.path != "/admin/organizations" {
		t.Fatalf("request = %s %s", call.method, call.path)
	}
	if call.query != "page=2&page_size=5&search=acme" {
		t.Fatalf("query = %q", call.query)
	}
	if call.header.Get("X-Admin-API-Key") != "test-admin-key" {
		t.Fatalf("admin key header = %q", call.header.Get("X-Admin-API-Key"))
	}
	if call.header.Get("X-Organization-ID") != "org-default" {
		t.Fatalf("organization header = %q", call.header.Get("X-Organization-ID"))
	}
	if call.header.Get("Authorization") != "" {
		t.Fatal("admin client must not send Authorization")
	}

	scoped := client.WithOrganization("org-call")
	if _, err := scoped.GetOrganization(context.Background(), "org-1"); err != nil {
		t.Fatalf("GetOrganization: %v", err)
	}
	if got := transport.calls[1].header.Get("X-Organization-ID"); got != "org-call" {
		t.Fatalf("per-call organization header = %q", got)
	}
	if client.orgID != "org-default" {
		t.Fatalf("original client organization mutated to %q", client.orgID)
	}
}

func TestAPIErrorDoesNotExposeAdminKey(t *testing.T) {
	transport := &recordingTransport{
		status: http.StatusForbidden,
		body:   `{"error":"admin key test-admin-key is not allowed"}`,
		header: http.Header{"X-Request-Id": []string{"req-1"}},
	}
	client := newAdminTestClient(t, transport)
	err := client.DeleteOrganization(context.Background(), "org-1")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !IsStatus(err, http.StatusForbidden) {
		t.Fatalf("IsStatus(403) = false for %v", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T", err)
	}
	if apiErr.RequestID != "req-1" {
		t.Fatalf("request ID = %q", apiErr.RequestID)
	}
	if apiErr.Message != "admin key [REDACTED] is not allowed" {
		t.Fatalf("api message = %q", apiErr.Message)
	}
	if strings.Contains(err.Error(), "test-admin-key") || strings.Contains(string(apiErr.RawBody), "test-admin-key") {
		t.Fatal("API error exposed the admin key")
	}
}

func TestAdminMethodPaths(t *testing.T) {
	transport := &recordingTransport{}
	client := newAdminTestClient(t, transport)
	ctx := context.Background()

	call := func(method, path, query string, invoke func() error) {
		t.Helper()
		before := len(transport.calls)
		if err := invoke(); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		if len(transport.calls) != before+1 {
			t.Fatalf("%s %s: expected one request, got %d", method, path, len(transport.calls)-before)
		}
		got := transport.calls[before]
		if got.method != method || got.path != path {
			t.Fatalf("request = %s %s, want %s %s", got.method, got.path, method, path)
		}
		if query != "" && got.query != query {
			t.Fatalf("%s %s query = %q, want %q", method, path, got.query, query)
		}
	}

	// Organisations and organisation admin membership.
	call(http.MethodPost, "/admin/organizations", "", func() error {
		_, err := client.CreateOrganization(ctx, CreateOrganizationRequest{Name: "Acme"})
		return err
	})
	call(http.MethodGet, "/admin/organizations", "page=2&page_size=5&search=acme", func() error {
		_, err := client.ListOrganizations(ctx, ListOptions{Page: 2, PageSize: 5, Search: "acme"})
		return err
	})
	call(http.MethodGet, "/admin/organizations/org-1", "", func() error {
		_, err := client.GetOrganization(ctx, "org-1")
		return err
	})
	call(http.MethodPut, "/admin/organizations/org-1", "", func() error {
		_, err := client.UpdateOrganization(ctx, "org-1", UpdateOrganizationRequest{Name: "Acme"})
		return err
	})
	call(http.MethodDelete, "/admin/organizations/org-1", "", func() error {
		return client.DeleteOrganization(ctx, "org-1")
	})
	call(http.MethodGet, "/admin/organizations/org-1/admins", "", func() error {
		_, err := client.ListOrganizationAdmins(ctx, "org-1")
		return err
	})
	call(http.MethodPost, "/admin/organizations/org-1/admins", "", func() error {
		_, err := client.CreateOrganizationAdmin(ctx, "org-1", CreateOrganizationAdminRequest{AdminID: "admin-1", Role: "owner"})
		return err
	})
	call(http.MethodPut, "/admin/organizations/org-1/admins/admin-1", "", func() error {
		return client.UpdateOrganizationAdmin(ctx, "org-1", "admin-1", UpdateOrganizationAdminRequest{Role: "admin"})
	})
	call(http.MethodDelete, "/admin/organizations/org-1/admins/admin-1", "", func() error {
		return client.DeleteOrganizationAdmin(ctx, "org-1", "admin-1")
	})

	// Teams, members and role grants.
	call(http.MethodGet, "/admin/teams", "page=1&page_size=20&search=platform", func() error {
		_, err := client.ListTeams(ctx, ListOptions{Page: 1, PageSize: 20, Search: "platform"})
		return err
	})
	call(http.MethodPost, "/admin/teams", "", func() error {
		_, err := client.CreateTeam(ctx, CreateTeamRequest{Name: "Platform"})
		return err
	})
	call(http.MethodGet, "/admin/teams/team-1", "", func() error {
		_, err := client.GetTeam(ctx, "team-1")
		return err
	})
	call(http.MethodPut, "/admin/teams/team-1", "", func() error {
		_, err := client.UpdateTeam(ctx, "team-1", UpdateTeamRequest{Name: "Platform"})
		return err
	})
	call(http.MethodDelete, "/admin/teams/team-1", "", func() error {
		return client.DeleteTeam(ctx, "team-1")
	})
	call(http.MethodGet, "/admin/teams/team-1/members", "", func() error {
		_, err := client.ListTeamMembers(ctx, "team-1")
		return err
	})
	call(http.MethodPost, "/admin/teams/team-1/members", "", func() error {
		return client.AddTeamMember(ctx, "team-1", AddTeamMemberRequest{UserID: "user-1"})
	})
	call(http.MethodDelete, "/admin/teams/team-1/members/user-1", "", func() error {
		return client.RemoveTeamMember(ctx, "team-1", "user-1")
	})
	call(http.MethodGet, "/admin/teams/team-1/roles", "", func() error {
		_, err := client.ListTeamRoles(ctx, "team-1")
		return err
	})
	call(http.MethodPost, "/admin/teams/team-1/roles", "", func() error {
		return client.AssignTeamRole(ctx, "team-1", AssignTeamRoleRequest{AppID: "app-1", RoleID: "role-1"})
	})
	call(http.MethodDelete, "/admin/teams/team-1/roles/app-1/role-1", "", func() error {
		return client.RemoveTeamRole(ctx, "team-1", "app-1", "role-1")
	})

	// Users: export/import, memberships and trusted devices.
	call(http.MethodGet, "/admin/users/export", "app_id=app-1&format=csv&search=user", func() error {
		_, err := client.ExportUsers(ctx, UserExportQuery{Format: "csv", AppID: "app-1", Search: "user"})
		return err
	})
	call(http.MethodPost, "/admin/users/import", "app_id=app-1", func() error {
		_, err := client.ImportUsers(ctx, "app-1", "users.csv", []byte("email\nuser@example.com\n"))
		return err
	})
	call(http.MethodGet, "/admin/users/user-1/memberships", "", func() error {
		_, err := client.ListUserMemberships(ctx, "user-1")
		return err
	})
	call(http.MethodPost, "/admin/users/user-1/memberships", "", func() error {
		return client.AddUserMembership(ctx, "user-1", AddUserMembershipRequest{AppID: "app-1"})
	})
	call(http.MethodDelete, "/admin/users/user-1/memberships/app-1", "", func() error {
		return client.RemoveUserMembership(ctx, "user-1", "app-1")
	})
	call(http.MethodGet, "/admin/users/user-1/trusted-devices", "", func() error {
		_, err := client.ListUserTrustedDevices(ctx, "user-1")
		return err
	})
	call(http.MethodDelete, "/admin/users/user-1/trusted-devices/device-1", "", func() error {
		return client.RevokeUserTrustedDevice(ctx, "user-1", "device-1")
	})
	call(http.MethodDelete, "/admin/users/user-1/trusted-devices", "", func() error {
		return client.RevokeAllUserTrustedDevices(ctx, "user-1")
	})

	// SCIM bearer tokens.
	call(http.MethodGet, "/admin/scim-tokens", "", func() error {
		_, err := client.ListSCIMTokens(ctx)
		return err
	})
	call(http.MethodPost, "/admin/scim-tokens", "", func() error {
		_, err := client.CreateSCIMToken(ctx, CreateSCIMTokenRequest{Label: "IdP"})
		return err
	})
	call(http.MethodPost, "/admin/scim-tokens/token-1/rotate", "", func() error {
		_, err := client.RotateSCIMToken(ctx, "token-1")
		return err
	})
	call(http.MethodDelete, "/admin/scim-tokens/token-1", "", func() error {
		return client.RevokeSCIMToken(ctx, "token-1")
	})

	// Webhook endpoints, deliveries and redelivery.
	call(http.MethodGet, "/admin/webhooks", "page=2&page_size=5", func() error {
		_, err := client.ListWebhookEndpoints(ctx, ListOptions{Page: 2, PageSize: 5, Search: "ignored"})
		return err
	})
	call(http.MethodPost, "/admin/webhooks/apps/app-1", "", func() error {
		_, err := client.CreateWebhookEndpoint(ctx, "app-1", CreateWebhookRequest{EventType: "user.registered", URL: "https://example.com/hook"})
		return err
	})
	call(http.MethodGet, "/admin/webhooks/apps/app-1", "", func() error {
		_, err := client.ListWebhookEndpointsByApp(ctx, "app-1", ListOptions{Page: 1})
		return err
	})
	call(http.MethodPut, "/admin/webhooks/wh-1/toggle", "", func() error {
		return client.ToggleWebhookEndpoint(ctx, "wh-1", false)
	})
	call(http.MethodDelete, "/admin/webhooks/wh-1", "", func() error {
		return client.DeleteWebhookEndpoint(ctx, "wh-1")
	})
	call(http.MethodPost, "/admin/webhooks/wh-1/rotate", "", func() error {
		_, err := client.RotateWebhookEndpointSecret(ctx, "wh-1")
		return err
	})
	call(http.MethodGet, "/admin/webhooks/wh-1/deliveries", "event_type=user.registered&from=2026-01-01&page=1&q=hello&status=failed&to=2026-01-02", func() error {
		_, err := client.ListWebhookDeliveriesByEndpoint(ctx, "wh-1", WebhookDeliveryQuery{
			ListOptions: ListOptions{Page: 1},
			Status:      "failed",
			EventType:   "user.registered",
			Query:       "hello",
			From:        "2026-01-01",
			To:          "2026-01-02",
		})
		return err
	})
	call(http.MethodGet, "/admin/webhooks/apps/app-1/deliveries", "", func() error {
		_, err := client.ListWebhookDeliveriesByApp(ctx, "app-1", WebhookDeliveryQuery{})
		return err
	})
	call(http.MethodPost, "/admin/webhooks/deliveries/del-1/redeliver", "", func() error {
		_, err := client.RedeliverWebhookDelivery(ctx, "del-1")
		return err
	})
	call(http.MethodPost, "/admin/webhooks/wh-1/redeliver-failed", "", func() error {
		_, err := client.RedeliverFailedWebhookDeliveries(ctx, "wh-1")
		return err
	})

	if len(transport.calls) != 42 {
		t.Fatalf("calls = %d, want 42", len(transport.calls))
	}
}

func TestResponseDecoding(t *testing.T) {
	transport := &recordingTransport{body: `{"id":"org-1","name":"Acme","tenant_count":2}`}
	client := newAdminTestClient(t, transport)
	organization, err := client.GetOrganization(context.Background(), "org-1")
	if err != nil {
		t.Fatalf("GetOrganization: %v", err)
	}
	if organization.ID != "org-1" || organization.TenantCount != 2 {
		t.Fatalf("organization = %+v", organization)
	}

	transport.body = "id,email\n"
	transport.status = http.StatusOK
	result, err := client.ExportUsers(context.Background(), UserExportQuery{Format: "csv"})
	if err != nil {
		t.Fatalf("ExportUsers: %v", err)
	}
	if result.Format != "csv" || !strings.Contains(result.CSV, "id,email") {
		t.Fatalf("export result = %+v", result)
	}
}

func TestRequestBodyJSON(t *testing.T) {
	transport := &recordingTransport{body: `{"id":"org-1"}`}
	client := newAdminTestClient(t, transport)
	// Capture the body through a tiny wrapper around the transport.
	var body map[string]any
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Body != nil {
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode request body: %v", err)
			}
		}
		return transport.RoundTrip(request)
	})
	if _, err := client.UpdateOrganization(context.Background(), "org-1", UpdateOrganizationRequest{Name: "Acme"}); err != nil {
		t.Fatalf("UpdateOrganization: %v", err)
	}
	if body["name"] != "Acme" {
		t.Fatalf("request body = %#v", body)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}
