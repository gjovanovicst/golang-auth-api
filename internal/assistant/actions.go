package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/audit"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Action statuses.
const (
	ActionPending   = "pending"
	ActionExecuting = "executing"
	ActionCompleted = "completed"
	ActionFailed    = "failed"
	ActionCancelled = "cancelled"
	ActionExpired   = "expired"
)

// Action lifetime and destructive-confirmation word.
const (
	ActionTTL             = 10 * time.Minute
	ActionDeleteWord      = "DELETE"
	ActionProposalEvent   = "action_proposal"
	ErrActionNotFound     = "assistant action not found"
	ErrActionExpired      = "assistant action has expired"
	ErrActionCancelled    = "assistant action was cancelled"
	ErrActionAlreadyDone  = "assistant action is already being confirmed"
	ErrActionFailed       = "assistant action failed"
	ErrActionSession      = "assistant action belongs to another session"
	ErrActionTypedConfirm = "type the confirmation word to continue"
	ErrActionConfirm      = "assistant action requires confirmation"
)

// ErrAction carries safe messages for the confirmation endpoints.
type ErrAction struct{ Message string }

func (e *ErrAction) Error() string { return e.Message }

func actionError(message string) error { return &ErrAction{Message: message} }

// ActionProposal is returned by a write tool without changing any state. The service stores
// it as a pending action and asks the human to confirm.
type ActionProposal struct {
	Tool                      string
	Summary                   string
	Target                    string
	AppID                     *uuid.UUID
	Args                      json.RawMessage
	RequiresTypedConfirmation bool
	ConfirmationWord          string
}

// ActionCard is the safe, browser-facing pending action representation.
type ActionCard struct {
	ID                        string     `json:"id"`
	ConversationID            string     `json:"conversation_id"`
	Tool                      string     `json:"tool"`
	Summary                   string     `json:"summary"`
	Target                    string     `json:"target"`
	AppID                     *uuid.UUID `json:"app_id,omitempty"`
	Status                    string     `json:"status"`
	ExpiresAt                 time.Time  `json:"expires_at"`
	RequiresTypedConfirmation bool       `json:"requires_typed_confirmation,omitempty"`
	ConfirmationWord          string     `json:"confirmation_word,omitempty"`
}

// ActionResult is returned after confirmation/cancellation.
type ActionResult struct {
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
}

// WriteToolRegistry is implemented by the tool registry when write tools are enabled. A
// write tool is never executed by Execute: the service asks it for a proposal, stores the
// pending action and only executes it after a human POSTs confirmation.
type WriteToolRegistry interface {
	IsWriteTool(name string) bool
	ProposeWrite(ctx context.Context, call ai.ToolCall, adminID, organizationID, conversationID uuid.UUID, sessionID string) (ActionProposal, error)
}

// WriteToolExecutor executes a previously proposed action; only the confirmation service
// calls it, after the pending action has been atomically claimed.
type WriteToolExecutor interface {
	ExecuteWrite(ctx context.Context, call ai.ToolCall, organizationID, adminID uuid.UUID) (string, error)
}

// ActionStore persists pending actions with admin/org/session binding and one-time claims.
type ActionStore interface {
	Create(ctx context.Context, action *models.AssistantAction) error
	Get(ctx context.Context, id, adminID, organizationID uuid.UUID) (*models.AssistantAction, error)
	Claim(ctx context.Context, id, adminID, organizationID uuid.UUID, sessionID string, now time.Time) (*models.AssistantAction, bool, error)
	Complete(ctx context.Context, id uuid.UUID, result string, now time.Time) error
	Fail(ctx context.Context, id uuid.UUID, message string, now time.Time) error
	Cancel(ctx context.Context, id, adminID, organizationID uuid.UUID, sessionID string, now time.Time) (bool, error)
}

// GormActionStore is the production ActionStore.
type GormActionStore struct{ DB *gorm.DB }

func NewGormActionStore(db *gorm.DB) *GormActionStore { return &GormActionStore{DB: db} }

func (s *GormActionStore) Create(ctx context.Context, action *models.AssistantAction) error {
	return s.DB.WithContext(ctx).Create(action).Error
}

func (s *GormActionStore) Get(ctx context.Context, id, adminID, organizationID uuid.UUID) (*models.AssistantAction, error) {
	var action models.AssistantAction
	err := s.DB.WithContext(ctx).Where("id = ? AND admin_id = ? AND organization_id = ?", id, adminID, organizationID).First(&action).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, actionError(ErrActionNotFound)
	}
	if err != nil {
		return nil, err
	}
	return &action, nil
}

func (s *GormActionStore) Claim(ctx context.Context, id, adminID, organizationID uuid.UUID, sessionID string, now time.Time) (*models.AssistantAction, bool, error) {
	var action models.AssistantAction
	claimed := false
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND admin_id = ? AND organization_id = ?", id, adminID, organizationID).
			First(&action).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return actionError(ErrActionNotFound)
		}
		if err != nil {
			return err
		}
		if action.SessionID == "" || action.SessionID != sessionID {
			return actionError(ErrActionSession)
		}
		switch action.Status {
		case ActionCompleted:
			return nil
		case ActionCancelled:
			return actionError(ErrActionCancelled)
		case ActionExpired:
			return actionError(ErrActionExpired)
		case ActionFailed:
			return actionError(ErrActionFailed)
		case ActionExecuting:
			return actionError(ErrActionAlreadyDone)
		case ActionPending:
			if now.After(action.ExpiresAt) {
				if uerr := tx.Model(&models.AssistantAction{}).Where("id = ?", id).Update("status", ActionExpired).Error; uerr != nil {
					return uerr
				}
				return actionError(ErrActionExpired)
			}
			res := tx.Model(&models.AssistantAction{}).Where("id = ? AND status = ?", id, ActionPending).
				Updates(map[string]any{"status": ActionExecuting, "confirmed_at": now, "updated_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return actionError(ErrActionAlreadyDone)
			}
			action.Status = ActionExecuting
			action.ConfirmedAt = &now
			claimed = true
			return nil
		default:
			return actionError(ErrActionAlreadyDone)
		}
	})
	return &action, claimed, err
}

func (s *GormActionStore) Complete(ctx context.Context, id uuid.UUID, result string, now time.Time) error {
	return s.DB.WithContext(ctx).Model(&models.AssistantAction{}).Where("id = ?", id).Updates(map[string]any{
		"status": ActionCompleted, "result": result, "completed_at": now, "updated_at": now,
	}).Error
}

func (s *GormActionStore) Fail(ctx context.Context, id uuid.UUID, message string, now time.Time) error {
	return s.DB.WithContext(ctx).Model(&models.AssistantAction{}).Where("id = ?", id).Updates(map[string]any{
		"status": ActionFailed, "error": message, "updated_at": now,
	}).Error
}

func (s *GormActionStore) Cancel(ctx context.Context, id, adminID, organizationID uuid.UUID, sessionID string, now time.Time) (bool, error) {
	cancelled := false
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var action models.AssistantAction
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND admin_id = ? AND organization_id = ?", id, adminID, organizationID).
			First(&action).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return actionError(ErrActionNotFound)
		}
		if err != nil {
			return err
		}
		if action.SessionID == "" || action.SessionID != sessionID {
			return actionError(ErrActionSession)
		}
		if action.Status != ActionPending {
			return nil
		}
		res := tx.Model(&models.AssistantAction{}).Where("id = ? AND status = ?", id, ActionPending).
			Updates(map[string]any{"status": ActionCancelled, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		cancelled = res.RowsAffected == 1
		return nil
	})
	return cancelled, err
}

// recordAIAction is a seam for tests; production writes through the audit package.
var recordAIAction = audit.RecordAIAction

func actionArgsHash(args json.RawMessage) string {
	sum := sha256.Sum256(args)
	return hex.EncodeToString(sum[:])
}

func newActionID() uuid.UUID {
	if id, err := uuid.NewRandom(); err == nil {
		return id
	}
	return uuid.New()
}

// WithGUISession stores the signed-in admin's GUI session id in the turn context.
func WithGUISession(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, strings.TrimSpace(sessionID))
}

// WithAdminActor stores the audit actor name in the turn context.
func WithAdminActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorContextKey{}, strings.TrimSpace(actor))
}

type sessionContextKey struct{}
type actorContextKey struct{}

func sessionFromContext(ctx context.Context) string {
	if value, ok := ctx.Value(sessionContextKey{}).(string); ok {
		return value
	}
	return ""
}

func actorFromContext(ctx context.Context, fallback string) string {
	if value, ok := ctx.Value(actorContextKey{}).(string); ok && value != "" {
		return value
	}
	return fallback
}

// ActionCard converts a persisted action into the safe browser representation.
func (s *Service) actionCard(action *models.AssistantAction) *ActionCard {
	if action == nil {
		return nil
	}
	return &ActionCard{
		ID: action.ID.String(), ConversationID: action.ConversationID.String(),
		Tool: action.ToolName, Summary: action.Summary, Target: action.Target,
		AppID: action.AppID, Status: action.Status, ExpiresAt: action.ExpiresAt,
		RequiresTypedConfirmation: action.RequiresTypedConfirmation, ConfirmationWord: action.ConfirmationWord,
	}
}

func clipText(value string, max int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return value
}

// proposeWrite handles a model-requested write tool: it validates/summarises the proposal,
// stores a pending action bound to the admin/session/org/conversation and returns the tool
// result that tells the model the action awaits a human. It never calls the mutation.
func (s *Service) proposeWrite(ctx context.Context, call ai.ToolCall, adminID, organizationID, conversationID uuid.UUID) (string, *ActionCard, error) {
	if s.Actions == nil {
		return "", nil, actionError(ErrActionConfirm)
	}
	proposer, ok := s.Tools.(WriteToolRegistry)
	if !ok {
		return "", nil, actionError(ErrActionConfirm)
	}
	proposal, err := proposer.ProposeWrite(ctx, call, adminID, organizationID, conversationID, sessionFromContext(ctx))
	if err != nil {
		return "", nil, err
	}
	args := proposal.Args
	if len(args) == 0 || !json.Valid(args) {
		args = json.RawMessage("{}")
	}
	if proposal.Summary == "" || proposal.Target == "" {
		return "", nil, errors.New("write tool returned an incomplete proposal")
	}
	now := s.now()
	action := &models.AssistantAction{
		ID: newActionID(), ConversationID: conversationID, AdminID: adminID, OrganizationID: organizationID,
		SessionID: sessionFromContext(ctx), ToolName: call.Name, Args: append(json.RawMessage(nil), args...),
		ArgsHash: actionArgsHash(args), Summary: clipText(proposal.Summary, 500), Target: clipText(proposal.Target, 500),
		AppID: proposal.AppID, RequiresTypedConfirmation: proposal.RequiresTypedConfirmation,
		ConfirmationWord: proposal.ConfirmationWord, Status: ActionPending,
		ExpiresAt: now.Add(ActionTTL), CreatedAt: now, UpdatedAt: now,
	}
	if action.RequiresTypedConfirmation && action.ConfirmationWord == "" {
		action.ConfirmationWord = ActionDeleteWord
	}
	if err := s.Actions.Create(ctx, action); err != nil {
		return "", nil, errors.New("could not store the pending action")
	}
	card := s.actionCard(action)
	payload, _ := json.Marshal(map[string]any{
		"status": ActionPending, "action_id": action.ID.String(), "summary": action.Summary,
		"target": action.Target, "message": "No change has been made. The administrator must confirm this action in the UI.",
	})
	return "<tool_data>\n" + string(payload) + "\n</tool_data>", card, nil
}

// ConfirmAction atomically claims a pending action and executes it exactly once. A second
// confirmation of an already completed action returns the stored result without re-running
// or writing another audit entry.
func (s *Service) ConfirmAction(ctx context.Context, actionID, adminID, organizationID uuid.UUID, sessionID, confirmation string) (*ActionResult, error) {
	if s.Actions == nil {
		return nil, actionError("assistant actions are not available")
	}
	action, err := s.Actions.Get(ctx, actionID, adminID, organizationID)
	if err != nil {
		return nil, err
	}
	if action.SessionID != "" && action.SessionID != sessionID {
		return nil, actionError(ErrActionSession)
	}
	switch action.Status {
	case ActionCompleted:
		return &ActionResult{Status: ActionCompleted, Result: action.Result}, nil
	case ActionCancelled:
		return nil, actionError(ErrActionCancelled)
	case ActionExpired:
		return nil, actionError(ErrActionExpired)
	case ActionFailed:
		return nil, actionError(ErrActionFailed)
	case ActionExecuting:
		return nil, actionError(ErrActionAlreadyDone)
	case ActionPending:
	default:
		return nil, actionError(ErrActionAlreadyDone)
	}
	if action.RequiresTypedConfirmation && strings.TrimSpace(confirmation) != action.ConfirmationWord {
		return nil, actionError(ErrActionTypedConfirm)
	}
	now := s.now()
	claimed, didClaim, err := s.Actions.Claim(ctx, actionID, adminID, organizationID, sessionID, now)
	if err != nil {
		return nil, err
	}
	if !didClaim {
		if claimed != nil && claimed.Status == ActionCompleted {
			return &ActionResult{Status: ActionCompleted, Result: claimed.Result}, nil
		}
		return nil, actionError(ErrActionAlreadyDone)
	}
	executor, ok := s.Tools.(WriteToolExecutor)
	if !ok {
		_ = s.Actions.Fail(ctx, actionID, "write tool execution is not available", now)
		return nil, actionError(ErrActionFailed)
	}
	call := ai.ToolCall{ID: actionID.String(), Name: action.ToolName, Arguments: action.Args}
	result, execErr := executor.ExecuteWrite(ctx, call, organizationID, adminID)
	if execErr != nil {
		_ = s.Actions.Fail(ctx, actionID, "action execution failed", s.now())
		return nil, actionError(execErr.Error())
	}
	now = s.now()
	if err := s.Actions.Complete(ctx, actionID, result, now); err != nil {
		return nil, actionError("action completed but its result could not be stored")
	}
	auditAppID := uuid.Nil
	if action.AppID != nil {
		auditAppID = *action.AppID
	}
	recordAIAction(actorFromContext(ctx, adminID.String()), organizationID, auditAppID, action.ToolName, action.Target, action.ArgsHash, action.Summary)
	return &ActionResult{Status: ActionCompleted, Result: result}, nil
}

// CancelAction cancels a still-pending action. Completed or already-cancelled actions
// cannot be cancelled; no audit entry is written for a cancellation.
func (s *Service) CancelAction(ctx context.Context, actionID, adminID, organizationID uuid.UUID, sessionID string) (*ActionResult, error) {
	if s.Actions == nil {
		return nil, actionError("assistant actions are not available")
	}
	cancelled, err := s.Actions.Cancel(ctx, actionID, adminID, organizationID, sessionID, s.now())
	if err != nil {
		return nil, err
	}
	if !cancelled {
		return nil, actionError("assistant action can no longer be cancelled")
	}
	return &ActionResult{Status: ActionCancelled}, nil
}
