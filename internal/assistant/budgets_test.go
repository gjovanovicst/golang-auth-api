package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type budgetMemoryStore struct {
	*memoryStore
	adminSummary UsageSummary
	orgSummary   UsageSummary
}

func (s *budgetMemoryStore) UsageSince(context.Context, uuid.UUID, uuid.UUID, time.Time) (UsageSummary, error) {
	return s.adminSummary, nil
}

func (s *budgetMemoryStore) OrganizationUsageSince(context.Context, uuid.UUID, time.Time) (UsageSummary, error) {
	return s.orgSummary, nil
}

type budgetOrgSettingsStore struct {
	row *models.OrganizationAISettings
}

func (s *budgetOrgSettingsStore) Load(context.Context, uuid.UUID) (*models.OrganizationAISettings, error) {
	if s.row == nil {
		return nil, nil
	}
	copyRow := *s.row
	return &copyRow, nil
}

func (s *budgetOrgSettingsStore) Save(_ context.Context, row *models.OrganizationAISettings) error {
	copyRow := *row
	s.row = &copyRow
	return nil
}

func newBudgetService(t *testing.T, orgRow *models.OrganizationAISettings, admin, org UsageSummary, provider *fakeProvider) (*Service, *budgetMemoryStore) {
	t.Helper()
	store := &budgetMemoryStore{memoryStore: newMemoryStore(), adminSummary: admin, orgSummary: org}
	service := newAssistantTestService(store, provider, EmptyTools{})
	if orgRow != nil {
		service.OrgSettings = ai.NewOrganizationSettingsService(&budgetOrgSettingsStore{row: orgRow}, nil, nil)
		service.OrgSettings.Env = func(string) string { return "" }
	}
	return service, store
}

func TestUsageAndOrganisationBudgetWarning(t *testing.T) {
	orgID := uuid.New()
	orgRow := &models.OrganizationAISettings{
		OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeDefault,
		DailyTokenBudget: 100, MonthlyTokenBudget: 500, PerAdminDailyTokenLimit: 200,
		WarningThresholdPercent: 80,
	}
	provider := &fakeProvider{}
	service, _ := newBudgetService(t, orgRow, UsageSummary{InputTokens: 10, OutputTokens: 5}, UsageSummary{InputTokens: 80, OutputTokens: 10}, provider)
	service.DailyTokenLimit = 1000
	usage, err := service.Usage(context.Background(), uuid.New(), orgID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.DailyLimit != 200 || usage.OrganizationDailyTokens != 90 || usage.OrganizationDailyLimit != 100 ||
		usage.OrganizationMonthlyLimit != 500 || usage.OrganizationMonthlyTokens != 90 {
		t.Fatalf("unexpected usage info: %+v", usage)
	}
	if usage.Warning == "" || !strings.Contains(usage.Warning, "daily") {
		t.Fatalf("expected 90%% daily warning, got %+v", usage)
	}
}

func TestBudgetStopsBeforeProviderCall(t *testing.T) {
	orgID, adminID := uuid.New(), uuid.New()
	orgRow := &models.OrganizationAISettings{
		OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeDefault,
		DailyTokenBudget: 100, WarningThresholdPercent: 80,
	}
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: "should not happen"}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service, _ := newBudgetService(t, orgRow, UsageSummary{}, UsageSummary{InputTokens: 100}, provider)
	conversation, err := service.CreateConversation(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatal(err)
	}
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Hello")
	if !hasEvent(events, "error") || provider.calls != 0 {
		t.Fatalf("budget stop events=%+v calls=%d", events, provider.calls)
	}
}

func TestPerAdminOrgLimitOnlyTightens(t *testing.T) {
	orgID, adminID := uuid.New(), uuid.New()
	orgRow := &models.OrganizationAISettings{
		OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeDefault,
		PerAdminDailyTokenLimit: 50, WarningThresholdPercent: 80,
	}
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service, _ := newBudgetService(t, orgRow, UsageSummary{InputTokens: 50}, UsageSummary{}, provider)
	service.DailyTokenLimit = 1000
	conversation, err := service.CreateConversation(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatal(err)
	}
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Hello")
	if !hasEvent(events, "error") || provider.calls != 0 {
		t.Fatalf("tightened per-admin cap events=%+v calls=%d", events, provider.calls)
	}
}

func TestBudgetWarningAllowsCallAndMonthlyBudgetStops(t *testing.T) {
	ctx := context.Background()
	orgID, adminID := uuid.New(), uuid.New()
	orgRow := &models.OrganizationAISettings{
		OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeDefault,
		DailyTokenBudget: 100, WarningThresholdPercent: 80,
	}
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: "ok"}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service, _ := newBudgetService(t, orgRow, UsageSummary{}, UsageSummary{InputTokens: 85}, provider)
	conversation, err := service.CreateConversation(ctx, adminID, orgID)
	if err != nil {
		t.Fatal(err)
	}
	events := collectEvents(t, service, adminID, orgID, conversation.ID, "Hello")
	if !hasEvent(events, "warning") || !hasEvent(events, "done") || provider.calls == 0 {
		t.Fatalf("warning should allow the call: events=%+v calls=%d", events, provider.calls)
	}

	orgRow.DailyTokenBudget = 0
	orgRow.MonthlyTokenBudget = 100
	provider2 := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service2, _ := newBudgetService(t, orgRow, UsageSummary{}, UsageSummary{InputTokens: 100}, provider2)
	conversation2, err := service2.CreateConversation(ctx, adminID, orgID)
	if err != nil {
		t.Fatal(err)
	}
	events2 := collectEvents(t, service2, adminID, orgID, conversation2.ID, "Hello")
	if !hasEvent(events2, "error") || provider2.calls != 0 {
		t.Fatalf("monthly budget should stop the call: events=%+v calls=%d", events2, provider2.calls)
	}
}

func TestMissingProviderUsageIsEstimatedAndPersisted(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, _ ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: "estimated reply"}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	adminID, orgID := uuid.New(), uuid.New()
	conversation, err := service.CreateConversation(context.Background(), adminID, orgID)
	if err != nil {
		t.Fatal(err)
	}
	_ = collectEvents(t, service, adminID, orgID, conversation.ID, "Hello")
	messages, err := store.ListMessages(context.Background(), conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	var assistantMessage *models.AssistantMessage
	for i := range messages {
		if messages[i].Role == "assistant" {
			assistantMessage = &messages[i]
		}
	}
	if assistantMessage == nil {
		t.Fatal("assistant message was not persisted")
	}
	if assistantMessage.UsageSource != "estimated" || assistantMessage.InputTokens == 0 || assistantMessage.OutputTokens == 0 {
		t.Fatalf("missing usage was not estimated: %+v", assistantMessage)
	}
	if assistantMessage.Model != "fake-model" {
		t.Fatalf("provider model not recorded: %+v", assistantMessage)
	}
}
