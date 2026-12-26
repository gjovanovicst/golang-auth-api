package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type memoryStore struct {
	mu            sync.Mutex
	conversations map[uuid.UUID]models.AssistantConversation
	messages      map[uuid.UUID][]models.AssistantMessage
}

func newMemoryStore() *memoryStore {
	return &memoryStore{conversations: map[uuid.UUID]models.AssistantConversation{}, messages: map[uuid.UUID][]models.AssistantMessage{}}
}

func (s *memoryStore) CreateConversation(_ context.Context, conversation *models.AssistantConversation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conversations[conversation.ID] = *conversation
	return nil
}

func (s *memoryStore) GetConversation(_ context.Context, id, adminID, orgID uuid.UUID) (*models.AssistantConversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conversation, ok := s.conversations[id]
	if !ok || conversation.AdminID != adminID || conversation.OrganizationID != orgID {
		return nil, ErrConversationNotFound
	}
	copyRow := conversation
	return &copyRow, nil
}

func (s *memoryStore) ListConversations(_ context.Context, adminID, orgID uuid.UUID, limit int) ([]models.AssistantConversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []models.AssistantConversation
	for _, conversation := range s.conversations {
		if conversation.AdminID == adminID && conversation.OrganizationID == orgID {
			result = append(result, conversation)
			if limit > 0 && len(result) >= limit {
				break
			}
		}
	}
	return result, nil
}

func (s *memoryStore) DeleteConversation(_ context.Context, id, adminID, orgID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conversation, ok := s.conversations[id]
	if !ok || conversation.AdminID != adminID || conversation.OrganizationID != orgID {
		return false, nil
	}
	delete(s.conversations, id)
	delete(s.messages, id)
	return true, nil
}

func (s *memoryStore) UpdateConversationTitle(_ context.Context, id uuid.UUID, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conversation, ok := s.conversations[id]
	if !ok {
		return ErrConversationNotFound
	}
	conversation.Title = title
	conversation.UpdatedAt = time.Now()
	s.conversations[id] = conversation
	return nil
}

func (s *memoryStore) TouchConversation(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conversation, ok := s.conversations[id]
	if !ok {
		return nil
	}
	conversation.UpdatedAt = time.Now()
	s.conversations[id] = conversation
	return nil
}

func (s *memoryStore) AddMessage(_ context.Context, message *models.AssistantMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages[message.ConversationID] = append(s.messages[message.ConversationID], *message)
	return nil
}

func (s *memoryStore) ListMessages(_ context.Context, conversationID uuid.UUID) ([]models.AssistantMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]models.AssistantMessage(nil), s.messages[conversationID]...), nil
}

func (s *memoryStore) DeleteExpired(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed int64
	for id, conversation := range s.conversations {
		if conversation.UpdatedAt.Before(before) {
			delete(s.conversations, id)
			delete(s.messages, id)
			removed++
		}
	}
	return removed, nil
}

type fakeProvider struct {
	mu        sync.Mutex
	responses []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error
	requests  []ai.ChatRequest
	calls     int
}

func (p *fakeProvider) Name() string { return "fake" }
func (p *fakeProvider) TestConnection(context.Context) (string, error) {
	return "fake-model", nil
}
func (p *fakeProvider) StreamChat(ctx context.Context, req ai.ChatRequest, emit func(ai.StreamEvent) error) error {
	p.mu.Lock()
	index := p.calls
	p.calls++
	p.requests = append(p.requests, req)
	var response func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error
	if index < len(p.responses) {
		response = p.responses[index]
	}
	p.mu.Unlock()
	if response == nil {
		return errors.New("no fake response configured")
	}
	return response(ctx, req, emit)
}

type fakeTools struct {
	calls []ai.ToolCall
}

func (t *fakeTools) Definitions() []ai.ToolDefinition {
	return []ai.ToolDefinition{{Name: "lookup_user", Description: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}}
}
func (t *fakeTools) Execute(_ context.Context, call ai.ToolCall, _, _ uuid.UUID) (string, error) {
	t.calls = append(t.calls, call)
	return "user result", nil
}

func newAssistantTestService(store Store, provider ai.Provider, tools ToolRegistry) *Service {
	service := NewService(store, nil, tools)
	service.ProviderFactory = func(context.Context) (ai.Provider, ai.ProviderConfig, string, error) {
		return provider, ai.ProviderConfig{Model: "fake-model"}, "", nil
	}
	return service
}

func collectEvents(t *testing.T, service *Service, adminID, orgID, convID uuid.UUID, message string) []Event {
	t.Helper()
	var events []Event
	err := service.StreamMessage(context.Background(), adminID, orgID, convID, message, PageContext{Path: "/gui/users", Page: "users"}, func(event Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("stream message: %v", err)
	}
	return events
}

func hasEvent(events []Event, eventType string) bool {
	for _, event := range events {
		if event.Type == eventType {
			return true
		}
	}
	return false
}

func TestSystemPromptLanguageRule(t *testing.T) {
	prompt := buildSystemPrompt(PageContext{Path: "/gui/users", Page: "users"}, uuid.New(), uuid.New())
	for _, want := range []string{"latest user message", "every language", "applies", "Serbian", "never substitute Russian", "mirror its script"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("system prompt is missing language rule %q", want)
		}
	}
}

func TestStreamMessageTextAndUsage(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: "Hello"}); err != nil {
				return err
			}
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: " world"}); err != nil {
				return err
			}
			if err := emit(ai.StreamEvent{Type: ai.EventUsage, Usage: &ai.Usage{InputTokens: 7, OutputTokens: 3, TotalTokens: 10}}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone, FinishReason: "stop"})
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	adminID, orgID := uuid.New(), uuid.New()
	conversation, err := service.CreateConversation(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Hello assistant")
	if !hasEvent(events, "delta") || !hasEvent(events, "done") {
		t.Fatalf("expected delta and done events: %+v", events)
	}
	var done Event
	for _, event := range events {
		if event.Type == "done" {
			done = event
		}
	}
	if done.ContentHTML != "<p>Hello world</p>" || done.InputTokens != 7 || done.OutputTokens != 3 {
		t.Fatalf("unexpected done event: %+v", done)
	}
	messages, _ := store.ListMessages(context.Background(), conversation.ID)
	if len(messages) != 2 || messages[1].Role != "assistant" || messages[1].InputTokens != 7 || messages[1].OutputTokens != 3 {
		t.Fatalf("usage/messages not persisted: %+v", messages)
	}
	history, err := service.History(context.Background(), conversation.ID, adminID, orgID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history.Messages) != 2 || history.Messages[1].ContentHTML != "<p>Hello world</p>" {
		t.Fatalf("unexpected history: %+v", history)
	}
	if history.Title != "Hello assistant" {
		t.Fatalf("conversation title not set from first message: %q", history.Title)
	}
}

func TestStreamMessageToolLoop(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			if err := emit(ai.StreamEvent{Type: ai.EventToolCall, ToolCall: &ai.ToolCall{ID: "call_1", Name: "lookup_user", Arguments: json.RawMessage(`{"email":"a@example.com"}`)}}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone, FinishReason: "tool_calls"})
		},
		func(_ context.Context, req ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			found := false
			for _, message := range req.Messages {
				if message.Role == "tool" && message.ToolCallID == "call_1" && strings.Contains(message.Content, "user result") {
					found = true
				}
			}
			if !found {
				t.Errorf("second provider call did not include the tool result: %+v", req.Messages)
			}
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: "Found it"}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone, FinishReason: "stop"})
		},
	}}
	tools := &fakeTools{}
	service := newAssistantTestService(store, provider, tools)
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Find a user")
	if !hasEvent(events, "tool_call") || !hasEvent(events, "tool_result") || !hasEvent(events, "done") {
		t.Fatalf("missing tool events: %+v", events)
	}
	if len(tools.calls) != 1 || tools.calls[0].Name != "lookup_user" {
		t.Fatalf("tool was not executed exactly once: %+v", tools.calls)
	}
	if provider.calls != 2 {
		t.Fatalf("expected two provider steps, got %d", provider.calls)
	}
	history, _ := service.History(context.Background(), conversation.ID, adminID, orgID)
	if len(history.Messages) != 3 {
		t.Fatalf("expected user + tool step + final assistant messages, got %+v", history.Messages)
	}
	if len(history.Messages[1].ToolCalls) != 1 || history.Messages[1].ToolCalls[0].Status != "done" {
		t.Fatalf("tool call summary missing: %+v", history.Messages[1])
	}
}

func TestStreamMessageMaxSteps(t *testing.T) {
	store := newMemoryStore()
	responses := make([]func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error, 5)
	for i := range responses {
		responses[i] = func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			if err := emit(ai.StreamEvent{Type: ai.EventToolCall, ToolCall: &ai.ToolCall{ID: "call_loop", Name: "lookup_user", Arguments: json.RawMessage(`{}`)}}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone, FinishReason: "tool_calls"})
		}
	}
	provider := &fakeProvider{responses: responses}
	service := newAssistantTestService(store, provider, &fakeTools{})
	service.MaxSteps = 2
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Loop")
	var errorEvent *Event
	for i := range events {
		if events[i].Type == "error" {
			errorEvent = &events[i]
		}
	}
	if errorEvent == nil || !strings.Contains(errorEvent.Error, "maximum number of tool steps") {
		t.Fatalf("expected max-step error, got %+v", events)
	}
	if provider.calls != 2 {
		t.Fatalf("expected exactly two provider steps, got %d", provider.calls)
	}
}

func TestStreamMessageProviderErrorAndCancel(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error {
			return errors.New("AI provider error (HTTP 500): provider failure")
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Trigger error")
	if !hasEvent(events, "error") {
		t.Fatalf("expected error event: %+v", events)
	}
	messages, _ := store.ListMessages(context.Background(), conversation.ID)
	if len(messages) != 1 || messages[0].Role != "user" {
		t.Fatalf("provider failure must not persist an assistant message: %+v", messages)
	}

	started := make(chan struct{})
	slow := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(ctx context.Context, _ ai.ChatRequest, _ func(ai.StreamEvent) error) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	}}
	slowService := newAssistantTestService(store, slow, EmptyTools{})
	slowConversation, _ := slowService.CreateConversation(context.Background(), adminID, orgID)
	var slowEvents []Event
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = slowService.StreamMessage(context.Background(), adminID, orgID, slowConversation.ID, "Wait", PageContext{}, func(event Event) error {
			slowEvents = append(slowEvents, event)
			return nil
		})
	}()
	<-started
	slowService.Cancel(slowConversation.ID)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled stream did not stop")
	}
	cancelled := false
	for _, event := range slowEvents {
		if event.Type == "done" && event.Cancelled {
			cancelled = true
		}
	}
	if !cancelled {
		t.Fatalf("expected cancelled done event, got %+v", slowEvents)
	}
}

func TestStreamMessageRateLimit(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			_ = emit(ai.StreamEvent{Type: ai.EventDelta, Text: "ok"})
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	service.RateLimitPerMinute = 1
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	first := collectEvents(t, service, adminID, orgID, conversation.ID, "first")
	if !hasEvent(first, "done") {
		t.Fatalf("first message failed: %+v", first)
	}
	second := collectEvents(t, service, adminID, orgID, conversation.ID, "second")
	if !hasEvent(second, "error") {
		t.Fatalf("second message should hit rate limit: %+v", second)
	}
	if provider.calls != 1 {
		t.Fatalf("rate-limited message must not call the provider: %d calls", provider.calls)
	}
}

func TestConversationIsolationAndRetention(t *testing.T) {
	store := newMemoryStore()
	service := newAssistantTestService(store, &fakeProvider{}, EmptyTools{})
	adminA, adminB, orgA, orgB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminA, orgA)
	if _, err := service.GetConversation(context.Background(), conversation.ID, adminB, orgA); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("another admin must not read the conversation, got %v", err)
	}
	if _, err := service.History(context.Background(), conversation.ID, adminA, orgB); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("another organisation must not read the conversation, got %v", err)
	}
	if err := service.DeleteConversation(context.Background(), conversation.ID, adminB, orgA); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("another admin must not delete the conversation, got %v", err)
	}

	fixedNow := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	service.Now = func() time.Time { return fixedNow }
	oldConversation, _ := service.CreateConversation(context.Background(), adminA, orgA)
	currentConversation, _ := service.CreateConversation(context.Background(), adminA, orgA)
	store.mu.Lock()
	old := store.conversations[oldConversation.ID]
	old.UpdatedAt = fixedNow.AddDate(0, 0, -40)
	store.conversations[oldConversation.ID] = old
	store.messages[oldConversation.ID] = []models.AssistantMessage{{Role: "user", Content: "old", ConversationID: oldConversation.ID}}
	store.mu.Unlock()
	removed, err := service.CleanupExpired(context.Background())
	if err != nil || removed != 1 {
		t.Fatalf("cleanup removed=%d err=%v", removed, err)
	}
	if _, err := service.GetConversation(context.Background(), oldConversation.ID, adminA, orgA); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("expired conversation still exists: %v", err)
	}
	if _, err := service.GetConversation(context.Background(), currentConversation.ID, adminA, orgA); err != nil {
		t.Fatalf("current conversation was removed: %v", err)
	}
	if _, err := service.GetConversation(context.Background(), conversation.ID, adminA, orgA); err != nil {
		t.Fatalf("conversation outside retention was removed: %v", err)
	}
}

func TestStreamMessageTrimsLongHistory(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			_ = emit(ai.StreamEvent{Type: ai.EventDelta, Text: "ok"})
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	service.MaxHistoryMessages = 2
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	for i := 0; i < 6; i++ {
		_ = store.AddMessage(context.Background(), &models.AssistantMessage{ID: uuid.New(), ConversationID: conversation.ID, Role: "user", Content: "old message", CreatedAt: time.Now()})
	}
	collectEvents(t, service, adminID, orgID, conversation.ID, "latest")
	if len(provider.requests) != 1 {
		t.Fatalf("expected one provider request, got %d", len(provider.requests))
	}
	messages := provider.requests[0].Messages
	if len(messages) != 3 || messages[0].Role != "system" || messages[len(messages)-1].Content != "latest" {
		t.Fatalf("history was not trimmed to the configured budget: %+v", messages)
	}
	oldCount := 0
	for _, message := range messages[1:] {
		if message.Content == "old message" {
			oldCount++
		}
	}
	if oldCount > 1 {
		t.Fatalf("too many old messages remained in trimmed history: %+v", messages)
	}
}
