package aitest_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/ai/aitest"
)

func newFakeProvider(t *testing.T, providerName, baseURL, apiKey string) ai.Provider {
	t.Helper()
	provider, err := ai.NewProvider(ai.ProviderConfig{
		Provider: providerName, BaseURL: baseURL, Model: "fake-model",
		APIKey: apiKey, MaxOutputTokens: 64, Temperature: 0.2, TimeoutSeconds: 2,
	})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	return provider
}

func TestFakeProviderOpenAIAndAnthropicStreaming(t *testing.T) {
	for _, tc := range []struct {
		name     string
		provider string
		baseURL  func(*aitest.Server) string
		toolID   string
	}{
		{"openai", "openai-compatible", (*aitest.Server).OpenAIBaseURL, "call_oai"},
		{"anthropic", "anthropic", (*aitest.Server).AnthropicBaseURL, "call_ant"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := aitest.NewServer(
				aitest.Response{
					Text: "Hello world", InputTokens: 4, OutputTokens: 2,
					ToolCalls: []aitest.ToolCall{{ID: tc.toolID, Name: "search_docs", Arguments: `{"query":"scim"}`}},
				},
			)
			defer server.Close()
			provider := newFakeProvider(t, tc.provider, tc.baseURL(server), "test-key")
			var text strings.Builder
			var calls []*ai.ToolCall
			var usage *ai.Usage
			err := provider.StreamChat(context.Background(), ai.ChatRequest{
				Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}},
				Tools:    []ai.ToolDefinition{{Name: "search_docs", Description: "search", Parameters: []byte(`{"type":"object"}`)}},
			}, func(ev ai.StreamEvent) error {
				switch ev.Type {
				case ai.EventDelta:
					text.WriteString(ev.Text)
				case ai.EventToolCall:
					calls = append(calls, ev.ToolCall)
				case ai.EventUsage:
					usage = ev.Usage
				}
				return nil
			})
			if err != nil {
				t.Fatalf("stream: %v", err)
			}
			if text.String() != "Hello world" {
				t.Fatalf("text=%q", text.String())
			}
			if len(calls) != 1 || calls[0].Name != "search_docs" || calls[0].ID != tc.toolID || string(calls[0].Arguments) != `{"query":"scim"}` {
				t.Fatalf("tool calls=%+v", calls)
			}
			if usage == nil || usage.InputTokens != 4 || usage.OutputTokens != 2 {
				t.Fatalf("usage=%+v", usage)
			}
			requests := server.Requests()
			if len(requests) != 1 {
				t.Fatalf("captured requests=%d, want 1", len(requests))
			}
			if !strings.Contains(string(requests[0].Body), `"stream":true`) {
				t.Fatalf("fake provider did not receive a stream request: %s", requests[0].Body)
			}
		})
	}
}

func TestFakeProviderErrorsTimeoutsAndRawStreams(t *testing.T) {
	secret := "sk-fake-secret-value"
	server := aitest.NewServer(
		aitest.Response{Status: 429, ErrorBody: "rate limited " + secret},
		aitest.Response{Delay: 300 * time.Millisecond, Text: "late"},
		aitest.Response{Raw: "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n", ContentType: "text/event-stream"},
	)
	defer server.Close()
	provider := newFakeProvider(t, "openai-compatible", server.OpenAIBaseURL(), secret)
	err := provider.StreamChat(context.Background(), ai.ChatRequest{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}, func(ai.StreamEvent) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "HTTP 429") || strings.Contains(err.Error(), secret) {
		t.Fatalf("429 error=%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err = provider.StreamChat(ctx, ai.ChatRequest{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}, func(ai.StreamEvent) error { return nil })
	if err == nil || ctx.Err() == nil {
		t.Fatalf("timeout error=%v ctx=%v", err, ctx.Err())
	}
	if err := provider.StreamChat(context.Background(), ai.ChatRequest{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}, func(ai.StreamEvent) error { return nil }); err != nil {
		t.Fatalf("raw stream should parse: %v", err)
	}
}

func TestFakeProviderExhaustedScript(t *testing.T) {
	server := aitest.NewServer()
	defer server.Close()
	provider := newFakeProvider(t, "openai-compatible", server.OpenAIBaseURL(), "")
	err := provider.StreamChat(context.Background(), ai.ChatRequest{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}, func(ai.StreamEvent) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("exhausted script error=%v", err)
	}
}
