package admin

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/provisioning"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func (h *GUIHandler) scimTargetsAllowed(c *gin.Context) bool {
	if !h.guiCanManageAdmins(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only organisation owners and super-admins can manage SCIM targets.</div>`)
		return false
	}
	if h.ProvisioningService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">SCIM provisioning is not available.</div>`)
		return false
	}
	return true
}

func scimTargetOrganizationID(c *gin.Context) uuid.UUID {
	organizationID, _ := uuid.Parse(guiActiveOrganizationID(c))
	return organizationID
}

func scimTargetID(c *gin.Context) uuid.UUID {
	// An invalid ID becomes the nil UUID, which no target has.
	targetID, _ := uuid.Parse(c.Param("id"))
	return targetID
}

type scimTargetRow struct {
	models.SCIMTarget
	ApplicationName string
}

func (h *GUIHandler) renderSCIMTargets(c *gin.Context, success, errMsg string) {
	organizationID := scimTargetOrganizationID(c)
	rows := []scimTargetRow{}
	targets, err := h.ProvisioningService.ListTargets(organizationID)
	if err == nil {
		var applications []provisioning.Option
		applications, _, err = h.ProvisioningService.Options(organizationID)
		names := make(map[uuid.UUID]string, len(applications))
		for _, application := range applications {
			names[application.ID] = application.Name
		}
		for _, target := range targets {
			row := scimTargetRow{SCIMTarget: target}
			if target.ApplicationID != nil {
				row.ApplicationName = names[*target.ApplicationID]
			}
			rows = append(rows, row)
		}
	}
	if err != nil {
		errMsg = "Failed to load SCIM targets."
	}
	c.HTML(http.StatusOK, "scim_targets", gin.H{"Targets": rows, "Success": success, "Error": errMsg})
}

// SCIMTargetList renders the outbound target table.
// GET /gui/scim/targets
func (h *GUIHandler) SCIMTargetList(c *gin.Context) {
	if h.scimTargetsAllowed(c) {
		h.renderSCIMTargets(c, "", "")
	}
}

// scimTargetForm holds the form values. It has no credential, so a stored or a submitted
// credential can never be rendered.
type scimTargetForm struct {
	ID              string
	Name            string
	BaseURL         string
	Scope           string
	ApplicationID   string
	Teams           map[string]bool
	DeleteOnRemoval bool
	Enabled         bool
}

func (h *GUIHandler) renderSCIMTargetForm(c *gin.Context, form scimTargetForm, errMsg string) {
	applications, teams, err := h.ProvisioningService.Options(scimTargetOrganizationID(c))
	if err != nil {
		errMsg = "Failed to load applications and teams."
	}
	// The form is the htmx target of the list and of a failed save.
	c.Header("HX-Retarget", "#scim-target-form")
	c.HTML(http.StatusOK, "scim_target_form", gin.H{
		"Form": form, "Applications": applications, "Teams": teams,
		"Error": errMsg, "CSRFToken": getCSRFToken(c),
	})
}

// SCIMTargetNew renders an empty form.
// GET /gui/scim/targets/new
func (h *GUIHandler) SCIMTargetNew(c *gin.Context) {
	if h.scimTargetsAllowed(c) {
		h.renderSCIMTargetForm(c, scimTargetForm{Scope: models.SCIMTargetScopeApplication}, "")
	}
}

// SCIMTargetEdit renders the form of a stored target.
// GET /gui/scim/targets/:id/edit
func (h *GUIHandler) SCIMTargetEdit(c *gin.Context) {
	if !h.scimTargetsAllowed(c) {
		return
	}
	target, err := h.ProvisioningService.GetTarget(scimTargetOrganizationID(c), scimTargetID(c))
	if err != nil {
		_, message := scimTargetError(err)
		c.Header("HX-Retarget", "#scim-targets")
		h.renderSCIMTargets(c, "", message)
		return
	}
	form := scimTargetForm{
		ID: target.ID.String(), Name: target.Name, BaseURL: target.BaseURL, Scope: target.Scope,
		Teams: map[string]bool{}, DeleteOnRemoval: target.DeleteOnRemoval, Enabled: target.Enabled,
	}
	if target.ApplicationID != nil {
		form.ApplicationID = target.ApplicationID.String()
	}
	for _, team := range target.Teams {
		form.Teams[team.TeamID.String()] = true
	}
	h.renderSCIMTargetForm(c, form, "")
}

func readSCIMTargetForm(c *gin.Context) (scimTargetForm, provisioning.TargetInput) {
	teamIDs := c.PostFormArray("team_ids")
	form := scimTargetForm{
		ID: c.Param("id"), Name: c.PostForm("name"), BaseURL: c.PostForm("base_url"),
		Scope: c.PostForm("scope"), ApplicationID: c.PostForm("application_id"), Teams: map[string]bool{},
		DeleteOnRemoval: c.PostForm("delete_on_removal") == "on", Enabled: c.PostForm("enabled") == "on",
	}
	for _, id := range teamIDs {
		form.Teams[id] = true
	}
	credential := c.PostForm("credential")
	input := provisioning.TargetInput{
		Name: &form.Name, BaseURL: &form.BaseURL, Credential: &credential, Scope: &form.Scope,
		TeamIDs: &teamIDs, DeleteOnRemoval: &form.DeleteOnRemoval, Enabled: &form.Enabled,
	}
	// The application list stays in the form when the whole organisation is selected.
	if form.Scope != models.SCIMTargetScopeOrganization {
		input.ApplicationID = &form.ApplicationID
	}
	return form, input
}

func (h *GUIHandler) finishSCIMTargetSave(c *gin.Context, form scimTargetForm, err error, success string) {
	if err != nil {
		_, message := scimTargetError(err)
		h.renderSCIMTargetForm(c, form, message)
		return
	}
	c.Header("HX-Trigger", "scimTargetSaved")
	h.renderSCIMTargets(c, success, "")
}

// SCIMTargetCreate stores a new target.
// POST /gui/scim/targets
func (h *GUIHandler) SCIMTargetCreate(c *gin.Context) {
	if !h.scimTargetsAllowed(c) {
		return
	}
	form, input := readSCIMTargetForm(c)
	_, err := h.ProvisioningService.CreateTarget(scimTargetOrganizationID(c), input, "gui:"+getAdminUsername(c))
	h.finishSCIMTargetSave(c, form, err, "Target created. Test the connection before you enable it.")
}

// SCIMTargetUpdate saves a stored target.
// PUT /gui/scim/targets/:id
func (h *GUIHandler) SCIMTargetUpdate(c *gin.Context) {
	if !h.scimTargetsAllowed(c) {
		return
	}
	form, input := readSCIMTargetForm(c)
	_, err := h.ProvisioningService.UpdateTarget(scimTargetOrganizationID(c), scimTargetID(c), input)
	h.finishSCIMTargetSave(c, form, err, "Target saved.")
}

// SCIMTargetDelete removes a target and its credential.
// DELETE /gui/scim/targets/:id
func (h *GUIHandler) SCIMTargetDelete(c *gin.Context) {
	if !h.scimTargetsAllowed(c) {
		return
	}
	if err := h.ProvisioningService.DeleteTarget(scimTargetOrganizationID(c), scimTargetID(c)); err != nil {
		_, message := scimTargetError(err)
		h.renderSCIMTargets(c, "", message)
		return
	}
	c.Header("HX-Trigger", "scimTargetSaved")
	h.renderSCIMTargets(c, "Target deleted. Accounts at the server were not changed.", "")
}

// SCIMTargetTest checks the connection with the stored credential.
// POST /gui/scim/targets/:id/test
func (h *GUIHandler) SCIMTargetTest(c *gin.Context) {
	if !h.scimTargetsAllowed(c) {
		return
	}
	outcome, err := h.ProvisioningService.TestTarget(c.Request.Context(), scimTargetOrganizationID(c), scimTargetID(c))
	if err != nil {
		_, message := scimTargetError(err)
		h.renderSCIMTargets(c, "", message)
		return
	}
	if outcome != provisioning.OutcomeOK {
		h.renderSCIMTargets(c, "", outcome.Message())
		return
	}
	h.renderSCIMTargets(c, outcome.Message(), "")
}
