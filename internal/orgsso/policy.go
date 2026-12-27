package orgsso

import (
	"context"
	"errors"
	"strings"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	PolicyOptional = "optional"
	PolicyRequired = "required"
)

func validPolicyMode(mode string) bool {
	return mode == PolicyOptional || mode == PolicyRequired
}

// ListPolicies returns the organisation default and application-specific SSO policies.
func (s *Service) ListPolicies(organizationID uuid.UUID) ([]models.OrganizationSSOPolicy, error) {
	return s.Store.ListPolicies(organizationID)
}

// SetPolicy upserts the org default (appID nil) or an application-specific override.
func (s *Service) SetPolicy(organizationID uuid.UUID, appID *uuid.UUID, mode string) (*models.OrganizationSSOPolicy, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if !validPolicyMode(mode) {
		return nil, invalidf("mode must be optional or required")
	}
	if appID != nil {
		belongs, err := s.Store.AppBelongsToOrganization(organizationID, *appID)
		if err != nil {
			return nil, err
		}
		if !belongs {
			return nil, invalidf("application does not belong to this organization")
		}
	}
	if mode == PolicyRequired {
		domains, err := s.Store.VerifiedDomains(organizationID)
		if err != nil {
			return nil, err
		}
		if len(domains) == 0 {
			return nil, invalidf("SSO cannot be required until an email domain is verified")
		}
		providers, err := s.Store.ListProviders(organizationID)
		if err != nil {
			return nil, err
		}
		enabled := false
		for _, provider := range providers {
			if provider.Enabled {
				enabled = true
				break
			}
		}
		if !enabled {
			return nil, invalidf("SSO cannot be required until an enabled provider exists")
		}
	}
	policy := &models.OrganizationSSOPolicy{OrganizationID: organizationID, AppID: appID, Mode: mode}
	if err := s.Store.UpsertPolicy(policy); err != nil {
		return nil, err
	}
	return policy, nil
}

// DeletePolicy removes an organisation or application policy override.
func (s *Service) DeletePolicy(organizationID, policyID uuid.UUID) error {
	return s.Store.DeletePolicy(organizationID, policyID)
}

func (s *Service) effectivePolicy(organizationID uuid.UUID, appID uuid.UUID) (*models.OrganizationSSOPolicy, error) {
	policies, err := s.Store.ListPolicies(organizationID)
	if err != nil {
		return nil, err
	}
	var fallback *models.OrganizationSSOPolicy
	for index := range policies {
		policy := &policies[index]
		if policy.AppID != nil && *policy.AppID == appID {
			return policy, nil
		}
		if policy.AppID == nil {
			fallback = policy
		}
	}
	return fallback, nil
}

// SSORequiredForEmail reports whether policy requires SSO for this app/email. It only
// enforces where local password login would otherwise be safe to block: the email domain is
// DNS-verified for the organisation and an enabled provider actually accepts that domain.
func (s *Service) SSORequiredForEmail(_ context.Context, appID uuid.UUID, email string) (bool, error) {
	organizationID, err := s.Store.OrganizationIDForApp(appID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	_, domain, err := normalizeEmail(email)
	if err != nil {
		return false, nil
	}
	policy, err := s.effectivePolicy(organizationID, appID)
	if err != nil {
		return false, err
	}
	if policy == nil || policy.Mode != PolicyRequired {
		return false, nil
	}
	verified, err := s.Store.IsVerifiedDomain(organizationID, domain)
	if err != nil || !verified {
		return false, err
	}
	providers, err := s.Store.ListProviders(organizationID)
	if err != nil {
		return false, err
	}
	for _, provider := range providers {
		if !provider.Enabled {
			continue
		}
		allowed := ProviderAllowedDomains(&provider)
		if len(allowed) == 0 {
			return true, nil
		}
		for _, value := range allowed {
			if value == domain {
				return true, nil
			}
		}
	}
	// No enabled provider accepts this domain. Treat the policy as inactive here so a
	// misconfigured provider cannot strand a user on a domain it cannot authenticate.
	return false, nil
}

// SSORequiredForApp reports whether the app's effective policy requires SSO and whether
// that policy is active (verified domain + enabled provider). It is safe for the public
// login page to use for choosing whether to show the password form.
func (s *Service) SSORequiredForApp(appID uuid.UUID) (bool, error) {
	organizationID, err := s.Store.OrganizationIDForApp(appID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	policy, err := s.effectivePolicy(organizationID, appID)
	if err != nil || policy == nil || policy.Mode != PolicyRequired {
		return false, err
	}
	domains, err := s.Store.VerifiedDomains(organizationID)
	if err != nil || len(domains) == 0 {
		return false, err
	}
	providers, err := s.Store.ListProviders(organizationID)
	if err != nil {
		return false, err
	}
	for _, provider := range providers {
		if provider.Enabled {
			return true, nil
		}
	}
	return false, nil
}
