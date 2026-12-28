package assistant

import (
	"context"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type assistantAISettingsStore struct {
	row *models.AISettings
}

func (s *assistantAISettingsStore) Load(context.Context) (*models.AISettings, error) {
	if s.row == nil {
		return nil, nil
	}
	copyRow := *s.row
	return &copyRow, nil
}

func (s *assistantAISettingsStore) Save(_ context.Context, row *models.AISettings) error {
	copyRow := *row
	s.row = &copyRow
	return nil
}

type assistantOrgSettingsStore struct {
	rows map[uuid.UUID]*models.OrganizationAISettings
}

func (s *assistantOrgSettingsStore) Load(_ context.Context, organizationID uuid.UUID) (*models.OrganizationAISettings, error) {
	if row := s.rows[organizationID]; row != nil {
		copyRow := *row
		return &copyRow, nil
	}
	return nil, nil
}

func (s *assistantOrgSettingsStore) Save(_ context.Context, row *models.OrganizationAISettings) error {
	copyRow := *row
	s.rows[row.OrganizationID] = &copyRow
	return nil
}

func TestAssistantUsesOrganisationProviderResolution(t *testing.T) {
	ctx := context.Background()
	orgID := uuid.New()
	deploymentStore := &assistantAISettingsStore{row: &models.AISettings{
		ID: models.AISettingsRowID, Enabled: true, Provider: "openai-compatible",
		BaseURL: "http://localhost:11434/v1", Model: "deployment-model",
		MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}}
	deployment := ai.NewSettingsService(deploymentStore, nil)
	deployment.Env = func(string) string { return "" }
	orgStore := &assistantOrgSettingsStore{rows: map[uuid.UUID]*models.OrganizationAISettings{
		orgID: {OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1", Model: "org-model", MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60},
	}}
	orgSettings := ai.NewOrganizationSettingsService(orgStore, nil, deployment)
	orgSettings.Env = func(string) string { return "" }
	service := NewService(nil, nil, nil)
	service.OrgSettings = orgSettings

	provider, config, _, err := service.provider(ctx, orgID)
	if err != nil || provider == nil || config.Model != "org-model" {
		t.Fatalf("provider=(%v,%+v,%v), want org BYO provider", provider, config, err)
	}
	status := service.Status(ctx, orgID)
	if !status.Available || status.ProviderSource != ai.OrganizationProviderSourceOrganisation || status.Model != "org-model" {
		t.Fatalf("status=%+v", status)
	}
	deploymentStore.row.Enabled = false
	status = service.Status(ctx, orgID)
	if status.Available || status.Reason == "" {
		t.Fatalf("global kill status=%+v", status)
	}
}
