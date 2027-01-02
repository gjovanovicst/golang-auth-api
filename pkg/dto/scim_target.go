package dto

import "time"

// SCIMTargetResponse describes an outbound SCIM target. The credential is write-only.
type SCIMTargetResponse struct {
	ID              string    `json:"id"`
	OrganizationID  string    `json:"organization_id"`
	Name            string    `json:"name"`
	BaseURL         string    `json:"base_url"`
	Scope           string    `json:"scope" enums:"application,organization"`
	ApplicationID   string    `json:"application_id,omitempty"` // Set for the application scope
	TeamIDs         []string  `json:"team_ids"`                 // Teams sent as groups
	DeleteOnRemoval bool      `json:"delete_on_removal"`        // Delete the remote account when the user is deleted
	Enabled         bool      `json:"enabled"`
	CreatedBy       string    `json:"created_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// SCIMTargetListResponse lists the SCIM targets of an organisation.
type SCIMTargetListResponse struct {
	Targets []SCIMTargetResponse `json:"targets"`
}

// SCIMTargetRequest creates or updates a SCIM target. On create, name, base_url and credential
// are required. On update, fields that are left out keep their value, and a new base_url needs
// the credential again.
type SCIMTargetRequest struct {
	Name            *string   `json:"name,omitempty" example:"Helpdesk"`
	BaseURL         *string   `json:"base_url,omitempty" example:"https://helpdesk.example.com/scim/v2"`
	Credential      *string   `json:"credential,omitempty"` // Bearer token, stored encrypted and never returned
	Scope           *string   `json:"scope,omitempty" enums:"application,organization"`
	ApplicationID   *string   `json:"application_id,omitempty"`
	TeamIDs         *[]string `json:"team_ids,omitempty"`
	DeleteOnRemoval *bool     `json:"delete_on_removal,omitempty"`
	Enabled         *bool     `json:"enabled,omitempty"`
}

// SCIMTargetTestResponse is the result of a connection test.
type SCIMTargetTestResponse struct {
	OK      bool   `json:"ok"`
	Outcome string `json:"outcome" enums:"ok,address_not_allowed,connection_failed,timeout,credential_rejected,not_found,rate_limited,server_error,unexpected_response,credential_unreadable"`
	Message string `json:"message"`
}
