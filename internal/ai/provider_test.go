package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testProvider(t *testing.T, providerName, baseURL, apiKey, apiVersion string, timeout int) Provider {
	t.Helper()
	provider, err := NewProvider(ProviderConfig{
		Provider: providerName, BaseURL: baseURL, Model: "test-model",
		APIKey: apiKey, APIVersion: apiVersion, MaxOutputTokens: 64, Temperature: 0.2, TimeoutSeconds: timeout,
	})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	return provider
}

func TestOpenAIStreamSuccessAndUsage(t *testing.T) {
	var requestBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&requestBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	provider := testProvider(t, "openai-compatible", server.URL+"/v1", "", "", 5)
	var text strings.Builder
	var usage *Usage
	done := false
	err := provider.StreamChat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(ev StreamEvent) error {
		switch ev.Type {
		case EventDelta:
			text.WriteString(ev.Text)
		case EventUsage:
			usage = ev.Usage
		case EventDone:
			done = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if text.String() != "Hello" || usage == nil || usage.TotalTokens != 5 || !done {
		t.Fatalf("unexpected stream result text=%q usage=%+v done=%v", text.String(), usage, done)
	}
	if requestBody["stream"] != true {
		t.Fatalf("stream was not requested: %v", requestBody)
	}
}

func TestOpenAIStreamToolCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"search_docs\",\"arguments\":\"{\\\"query\\\":\"}}]}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"users\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	provider := testProvider(t, "openai-compatible", server.URL+"/v1", "", "", 5)
	var calls []*ToolCall
	err := provider.StreamChat(context.Background(), ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "find users"}},
		Tools:    []ToolDefinition{{Name: "search_docs", Description: "search", Parameters: json.RawMessage(`{"type":"object"}`)}},
	}, func(ev StreamEvent) error {
		if ev.Type == EventToolCall {
			calls = append(calls, ev.ToolCall)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "search_docs" || calls[0].ID != "call_1" {
		t.Fatalf("unexpected tool calls: %+v", calls)
	}
	var args map[string]interface{}
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil || args["query"] != "users" {
		t.Fatalf("unexpected tool arguments: %s err=%v", calls[0].Arguments, err)
	}
}

func TestOpenAIErrorsAndTimeout(t *testing.T) {
	secret := "sk-test-secret-value"
	for _, status := range []int{401, 429, 500} {
		status := status
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				t.Errorf("expected bearer auth")
			}
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"error":{"message":"failure including %s"}}`, secret)
		}))
		provider := testProvider(t, "openai-compatible", server.URL+"/v1", secret, "", 5)
		err := provider.StreamChat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(StreamEvent) error { return nil })
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) {
			t.Fatalf("status %d: unexpected error %v", status, err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked the API key: %v", err)
		}
		server.Close()
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	provider := testProvider(t, "openai-compatible", server.URL+"/v1", "", "", 5)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := provider.StreamChat(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(StreamEvent) error { return nil }); err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestOpenAITestConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] != false {
			t.Errorf("test connection must be non-streaming: %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"model":"gpt-test","choices":[{"message":{"content":"pong"}}]}`)
	}))
	defer server.Close()
	provider := testProvider(t, "openai-compatible", server.URL+"/v1", "", "", 5)
	model, err := provider.TestConnection(context.Background())
	if err != nil || model != "gpt-test" {
		t.Fatalf("test connection: model=%q err=%v", model, err)
	}
}

func TestAnthropicStreamTextAndUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "anthropic-key" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("missing anthropic headers")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-test\",\"usage\":{\"input_tokens\":5}}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hi\"}}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer server.Close()
	provider := testProvider(t, "anthropic", server.URL, "anthropic-key", "", 5)
	var text strings.Builder
	var usage *Usage
	done := false
	err := provider.StreamChat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(ev StreamEvent) error {
		switch ev.Type {
		case EventDelta:
			text.WriteString(ev.Text)
		case EventUsage:
			usage = ev.Usage
		case EventDone:
			done = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if text.String() != "Hi" || usage == nil || usage.InputTokens != 5 || usage.OutputTokens != 2 || !done {
		t.Fatalf("unexpected anthropic result text=%q usage=%+v done=%v", text.String(), usage, done)
	}
}

func TestAnthropicStreamToolUse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"search_docs\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"query\\\":\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"\\\"users\\\"}\"}}\n\n")
		fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer server.Close()
	provider := testProvider(t, "anthropic", server.URL, "anthropic-key", "", 5)
	var calls []*ToolCall
	err := provider.StreamChat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "find users"}}}, func(ev StreamEvent) error {
		if ev.Type == EventToolCall {
			calls = append(calls, ev.ToolCall)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if len(calls) != 1 || calls[0].ID != "toolu_1" || calls[0].Name != "search_docs" {
		t.Fatalf("unexpected tool calls: %+v", calls)
	}
	var args map[string]interface{}
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil || args["query"] != "users" {
		t.Fatalf("unexpected tool args: %s err=%v", calls[0].Arguments, err)
	}
}

func TestAnthropicErrorsAndTestConnection(t *testing.T) {
	for _, status := range []int{401, 429, 500} {
		status := status
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"type":"error","error":{"type":"api_error","message":"provider failure"}}`)
		}))
		provider := testProvider(t, "anthropic", server.URL, "anthropic-secret", "", 5)
		err := provider.StreamChat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(StreamEvent) error { return nil })
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) {
			t.Fatalf("status %d: unexpected error %v", status, err)
		}
		if strings.Contains(err.Error(), "anthropic-secret") {
			t.Fatalf("error leaked the API key: %v", err)
		}
		server.Close()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"model":"claude-test","content":[{"type":"text","text":"pong"}]}`)
	}))
	defer server.Close()
	provider := testProvider(t, "anthropic", server.URL, "anthropic-key", "", 5)
	model, err := provider.TestConnection(context.Background())
	if err != nil || model != "claude-test" {
		t.Fatalf("anthropic test connection: model=%q err=%v", model, err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	slowProvider := testProvider(t, "anthropic", slow.URL, "anthropic-key", "", 5)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := slowProvider.StreamChat(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(StreamEvent) error { return nil }); err == nil {
		t.Fatal("expected anthropic timeout error")
	}
}

func TestValidateBaseURLRules(t *testing.T) {
	if _, err := ValidateBaseURL("https://api.openai.com/v1"); err != nil {
		t.Fatalf("https should be accepted: %v", err)
	}
	warning, err := ValidateBaseURL("http://localhost:11434/v1")
	if err != nil || warning == "" {
		t.Fatalf("local http should be accepted with warning: warning=%q err=%v", warning, err)
	}
	if _, err := ValidateBaseURL("http://example.com/v1"); err == nil {
		t.Fatal("public http must be rejected")
	}
	if _, err := ValidateBaseURL("https://user:pass@example.com/v1"); err == nil {
		t.Fatal("credentials in base URL must be rejected")
	}
	if _, err := ValidateBaseURL("ftp://example.com"); err == nil {
		t.Fatal("non-http scheme must be rejected")
	}
}
