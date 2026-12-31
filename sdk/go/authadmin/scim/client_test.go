package scim

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type recordedCall struct {
	method string
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

type recordingTransport struct {
	mu     sync.Mutex
	calls  []recordedCall
	status int
	body   string
	header http.Header
}

func (r *recordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	var body []byte
	if request.Body != nil {
		body, _ = io.ReadAll(request.Body)
		_ = request.Body.Close()
	}
	r.mu.Lock()
	r.calls = append(r.calls, recordedCall{
		method: request.Method,
		path:   request.URL.Path,
		query:  request.URL.Query(),
		header: request.Header.Clone(),
		body:   body,
	})
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	responseBody := r.body
	if responseBody == "" {
		responseBody = "{}"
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
		Body:       io.NopCloser(strings.NewReader(responseBody)),
		Request:    request,
	}, nil
}

func newSCIMTestClient(t *testing.T, transport *recordingTransport) *Client {
	t.Helper()
	client, err := New(
		"http://auth.test",
		"test-scim-token",
		WithHTTPClient(&http.Client{Transport: transport}),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

func TestNewValidation(t *testing.T) {
	if _, err := New("not-a-url", "token"); err == nil {
		t.Fatal("expected an error for a relative base URL")
	}
	if _, err := New("http://localhost:8080", ""); err == nil {
		t.Fatal("expected an error for an empty bearer token")
	}
}

func TestHeadersContentTypeAndListQuery(t *testing.T) {
	transport := &recordingTransport{body: `{"totalResults":0,"Resources":[]}`}
	client := newSCIMTestClient(t, transport)

	if _, err := client.ListUsers(context.Background(), ListOptions{
		Filter:     `userName eq "user@example.com"`,
		StartIndex: 2,
		Count:      10,
		SortBy:     "userName",
		SortOrder:  "descending",
	}); err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	call := transport.calls[0]
	if call.method != http.MethodGet || call.path != "/scim/v2/Users" {
		t.Fatalf("request = %s %s", call.method, call.path)
	}
	if call.header.Get("Authorization") != "Bearer test-scim-token" {
		t.Fatalf("authorization = %q", call.header.Get("Authorization"))
	}
	if call.header.Get("Accept") != ContentType {
		t.Fatalf("accept = %q", call.header.Get("Accept"))
	}
	if call.header.Get("Content-Type") != "" {
		t.Fatalf("GET content type = %q", call.header.Get("Content-Type"))
	}
	for key, want := range map[string]string{
		"filter":     `userName eq "user@example.com"`,
		"startIndex": "2",
		"count":      "10",
		"sortBy":     "userName",
		"sortOrder":  "descending",
	} {
		if got := call.query.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}

	if _, err := client.SearchUsers(context.Background(), SearchRequest{Filter: `active eq true`}); err != nil {
		t.Fatalf("SearchUsers: %v", err)
	}
	searchCall := transport.calls[1]
	if searchCall.method != http.MethodPost || searchCall.path != "/scim/v2/Users/.search" {
		t.Fatalf("search request = %s %s", searchCall.method, searchCall.path)
	}
	if searchCall.header.Get("Content-Type") != ContentType {
		t.Fatalf("search content type = %q", searchCall.header.Get("Content-Type"))
	}
	var searchBody map[string]any
	if err := json.Unmarshal(searchCall.body, &searchBody); err != nil {
		t.Fatalf("search body: %v", err)
	}
	if searchBody["filter"] != "active eq true" {
		t.Fatalf("search body = %#v", searchBody)
	}
}

func TestMutationPayloadsAndIfMatch(t *testing.T) {
	transport := &recordingTransport{body: `{"id":"user-1"}`}
	client := newSCIMTestClient(t, transport)
	ctx := context.Background()

	if _, err := client.CreateUser(ctx, UserInput{UserName: "user@example.com"}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	var createBody map[string]any
	if err := json.Unmarshal(transport.calls[0].body, &createBody); err != nil {
		t.Fatalf("create body: %v", err)
	}
	if schemas, _ := createBody["schemas"].([]any); len(schemas) != 1 || schemas[0] != SchemaUser {
		t.Fatalf("create schemas = %#v", createBody["schemas"])
	}
	if transport.calls[0].header.Get("If-Match") != "" {
		t.Fatal("create must not send If-Match")
	}

	if _, err := client.ReplaceUser(ctx, "user-1", UserInput{UserName: "user@example.com"}, WithIfMatch(`W/"1"`)); err != nil {
		t.Fatalf("ReplaceUser: %v", err)
	}
	if got := transport.calls[1].header.Get("If-Match"); got != `W/"1"` {
		t.Fatalf("If-Match = %q", got)
	}

	if _, err := client.PatchUser(ctx, "user-1", []PatchOperation{{Op: "replace", Path: "active", Value: false}}); err != nil {
		t.Fatalf("PatchUser: %v", err)
	}
	var patchBody struct {
		Schemas    []string         `json:"schemas"`
		Operations []map[string]any `json:"operations"`
	}
	if err := json.Unmarshal(transport.calls[2].body, &patchBody); err != nil {
		t.Fatalf("patch body: %v", err)
	}
	if len(patchBody.Schemas) != 1 || patchBody.Schemas[0] != SchemaPatch || len(patchBody.Operations) != 1 {
		t.Fatalf("patch body = %#v", patchBody)
	}
	if patchBody.Operations[0]["op"] != "replace" || patchBody.Operations[0]["path"] != "active" || patchBody.Operations[0]["value"] != false {
		t.Fatalf("patch operation = %#v", patchBody.Operations[0])
	}

	if err := client.DeleteUser(ctx, "user-1", WithIfMatch(`W/"2"`)); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if got := transport.calls[3].header.Get("If-Match"); got != `W/"2"` {
		t.Fatalf("delete If-Match = %q", got)
	}

	if _, err := client.CreateGroup(ctx, GroupInput{DisplayName: "Platform", Members: []Member{{Value: "user-1"}}}); err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	var groupBody map[string]any
	if err := json.Unmarshal(transport.calls[4].body, &groupBody); err != nil {
		t.Fatalf("group body: %v", err)
	}
	if schemas, _ := groupBody["schemas"].([]any); len(schemas) != 1 || schemas[0] != SchemaGroup {
		t.Fatalf("group schemas = %#v", groupBody["schemas"])
	}
}

func TestAPIErrorRedactsToken(t *testing.T) {
	transport := &recordingTransport{
		status: http.StatusUnauthorized,
		body:   `{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"status":"401","scimType":"invalidCredentials","detail":"token test-scim-token is invalid"}`,
	}
	client := newSCIMTestClient(t, transport)
	err := client.DeleteGroup(context.Background(), "group-1")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !IsStatus(err, http.StatusUnauthorized) {
		t.Fatalf("IsStatus(401) = false for %v", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T", err)
	}
	if apiErr.SCIMType != "invalidCredentials" || apiErr.Status != "401" {
		t.Fatalf("api error = %+v", apiErr)
	}
	if strings.Contains(err.Error(), "test-scim-token") || strings.Contains(string(apiErr.RawBody), "test-scim-token") {
		t.Fatal("SCIM error exposed the bearer token")
	}
	if !strings.Contains(apiErr.Detail, "[REDACTED]") {
		t.Fatalf("detail = %q", apiErr.Detail)
	}
}

func TestMethodPaths(t *testing.T) {
	transport := &recordingTransport{}
	client := newSCIMTestClient(t, transport)
	ctx := context.Background()
	call := func(method, path string, invoke func() error) {
		t.Helper()
		before := len(transport.calls)
		if err := invoke(); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		if len(transport.calls) != before+1 {
			t.Fatalf("%s %s: expected one request", method, path)
		}
		if got := transport.calls[before]; got.method != method || got.path != path {
			t.Fatalf("request = %s %s, want %s %s", got.method, got.path, method, path)
		}
	}

	call(http.MethodGet, "/scim/v2/ServiceProviderConfig", func() error {
		_, err := client.ServiceProviderConfig(ctx)
		return err
	})
	call(http.MethodGet, "/scim/v2/ResourceTypes", func() error {
		_, err := client.ResourceTypes(ctx)
		return err
	})
	call(http.MethodGet, "/scim/v2/Schemas", func() error {
		_, err := client.Schemas(ctx)
		return err
	})
	call(http.MethodGet, "/scim/v2/Users", func() error {
		_, err := client.ListUsers(ctx, ListOptions{})
		return err
	})
	call(http.MethodPost, "/scim/v2/Users/.search", func() error {
		_, err := client.SearchUsers(ctx, SearchRequest{})
		return err
	})
	call(http.MethodGet, "/scim/v2/Users/user-1", func() error {
		_, err := client.GetUser(ctx, "user-1")
		return err
	})
	call(http.MethodPost, "/scim/v2/Users", func() error {
		_, err := client.CreateUser(ctx, UserInput{UserName: "user@example.com"})
		return err
	})
	call(http.MethodPut, "/scim/v2/Users/user-1", func() error {
		_, err := client.ReplaceUser(ctx, "user-1", UserInput{UserName: "user@example.com"})
		return err
	})
	call(http.MethodPatch, "/scim/v2/Users/user-1", func() error {
		_, err := client.PatchUser(ctx, "user-1", []PatchOperation{{Op: "replace", Path: "active", Value: false}})
		return err
	})
	call(http.MethodDelete, "/scim/v2/Users/user-1", func() error {
		return client.DeleteUser(ctx, "user-1")
	})
	call(http.MethodGet, "/scim/v2/Groups", func() error {
		_, err := client.ListGroups(ctx, ListOptions{})
		return err
	})
	call(http.MethodPost, "/scim/v2/Groups/.search", func() error {
		_, err := client.SearchGroups(ctx, SearchRequest{})
		return err
	})
	call(http.MethodGet, "/scim/v2/Groups/group-1", func() error {
		_, err := client.GetGroup(ctx, "group-1")
		return err
	})
	call(http.MethodPost, "/scim/v2/Groups", func() error {
		_, err := client.CreateGroup(ctx, GroupInput{DisplayName: "Platform"})
		return err
	})
	call(http.MethodPut, "/scim/v2/Groups/group-1", func() error {
		_, err := client.ReplaceGroup(ctx, "group-1", GroupInput{DisplayName: "Platform"})
		return err
	})
	call(http.MethodPatch, "/scim/v2/Groups/group-1", func() error {
		_, err := client.PatchGroup(ctx, "group-1", []PatchOperation{{Op: "replace", Path: "displayName", Value: "Platform"}})
		return err
	})
	call(http.MethodDelete, "/scim/v2/Groups/group-1", func() error {
		return client.DeleteGroup(ctx, "group-1")
	})
	if len(transport.calls) != 17 {
		t.Fatalf("calls = %d, want 17", len(transport.calls))
	}
}

func TestDiscoveryDecoding(t *testing.T) {
	transport := &recordingTransport{
		body: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"],"patch":{"supported":true},"bulk":{"supported":false,"maxOperations":0,"maxPayloadSize":0},"filter":{"supported":true,"maxResults":200},"changePassword":{"supported":false},"sort":{"supported":true},"etag":{"supported":true},"authenticationSchemes":[{"type":"oauthbearer","name":"OAuth Bearer Token","description":"Organisation-scoped SCIM bearer token","primary":true}]}`,
	}
	client := newSCIMTestClient(t, transport)
	config, err := client.ServiceProviderConfig(context.Background())
	if err != nil {
		t.Fatalf("ServiceProviderConfig: %v", err)
	}
	if !config.Patch.Supported || config.Bulk.Supported || config.Filter.MaxResults != 200 || len(config.AuthenticationSchemes) != 1 {
		t.Fatalf("config = %+v", config)
	}
}
