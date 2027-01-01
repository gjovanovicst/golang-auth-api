package admin

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/web"
)

func (h *GUIHandler) scimAllowed(c *gin.Context) bool {
	return h.guiCanManageAdmins(c) && h.SCIMService != nil
}

// SCIMPage renders the SCIM provisioning token page.
// GET /gui/scim
func (h *GUIHandler) SCIMPage(c *gin.Context) {
	if !h.guiCanManageAdmins(c) {
		web.PageError(c, http.StatusForbidden, "Only organisation owners and super-admins can manage SCIM tokens.")
		return
	}
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "scim",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data: gin.H{
			"ActiveOrgName": activeOrganizationName(c),
		},
	}
	c.HTML(http.StatusOK, "scim", data)
}

// SCIMTokenList renders the SCIM token table partial.
// GET /gui/scim/tokens/list
func (h *GUIHandler) SCIMTokenList(c *gin.Context) {
	if !h.guiCanManageAdmins(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only organisation owners and super-admins can manage SCIM tokens.</div>`)
		return
	}
	h.renderSCIMTokenList(c, "")
}

func (h *GUIHandler) renderSCIMTokenList(c *gin.Context, errMsg string) {
	if h.SCIMService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">SCIM service is not available.</div>`)
		return
	}
	tokens, err := h.SCIMService.ListTokens(guiActiveOrganizationID(c))
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load SCIM tokens.</div>`)
		return
	}
	c.HTML(http.StatusOK, "scim_token_list", gin.H{
		"Tokens":    tokens,
		"CSRFToken": getCSRFToken(c),
		"Error":     errMsg,
	})
}

// SCIMTokenCreate creates a new SCIM token and returns the one-time secret partial.
// POST /gui/scim/tokens
func (h *GUIHandler) SCIMTokenCreate(c *gin.Context) {
	if !h.scimAllowed(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only organisation owners and super-admins can manage SCIM tokens.</div>`)
		return
	}
	label := strings.TrimSpace(c.PostForm("label"))
	token, plaintext, err := h.SCIMService.CreateToken(guiActiveOrganizationID(c), label, "gui:"+getAdminUsername(c))
	if err != nil {
		c.HTML(http.StatusBadRequest, "scim_token_created", gin.H{"Error": err.Error()})
		return
	}
	c.Header("HX-Trigger", "scimTokensRefresh")
	c.HTML(http.StatusOK, "scim_token_created", gin.H{
		"Token": plaintext,
		"Label": token.Label,
	})
}

// SCIMTokenRotate rotates a SCIM token and returns the one-time secret partial.
// POST /gui/scim/tokens/:id/rotate
func (h *GUIHandler) SCIMTokenRotate(c *gin.Context) {
	if !h.scimAllowed(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only organisation owners and super-admins can manage SCIM tokens.</div>`)
		return
	}
	token, plaintext, err := h.SCIMService.RotateToken(guiActiveOrganizationID(c), c.Param("id"), "gui:"+getAdminUsername(c))
	if err != nil {
		c.HTML(http.StatusBadRequest, "scim_token_created", gin.H{"Error": err.Error()})
		return
	}
	c.Header("HX-Trigger", "scimTokensRefresh")
	c.HTML(http.StatusOK, "scim_token_created", gin.H{
		"Token": plaintext,
		"Label": token.Label,
	})
}

// SCIMTokenRevoke revokes a SCIM token and renders the refreshed list.
// DELETE /gui/scim/tokens/:id
func (h *GUIHandler) SCIMTokenRevoke(c *gin.Context) {
	if !h.scimAllowed(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only organisation owners and super-admins can manage SCIM tokens.</div>`)
		return
	}
	if err := h.SCIMService.RevokeToken(guiActiveOrganizationID(c), c.Param("id"), "gui:"+getAdminUsername(c)); err != nil {
		h.renderSCIMTokenList(c, err.Error())
		return
	}
	h.renderSCIMTokenList(c, "")
}
