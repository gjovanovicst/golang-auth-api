package ai

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveProviderSmoke is an optional, env-gated smoke test against a real provider. It is
// skipped during normal `go test`/CI runs (no network or API key required).
func TestLiveProviderSmoke(t *testing.T) {
	if os.Getenv("AI_LIVE_TEST") != "1" {
		t.Skip("set AI_LIVE_TEST=1 and AI_LIVE_PROVIDER/AI_LIVE_MODEL/AI_LIVE_API_KEY to run the live smoke")
	}
	providerName := strings.TrimSpace(os.Getenv("AI_LIVE_PROVIDER"))
	if providerName == "" {
		providerName = "openai-compatible"
	}
	model := strings.TrimSpace(os.Getenv("AI_LIVE_MODEL"))
	if model == "" {
		t.Fatal("AI_LIVE_MODEL is required for the live smoke")
	}
	apiKey := os.Getenv("AI_LIVE_API_KEY")
	if providerName == "anthropic" && apiKey == "" {
		t.Fatal("AI_LIVE_API_KEY is required for the Anthropic live smoke")
	}
	provider, err := NewProvider(ProviderConfig{
		Provider: providerName, BaseURL: os.Getenv("AI_LIVE_BASE_URL"), Model: model,
		APIKey: apiKey, MaxOutputTokens: 32, Temperature: 0, TimeoutSeconds: 30,
	})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var text strings.Builder
	err = provider.StreamChat(ctx, ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "Reply with the single word OK."}},
	}, func(event StreamEvent) error {
		if event.Type == EventDelta {
			text.WriteString(event.Text)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("live provider stream: %v", err)
	}
	if strings.TrimSpace(text.String()) == "" {
		t.Fatal("live provider returned no text")
	}
}
