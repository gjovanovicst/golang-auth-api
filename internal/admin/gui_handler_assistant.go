package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func assistantAdminAndOrg(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
	adminID, err := uuid.Parse(getAdminID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Admin ID is missing from context"})
		return uuid.Nil, uuid.Nil, false
	}
	orgID, err := uuid.Parse(guiActiveOrganizationID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Active organization is missing from context"})
		return uuid.Nil, uuid.Nil, false
	}
	return adminID, orgID, true
}

// AssistantStatus reports whether the assistant is usable for the current admin.
// GET /gui/assistant/status
func (h *GUIHandler) AssistantStatus(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusOK, assistant.Status{Available: false, Reason: "AI assistant is not available"})
		return
	}
	c.JSON(http.StatusOK, h.Assistant.Status(c.Request.Context()))
}

// AssistantUsage returns the signed-in admin's safe token usage summary.
// GET /gui/assistant/usage
func (h *GUIHandler) AssistantUsage(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	usage, err := h.Assistant.Usage(c.Request.Context(), adminID, orgID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load assistant usage"})
		return
	}
	c.JSON(http.StatusOK, usage)
}

// AssistantCreateConversation creates a new admin-scoped conversation.
// POST /gui/assistant/conversations
func (h *GUIHandler) AssistantCreateConversation(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	conversation, err := h.Assistant.CreateConversation(c.Request.Context(), adminID, orgID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create conversation"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"id": conversation.ID.String(), "title": conversation.Title,
		"created_at": conversation.CreatedAt, "updated_at": conversation.UpdatedAt,
	})
}

// AssistantListConversations lists recent conversations for the signed-in admin.
// GET /gui/assistant/conversations
func (h *GUIHandler) AssistantListConversations(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusOK, gin.H{"conversations": []assistant.ConversationSummary{}})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	conversations, err := h.Assistant.ListConversations(c.Request.Context(), adminID, orgID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list conversations"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"conversations": conversations})
}

// AssistantGetConversation returns the persisted history with server-rendered Markdown.
// GET /gui/assistant/conversations/:id
func (h *GUIHandler) AssistantGetConversation(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	conversationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid conversation ID"})
		return
	}
	history, err := h.Assistant.History(c.Request.Context(), conversationID, adminID, orgID)
	if err != nil {
		if errors.Is(err, assistant.ErrConversationNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Conversation not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load conversation"})
		return
	}
	c.JSON(http.StatusOK, history)
}

// AssistantDeleteConversation deletes a conversation and its messages.
// DELETE /gui/assistant/conversations/:id
func (h *GUIHandler) AssistantDeleteConversation(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	conversationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid conversation ID"})
		return
	}
	if err := h.Assistant.DeleteConversation(c.Request.Context(), conversationID, adminID, orgID); err != nil {
		if errors.Is(err, assistant.ErrConversationNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Conversation not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete conversation"})
		return
	}
	c.Status(http.StatusNoContent)
}

// AssistantCancelTurn stops the active provider/tool turn for a conversation.
// POST /gui/assistant/conversations/:id/cancel
func (h *GUIHandler) AssistantCancelTurn(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	conversationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid conversation ID"})
		return
	}
	if _, err := h.Assistant.GetConversation(c.Request.Context(), conversationID, adminID, orgID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Conversation not found"})
		return
	}
	h.Assistant.Cancel(conversationID)
	c.JSON(http.StatusOK, gin.H{"cancelled": true})
}

type assistantMessageRequest struct {
	Message string `json:"message"`
	Page    struct {
		Path  string `json:"path"`
		Page  string `json:"page"`
		AppID string `json:"app_id"`
	} `json:"page"`
}

func sanitizeAssistantPage(c *gin.Context, h *GUIHandler, orgID uuid.UUID, page assistantMessageRequest) assistant.PageContext {
	result := assistant.PageContext{
		Path:             "/gui",
		OrganizationName: activeOrganizationName(c),
	}
	path := strings.TrimSpace(page.Page.Path)
	if strings.HasPrefix(path, "/gui") && !strings.ContainsAny(path, "?#\r\n") && len(path) <= 200 {
		result.Path = path
	}
	pageName := strings.TrimSpace(page.Page.Page)
	var pageBuilder strings.Builder
	for _, r := range pageName {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			pageBuilder.WriteRune(r)
		}
		if pageBuilder.Len() >= 60 {
			break
		}
	}
	result.Page = pageBuilder.String()
	if appID, err := uuid.Parse(strings.TrimSpace(page.Page.AppID)); err == nil {
		if belongs, err := h.Repo.AppBelongsToOrganization(appID.String(), orgID.String()); err == nil && belongs {
			result.AppID = appID.String()
		}
	}
	return result
}

// AssistantSendMessage runs one streamed assistant turn over SSE-style events.
// POST /gui/assistant/conversations/:id/messages
func (h *GUIHandler) AssistantSendMessage(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	conversationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid conversation ID"})
		return
	}
	if _, err := h.Assistant.GetConversation(c.Request.Context(), conversationID, adminID, orgID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Conversation not found"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Request body is too large"})
		return
	}
	var req assistantMessageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Message is required"})
		return
	}
	if len([]rune(message)) > h.Assistant.MaxMessageChars {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Message is too long"})
		return
	}
	pageContext := sanitizeAssistantPage(c, h, orgID, req)

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Streaming is not supported"})
		return
	}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	flusher.Flush()

	emit := func(event assistant.Event) error {
		payload, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if _, err := c.Writer.WriteString("data: " + string(payload) + "\n\n"); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	if err := h.Assistant.StreamMessage(
		assistant.WithAdminActor(assistant.WithGUISession(c.Request.Context(), c.GetString(web.GUISessionIDKey)), c.GetString(web.GUIAdminUsernameKey)),
		adminID, orgID, conversationID, message, pageContext, emit,
	); err != nil {
		_ = emit(assistant.Event{Type: "error", Error: "Assistant request failed"})
	}
}

type assistantActionRequest struct {
	Confirmation string `json:"confirmation"`
}

// AssistantConfirmAction confirms one pending assistant action for the signed-in admin.
// POST /gui/assistant/actions/:id/confirm
func (h *GUIHandler) AssistantConfirmAction(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	actionID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid action ID"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8*1024)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Request body is too large"})
		return
	}
	var req assistantActionRequest
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}
	}
	sessionID := c.GetString(web.GUISessionIDKey)
	ctx := assistant.WithAdminActor(assistant.WithGUISession(c.Request.Context(), sessionID), c.GetString(web.GUIAdminUsernameKey))
	result, err := h.Assistant.ConfirmAction(ctx, actionID, adminID, orgID, sessionID, req.Confirmation)
	if err != nil {
		status, message := assistantActionErrorResponse(err)
		c.JSON(status, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, result)
}

// AssistantCancelAction cancels one still-pending assistant action.
// POST /gui/assistant/actions/:id/cancel
func (h *GUIHandler) AssistantCancelAction(c *gin.Context) {
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI assistant is not available"})
		return
	}
	adminID, orgID, ok := assistantAdminAndOrg(c)
	if !ok {
		return
	}
	actionID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid action ID"})
		return
	}
	sessionID := c.GetString(web.GUISessionIDKey)
	ctx := assistant.WithAdminActor(assistant.WithGUISession(c.Request.Context(), sessionID), c.GetString(web.GUIAdminUsernameKey))
	result, err := h.Assistant.CancelAction(ctx, actionID, adminID, orgID, sessionID)
	if err != nil {
		status, message := assistantActionErrorResponse(err)
		c.JSON(status, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, result)
}

func assistantActionErrorResponse(err error) (int, string) {
	var actionErr *assistant.ErrAction
	if errors.As(err, &actionErr) {
		switch actionErr.Message {
		case assistant.ErrActionNotFound, assistant.ErrActionSession:
			return http.StatusNotFound, "Assistant action not found"
		case assistant.ErrActionTypedConfirm:
			return http.StatusBadRequest, actionErr.Message
		default:
			return http.StatusConflict, actionErr.Message
		}
	}
	return http.StatusInternalServerError, "Failed to process the assistant action"
}
