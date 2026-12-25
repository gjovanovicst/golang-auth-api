package webhook

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// activeOrganizationID returns the organization set by the admin API organization
// middleware, or "" for the global super-admin scope.
func activeOrganizationID(c *gin.Context) string {
	if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
		if id, ok := raw.(uuid.UUID); ok && id != uuid.Nil {
			return id.String()
		}
	}
	return ""
}

// appInActiveOrganization reports whether an application belongs to the active
// organization; without X-Organization-ID (global scope) it is always true.
func (h *Handler) appInActiveOrganization(c *gin.Context, appID string) bool {
	organizationID := activeOrganizationID(c)
	if organizationID == "" {
		return true
	}
	belongs, err := h.Service.AppBelongsToOrganization(appID, organizationID)
	return err == nil && belongs
}

func (h *Handler) endpointInActiveOrganization(c *gin.Context, endpointID string) bool {
	organizationID := activeOrganizationID(c)
	if organizationID == "" {
		return true
	}
	belongs, err := h.Service.EndpointBelongsToOrganization(endpointID, organizationID)
	return err == nil && belongs
}

func (h *Handler) deliveryInActiveOrganization(c *gin.Context, deliveryID string) bool {
	organizationID := activeOrganizationID(c)
	if organizationID == "" {
		return true
	}
	belongs, err := h.Service.DeliveryBelongsToOrganization(deliveryID, organizationID)
	return err == nil && belongs
}

// Handler exposes webhook management endpoints.
// It serves both the Admin API (X-Admin-API-Key) and the App API (X-App-API-Key).
type Handler struct {
	Service *Service
}

// NewHandler creates a new webhook handler.
func NewHandler(service *Service) *Handler {
	return &Handler{Service: service}
}

// toEndpointResponse converts a model to its DTO representation.
func toEndpointResponse(ep models.WebhookEndpoint) dto.WebhookEndpointResponse {
	return dto.WebhookEndpointResponse{
		ID:                    ep.ID.String(),
		AppID:                 ep.AppID.String(),
		EventType:             ep.EventType,
		URL:                   ep.URL,
		IsActive:              ep.IsActive,
		MaxAttempts:           ep.MaxAttempts,
		RequestTimeoutSeconds: ep.RequestTimeoutSeconds,
		Backoff:               ep.Backoff,
		RetryDisabled:         ep.RetryDisabled,
		CreatedAt:             ep.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		UpdatedAt:             ep.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
}

// policyFromRequest overlays the optional request fields onto the defaults.
func policyFromRequest(req dto.CreateWebhookRequest) RetryPolicy {
	policy := DefaultRetryPolicy()
	if req.MaxAttempts != nil {
		policy.MaxAttempts = *req.MaxAttempts
	}
	if req.RequestTimeoutSeconds != nil {
		policy.RequestTimeoutSeconds = *req.RequestTimeoutSeconds
	}
	if req.Backoff != "" {
		policy.Backoff = req.Backoff
	}
	policy.Disabled = req.RetryDisabled
	return policy
}

func toDeliveryResponse(d models.WebhookDelivery) dto.WebhookDeliveryResponse {
	r := dto.WebhookDeliveryResponse{
		ID:           d.ID.String(),
		EndpointID:   d.EndpointID.String(),
		AppID:        d.AppID.String(),
		EventType:    d.EventType,
		Attempt:      d.Attempt,
		StatusCode:   d.StatusCode,
		ResponseBody: d.ResponseBody,
		LatencyMs:    d.LatencyMs,
		Success:      d.Success,
		ErrorMessage: d.ErrorMessage,
		DeadLetter:   d.DeadLetter,
		CreatedAt:    d.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
	if d.NextRetryAt != nil {
		s := d.NextRetryAt.UTC().Format("2006-01-02T15:04:05Z")
		r.NextRetryAt = &s
	}
	return r
}

func parsePage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return page, pageSize
}

// deliveryFilterFromQuery builds the delivery list filter. The endpoint/app scope
// always comes from the URL path; the rest comes from the query string. When the
// query is invalid it writes a 400 and returns ok=false.
func deliveryFilterFromQuery(c *gin.Context, endpointID, appID *uuid.UUID) (DeliveryFilter, bool) {
	filter, err := ParseDeliveryFilter(c.Request.URL.Query(), endpointID, appID)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return DeliveryFilter{}, false
	}
	return filter, true
}

// adminAPIActor is the audit actor recorded for redeliveries triggered through
// the Admin API, where the caller is identified by an API key rather than a user.
const adminAPIActor = "admin-api-key"

// writeRedeliverError maps redelivery errors onto HTTP responses.
func writeRedeliverError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrDeliveryNotFound), errors.Is(err, ErrEndpointNotFound):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: err.Error()})
	case errors.Is(err, ErrEndpointInactive):
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to queue redelivery"})
	}
}

// ============================================================================
// Admin API endpoints (X-Admin-API-Key)
// ============================================================================

// AdminListEndpoints lists all webhook endpoints across all apps.
// @Summary List all webhook endpoints (admin)
// @Description Returns all registered webhook endpoints across all applications
// @Tags Webhooks
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.WebhookEndpointListResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks [get]
func (h *Handler) AdminListEndpoints(c *gin.Context) {
	page, pageSize := parsePage(c)
	endpoints, total, err := h.Service.ListAllEndpointsInOrganization(page, pageSize, activeOrganizationID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list webhook endpoints"})
		return
	}

	resp := make([]dto.WebhookEndpointResponse, len(endpoints))
	for i, ep := range endpoints {
		resp[i] = toEndpointResponse(ep)
	}
	c.JSON(http.StatusOK, dto.WebhookEndpointListResponse{
		Endpoints: resp,
		Total:     total,
		Page:      page,
		PageSize:  pageSize,
	})
}

// AdminCreateEndpoint registers a new webhook endpoint for an application.
// @Summary Create webhook endpoint (admin)
// @Description Register a new webhook endpoint for an application. Returns the secret only once.
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param app_id path string true "Application ID"
// @Param request body dto.CreateWebhookRequest true "Webhook endpoint details"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 201 {object} dto.CreateWebhookResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/apps/{app_id} [post]
func (h *Handler) AdminCreateEndpoint(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
		return
	}

	var req dto.CreateWebhookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}

	ep, secret, svcErr := h.Service.RegisterEndpoint(appID, req.EventType, req.URL, policyFromRequest(req))
	if svcErr != nil {
		if isConflict(svcErr) {
			c.JSON(http.StatusConflict, dto.ErrorResponse{Error: svcErr.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: svcErr.Error()})
		return
	}

	c.JSON(http.StatusCreated, dto.CreateWebhookResponse{
		Endpoint: toEndpointResponse(*ep),
		Secret:   secret,
	})
}

// AdminListEndpointsByApp lists webhook endpoints for a specific app.
// @Summary List webhook endpoints for an app (admin)
// @Description Returns all webhook endpoints registered for the given application
// @Tags Webhooks
// @Produce json
// @Param app_id path string true "Application ID"
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.WebhookEndpointListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/apps/{app_id} [get]
func (h *Handler) AdminListEndpointsByApp(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
		return
	}
	page, pageSize := parsePage(c)
	endpoints, total, svcErr := h.Service.ListEndpointsByApp(appID, page, pageSize)
	if svcErr != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list webhook endpoints"})
		return
	}

	resp := make([]dto.WebhookEndpointResponse, len(endpoints))
	for i, ep := range endpoints {
		resp[i] = toEndpointResponse(ep)
	}
	c.JSON(http.StatusOK, dto.WebhookEndpointListResponse{
		Endpoints: resp,
		Total:     total,
		Page:      page,
		PageSize:  pageSize,
	})
}

// AdminToggleEndpoint enables or disables a webhook endpoint.
// @Summary Toggle webhook endpoint active state (admin)
// @Description Enable or disable a webhook endpoint
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param id path string true "Webhook Endpoint ID"
// @Param request body dto.ToggleWebhookRequest true "Active state"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.MessageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/{id}/toggle [put]
func (h *Handler) AdminToggleEndpoint(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}
	if !h.endpointInActiveOrganization(c, id.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook endpoint not found"})
		return
	}

	var req dto.ToggleWebhookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}

	if err := h.Service.SetEndpointActive(id, req.IsActive); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update endpoint"})
		return
	}
	c.JSON(http.StatusOK, dto.MessageResponse{Message: "Webhook endpoint updated"})
}

// AdminDeleteEndpoint soft-deletes a webhook endpoint.
// @Summary Delete webhook endpoint (admin)
// @Description Soft-delete a webhook endpoint
// @Tags Webhooks
// @Produce json
// @Param id path string true "Webhook Endpoint ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.MessageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/{id} [delete]
func (h *Handler) AdminDeleteEndpoint(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}
	if !h.endpointInActiveOrganization(c, id.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook endpoint not found"})
		return
	}
	if err := h.Service.DeleteEndpoint(id); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete endpoint"})
		return
	}
	c.JSON(http.StatusOK, dto.MessageResponse{Message: "Webhook endpoint deleted"})
}

// AdminRotateEndpointSecret generates a new signing secret for a webhook endpoint.
// @Summary Rotate webhook signing secret (admin)
// @Description Generates a new signing secret, stores it encrypted and returns the plaintext once. The receiver must be updated before the next delivery.
// @Tags Webhooks
// @Produce json
// @Param id path string true "Webhook endpoint ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.CreateWebhookResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/{id}/rotate [post]
func (h *Handler) AdminRotateEndpointSecret(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid webhook id"})
		return
	}
	if !h.endpointInActiveOrganization(c, id.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook endpoint not found"})
		return
	}

	ep, secret, svcErr := h.Service.RotateEndpointSecret(id)
	if svcErr != nil {
		if errors.Is(svcErr, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook endpoint not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to rotate the webhook secret"})
		return
	}

	c.JSON(http.StatusOK, dto.CreateWebhookResponse{
		Endpoint: toEndpointResponse(*ep),
		Secret:   secret,
	})
}

// AdminListDeliveriesByEndpoint returns delivery logs for a specific endpoint.
// @Summary List delivery logs for endpoint (admin)
// @Description Get paginated delivery history for a specific webhook endpoint
// @Tags Webhooks
// @Produce json
// @Param id path string true "Webhook Endpoint ID"
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param status query string false "Filter by status" Enums(success, failed, pending, dead_letter)
// @Param event_type query string false "Filter by event type"
// @Param q query string false "Free-text search in the response body"
// @Param from query string false "Lower bound, YYYY-MM-DD or RFC 3339"
// @Param to query string false "Upper bound, YYYY-MM-DD (whole day) or RFC 3339"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.WebhookDeliveryListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/{id}/deliveries [get]
func (h *Handler) AdminListDeliveriesByEndpoint(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}
	if !h.endpointInActiveOrganization(c, id.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook endpoint not found"})
		return
	}
	page, pageSize := parsePage(c)
	filter, ok := deliveryFilterFromQuery(c, &id, nil)
	if !ok {
		return
	}
	deliveries, total, svcErr := h.Service.ListDeliveriesByEndpoint(id, filter, page, pageSize)
	if svcErr != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to fetch delivery logs"})
		return
	}

	resp := make([]dto.WebhookDeliveryResponse, len(deliveries))
	for i, d := range deliveries {
		resp[i] = toDeliveryResponse(d)
	}
	c.JSON(http.StatusOK, dto.WebhookDeliveryListResponse{
		Deliveries: resp,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
	})
}

// AdminListDeliveriesByApp returns all delivery logs for an app.
// @Summary List all delivery logs for an app (admin)
// @Description Get paginated delivery history for all webhook endpoints of an application
// @Tags Webhooks
// @Produce json
// @Param app_id path string true "Application ID"
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param status query string false "Filter by status" Enums(success, failed, pending, dead_letter)
// @Param event_type query string false "Filter by event type"
// @Param q query string false "Free-text search in the response body"
// @Param from query string false "Lower bound, YYYY-MM-DD or RFC 3339"
// @Param to query string false "Upper bound, YYYY-MM-DD (whole day) or RFC 3339"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.WebhookDeliveryListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/apps/{app_id}/deliveries [get]
func (h *Handler) AdminListDeliveriesByApp(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
		return
	}
	page, pageSize := parsePage(c)
	filter, ok := deliveryFilterFromQuery(c, nil, &appID)
	if !ok {
		return
	}
	deliveries, total, svcErr := h.Service.ListDeliveriesByApp(appID, filter, page, pageSize)
	if svcErr != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to fetch delivery logs"})
		return
	}

	resp := make([]dto.WebhookDeliveryResponse, len(deliveries))
	for i, d := range deliveries {
		resp[i] = toDeliveryResponse(d)
	}
	c.JSON(http.StatusOK, dto.WebhookDeliveryListResponse{
		Deliveries: resp,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
	})
}

// AdminRedeliverDelivery queues a stored delivery payload as a new attempt.
// @Summary Redeliver a webhook delivery (admin)
// @Description Re-sends the stored payload of a delivery as a new attempt with a fresh retry budget
// @Tags Webhooks
// @Produce json
// @Param id path string true "Delivery ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 202 {object} dto.WebhookRedeliverResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/deliveries/{id}/redeliver [post]
func (h *Handler) AdminRedeliverDelivery(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid delivery ID"})
		return
	}
	if !h.deliveryInActiveOrganization(c, id.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook delivery not found"})
		return
	}

	queued, svcErr := h.Service.Redeliver(id, adminAPIActor)
	if svcErr != nil {
		writeRedeliverError(c, svcErr)
		return
	}

	c.JSON(http.StatusAccepted, dto.WebhookRedeliverResponse{
		Queued:          true,
		DeliveryID:      queued.Attempt.ID.String(),
		RedeliveredFrom: queued.Source.ID.String(),
		EndpointID:      queued.Attempt.EndpointID.String(),
		EventType:       queued.Attempt.EventType,
		Attempt:         queued.Attempt.Attempt,
	})
}

// AdminRedeliverFailedDeliveries queues one new attempt per permanently failed event.
// @Summary Retry all failed deliveries of an endpoint (admin)
// @Description Queues a new attempt for every event of the endpoint whose last attempt failed permanently
// @Tags Webhooks
// @Produce json
// @Param id path string true "Webhook Endpoint ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 202 {object} dto.WebhookBulkRedeliverResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/webhooks/{id}/redeliver-failed [post]
func (h *Handler) AdminRedeliverFailedDeliveries(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}
	if !h.endpointInActiveOrganization(c, id.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Webhook endpoint not found"})
		return
	}

	queued, svcErr := h.Service.RedeliverAllFailed(id, adminAPIActor)
	if svcErr != nil {
		writeRedeliverError(c, svcErr)
		return
	}

	c.JSON(http.StatusAccepted, dto.WebhookBulkRedeliverResponse{
		EndpointID: id.String(),
		Queued:     queued,
	})
}

// ============================================================================
// App API endpoints (X-App-API-Key)  — scoped to /app/:id/
// ============================================================================

// AppCreateEndpoint registers a new webhook endpoint via the App API.
// @Summary Create webhook endpoint (app API)
// @Description Register a new webhook endpoint for this application. Returns the secret only once.
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param id path string true "Application ID"
// @Param request body dto.CreateWebhookRequest true "Webhook endpoint details"
// @Success 201 {object} dto.CreateWebhookResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AppApiKey
// @Router /app/{id}/webhooks [post]
func (h *Handler) AppCreateEndpoint(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app ID"})
		return
	}

	var req dto.CreateWebhookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}

	ep, secret, svcErr := h.Service.RegisterEndpoint(appID, req.EventType, req.URL, policyFromRequest(req))
	if svcErr != nil {
		if isConflict(svcErr) {
			c.JSON(http.StatusConflict, dto.ErrorResponse{Error: svcErr.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: svcErr.Error()})
		return
	}

	c.JSON(http.StatusCreated, dto.CreateWebhookResponse{
		Endpoint: toEndpointResponse(*ep),
		Secret:   secret,
	})
}

// AppListEndpoints lists webhook endpoints for this application via the App API.
// @Summary List webhook endpoints (app API)
// @Description Returns all webhook endpoints for this application
// @Tags Webhooks
// @Produce json
// @Param id path string true "Application ID"
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Success 200 {object} dto.WebhookEndpointListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Security AppApiKey
// @Router /app/{id}/webhooks [get]
func (h *Handler) AppListEndpoints(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app ID"})
		return
	}
	page, pageSize := parsePage(c)
	endpoints, total, svcErr := h.Service.ListEndpointsByApp(appID, page, pageSize)
	if svcErr != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list webhook endpoints"})
		return
	}

	resp := make([]dto.WebhookEndpointResponse, len(endpoints))
	for i, ep := range endpoints {
		resp[i] = toEndpointResponse(ep)
	}
	c.JSON(http.StatusOK, dto.WebhookEndpointListResponse{
		Endpoints: resp,
		Total:     total,
		Page:      page,
		PageSize:  pageSize,
	})
}

// AppToggleEndpoint enables or disables a webhook endpoint via the App API.
// @Summary Toggle webhook endpoint (app API)
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param id path string true "Application ID"
// @Param endpoint_id path string true "Webhook Endpoint ID"
// @Param request body dto.ToggleWebhookRequest true "Active state"
// @Success 200 {object} dto.MessageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Security AppApiKey
// @Router /app/{id}/webhooks/{endpoint_id}/toggle [put]
func (h *Handler) AppToggleEndpoint(c *gin.Context) {
	_, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app ID"})
		return
	}

	endpointID, err := uuid.Parse(c.Param("endpoint_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}

	var req dto.ToggleWebhookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}

	if err := h.Service.SetEndpointActive(endpointID, req.IsActive); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update endpoint"})
		return
	}
	c.JSON(http.StatusOK, dto.MessageResponse{Message: "Webhook endpoint updated"})
}

// AppDeleteEndpoint soft-deletes a webhook endpoint via the App API.
// @Summary Delete webhook endpoint (app API)
// @Tags Webhooks
// @Produce json
// @Param id path string true "Application ID"
// @Param endpoint_id path string true "Webhook Endpoint ID"
// @Success 200 {object} dto.MessageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Security AppApiKey
// @Router /app/{id}/webhooks/{endpoint_id} [delete]
func (h *Handler) AppDeleteEndpoint(c *gin.Context) {
	_, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app ID"})
		return
	}

	endpointID, err := uuid.Parse(c.Param("endpoint_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}

	if err := h.Service.DeleteEndpoint(endpointID); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete endpoint"})
		return
	}
	c.JSON(http.StatusOK, dto.MessageResponse{Message: "Webhook endpoint deleted"})
}

// AppListDeliveries returns delivery history for an endpoint via the App API.
// @Summary List webhook delivery logs (app API)
// @Tags Webhooks
// @Produce json
// @Param id path string true "Application ID"
// @Param endpoint_id path string true "Webhook Endpoint ID"
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param status query string false "Filter by status" Enums(success, failed, pending, dead_letter)
// @Param event_type query string false "Filter by event type"
// @Param q query string false "Free-text search in the response body"
// @Param from query string false "Lower bound, YYYY-MM-DD or RFC 3339"
// @Param to query string false "Upper bound, YYYY-MM-DD (whole day) or RFC 3339"
// @Success 200 {object} dto.WebhookDeliveryListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Security AppApiKey
// @Router /app/{id}/webhooks/{endpoint_id}/deliveries [get]
func (h *Handler) AppListDeliveries(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app ID"})
		return
	}

	endpointID, err := uuid.Parse(c.Param("endpoint_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid endpoint ID"})
		return
	}

	page, pageSize := parsePage(c)
	filter, ok := deliveryFilterFromQuery(c, &endpointID, &appID)
	if !ok {
		return
	}
	deliveries, total, svcErr := h.Service.ListDeliveriesByEndpoint(endpointID, filter, page, pageSize)
	if svcErr != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to fetch delivery logs"})
		return
	}

	resp := make([]dto.WebhookDeliveryResponse, len(deliveries))
	for i, d := range deliveries {
		resp[i] = toDeliveryResponse(d)
	}
	c.JSON(http.StatusOK, dto.WebhookDeliveryListResponse{
		Deliveries: resp,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
	})
}

// ============================================================================
// Helper
// ============================================================================

// isConflict checks if the error message indicates a unique-constraint conflict.
func isConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return contains(msg, "duplicate") || contains(msg, "unique") || contains(msg, "23505")
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && stringContains(s, sub))
}

func stringContains(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
