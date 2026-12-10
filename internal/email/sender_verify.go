package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gjovanovicst/auth_api/internal/email/sendercheck"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// VerifySenderDomain runs SPF, DKIM and DMARC checks for the config's From address and
// stores the report on the config. A stored report younger than sendercheck.CacheTTL is
// returned as-is unless force is set, so reopening the page stays cheap.
func (s *Service) VerifySenderDomain(ctx context.Context, config *models.EmailServerConfig, force bool) (*sendercheck.Report, error) {
	if config == nil {
		return nil, errors.New("email server config is required")
	}

	if !force && config.SenderCheckedAt != nil && len(config.SenderCheckReport) > 0 &&
		!sendercheck.ReportAge(*config.SenderCheckedAt, time.Now().UTC()) {
		var stored sendercheck.Report
		if err := json.Unmarshal(config.SenderCheckReport, &stored); err == nil {
			return &stored, nil
		}
	}

	report := sendercheck.NewChecker().Check(ctx, config.FromAddress)

	if err := s.persistSenderCheck(config.ID, report); err != nil {
		// The lookup result is still useful to the caller; the persistence problem is
		// logged and will surface again on the next run.
		log.Printf("[email] failed to store the sender check for config %s: %v", config.ID, err)
	}

	return &report, nil
}

// persistSenderCheck writes the report to the config row.
func (s *Service) persistSenderCheck(id uuid.UUID, report sendercheck.Report) error {
	if s.repo == nil {
		return errors.New("email repository not initialized")
	}

	raw, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("marshal sender check: %w", err)
	}

	return s.repo.SaveSenderCheck(id, report.Status, raw, report.CheckedAt)
}
