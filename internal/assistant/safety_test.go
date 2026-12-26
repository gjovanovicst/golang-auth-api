package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/google/uuid"
)

type usageMemoryStore struct {
	*memoryStore
	summary UsageSummary
}

func (s *usageMemoryStore) UsageSince(context.Context, uuid.UUID, uuid.UUID, time.Time) (UsageSummary, error) {
	return s.summary, nil
}

func TestUsageSummaryAndDailyTokenLimit(t *testing.T) {
	store := &usageMemoryStore{
		memoryStore: newMemoryStore(),
		summary:     UsageSummary{InputTokens: 100, OutputTokens: 50, Messages: 4},
	}
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			_ = emit(ai.StreamEvent{Type: ai.EventDelta, Text: "ok"})
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	service.DailyTokenLimit = 150
	adminID, orgID := uuid.New(), uuid.New()
	usage, err := service.Usage(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.Window.InputTokens != 100 || usage.Window.OutputTokens != 50 || usage.DailyTokens != 150 || usage.DailyLimit != 150 {
		t.Fatalf("unexpected usage info: %+v", usage)
	}
	conversation, err := service.CreateConversation(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Hello")
	if !hasEvent(events, "error") {
		t.Fatalf("daily token cap should emit error: %+v", events)
	}
	if provider.calls != 0 {
		t.Fatalf("provider was called after the daily cap: %d", provider.calls)
	}
}
