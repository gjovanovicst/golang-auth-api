package assistant_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/ai/aitest"
	"github.com/gjovanovicst/auth_api/internal/aitools"
	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// goldenStore is a small offline Store fixture for golden assistant cases.
type goldenStore struct {
	mu            sync.Mutex
	conversations map[uuid.UUID]models.AssistantConversation
	messages      map[uuid.UUID][]models.AssistantMessage
}

func newGoldenStore() *goldenStore {
	return &goldenStore{conversations: map[uuid.UUID]models.AssistantConversation{}, messages: map[uuid.UUID][]models.AssistantMessage{}}
}
func (s *goldenStore) CreateConversation(_ context.Context, c *models.AssistantConversation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conversations[c.ID] = *c
	return nil
}
func (s *goldenStore) GetConversation(_ context.Context, id, adminID, orgID uuid.UUID) (*models.AssistantConversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.conversations[id]
	if !ok || c.AdminID != adminID || c.OrganizationID != orgID {
		return nil, assistant.ErrConversationNotFound
	}
	cp := c
	return &cp, nil
}
func (s *goldenStore) ListConversations(_ context.Context, adminID, orgID uuid.UUID, limit int) ([]models.AssistantConversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []models.AssistantConversation
	for _, c := range s.conversations {
		if c.AdminID == adminID && c.OrganizationID == orgID {
			out = append(out, c)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
func (s *goldenStore) DeleteConversation(_ context.Context, id, adminID, orgID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.conversations[id]
	if !ok || c.AdminID != adminID || c.OrganizationID != orgID {
		return false, nil
	}
	delete(s.conversations, id)
	delete(s.messages, id)
	return true, nil
}
func (s *goldenStore) UpdateConversationTitle(_ context.Context, id uuid.UUID, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.conversations[id]; ok {
		c.Title = title
		s.conversations[id] = c
	}
	return nil
}
func (s *goldenStore) TouchConversation(context.Context, uuid.UUID) error { return nil }
func (s *goldenStore) AddMessage(_ context.Context, m *models.AssistantMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages[m.ConversationID] = append(s.messages[m.ConversationID], *m)
	return nil
}
func (s *goldenStore) ListMessages(_ context.Context, id uuid.UUID) ([]models.AssistantMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]models.AssistantMessage(nil), s.messages[id]...), nil
}
func (s *goldenStore) DeleteExpired(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed int64
	for id, c := range s.conversations {
		if c.UpdatedAt.Before(before) {
			delete(s.conversations, id)
			delete(s.messages, id)
			removed++
		}
	}
	return removed, nil
}

func TestGoldenDocsQuestionUsesSearchTool(t *testing.T) {
	server := aitest.NewServer(
		aitest.Response{ToolCalls: []aitest.ToolCall{{ID: "call_docs", Name: "search_docs", Arguments: `{"query":"SCIM","limit":2}`}}, InputTokens: 20, OutputTokens: 5},
		aitest.Response{Text: "See the SCIM guide for provisioning and tokens.", InputTokens: 30, OutputTokens: 8},
	)
	defer server.Close()
	provider, err := ai.NewProvider(ai.ProviderConfig{
		Provider: "openai-compatible", BaseURL: server.OpenAIBaseURL(), Model: "fake-model",
		MaxOutputTokens: 128, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	service := assistant.NewService(newGoldenStore(), nil, aitools.NewRegistry(nil))
	service.ProviderFactory = func(context.Context) (ai.Provider, ai.ProviderConfig, string, error) {
		return provider, ai.ProviderConfig{Model: "fake-model"}, "", nil
	}
	adminID, orgID := uuid.New(), uuid.New()
	conversation, err := service.CreateConversation(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	var events []assistant.Event
	err = service.StreamMessage(context.Background(), adminID, orgID, conversation.ID, "How do I use SCIM?", assistant.PageContext{Path: "/gui/users", Page: "users"}, func(e assistant.Event) error {
		events = append(events, e)
		return nil
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	seen := map[string]bool{}
	for _, event := range events {
		seen[event.Type] = true
	}
	for _, want := range []string{"tool_call", "tool_result", "done"} {
		if !seen[want] {
			t.Errorf("missing event %q in %+v", want, events)
		}
	}
	requests := server.Requests()
	if len(requests) != 2 {
		t.Fatalf("expected 2 provider requests, got %d", len(requests))
	}
	if !strings.Contains(string(requests[0].Body), `"name":"search_docs"`) {
		t.Fatalf("first provider request did not expose search_docs tool: %s", requests[0].Body)
	}
	if !strings.Contains(string(requests[1].Body), `call_docs`) || !strings.Contains(string(requests[1].Body), `\"query\":\"SCIM\"`) {
		t.Fatalf("second provider request did not include search_docs args: %s", requests[1].Body)
	}
	if !strings.Contains(string(requests[1].Body), "26-scim.md") || !strings.Contains(string(requests[1].Body), "tool_data") {
		t.Fatalf("second provider request did not include bounded docs tool data: %s", requests[1].Body)
	}
}

func TestGoldenProviderFailureFailsClosed(t *testing.T) {
	server := aitest.NewServer(aitest.Response{Status: 500, ErrorBody: "upstream unavailable"})
	defer server.Close()
	provider, err := ai.NewProvider(ai.ProviderConfig{
		Provider: "openai-compatible", BaseURL: server.OpenAIBaseURL(), Model: "fake-model",
		MaxOutputTokens: 64, TimeoutSeconds: 2,
	})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	service := assistant.NewService(newGoldenStore(), nil, assistant.EmptyTools{})
	service.ProviderFactory = func(context.Context) (ai.Provider, ai.ProviderConfig, string, error) {
		return provider, ai.ProviderConfig{Model: "fake-model"}, "", nil
	}
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	var events []assistant.Event
	_ = service.StreamMessage(context.Background(), adminID, orgID, conversation.ID, "Hello", assistant.PageContext{}, func(e assistant.Event) error {
		events = append(events, e)
		return nil
	})
	foundError := false
	for _, event := range events {
		if event.Type == "error" {
			foundError = true
			if !strings.Contains(event.Error, "HTTP 500") {
				t.Fatalf("provider error was not surfaced: %+v", event)
			}
		}
	}
	if !foundError {
		t.Fatalf("expected fail-closed error event, got %+v", events)
	}
	// The fake provider is still reachable (no crash); the provider request body is valid JSON.
	if body := server.LastRequest().Body; !json.Valid(body) {
		t.Fatalf("provider request body was not valid JSON: %s", body)
	}
}
