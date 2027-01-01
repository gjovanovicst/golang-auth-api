package samlidp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/attrname"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

var orderedAttributeKeys = []string{"email", "givenName", "familyName", "name"}

func nameIDFormatURN(configured string) (string, string) {
	friendly, err := normalizeNameIDFormat(configured)
	if err != nil {
		friendly = NameIDPersistent
	}
	switch friendly {
	case NameIDEmail:
		return string(saml.EmailAddressNameIDFormat), friendly
	case NameIDTransient:
		return string(saml.TransientNameIDFormat), friendly
	default:
		return string(saml.PersistentNameIDFormat), NameIDPersistent
	}
}

func resolveNameIDFormat(policy *saml.NameIDPolicy, configured string) (string, string) {
	if policy != nil && policy.Format != nil {
		switch requested := string(*policy.Format); requested {
		case string(saml.PersistentNameIDFormat):
			return requested, NameIDPersistent
		case string(saml.EmailAddressNameIDFormat):
			return requested, NameIDEmail
		case string(saml.TransientNameIDFormat):
			return requested, NameIDTransient
		}
	}
	return nameIDFormatURN(configured)
}

func buildSAMLSession(
	req *saml.IdpAuthnRequest,
	user *models.User,
	provider *models.SAMLServiceProvider,
	sessionID string,
	now time.Time,
) (*saml.Session, error) {
	if req == nil || user == nil || provider == nil {
		return nil, errors.New("saml session inputs are incomplete")
	}
	format, friendlyFormat := resolveNameIDFormat(req.Request.NameIDPolicy, provider.NameIDFormat)
	var nameID string
	switch friendlyFormat {
	case NameIDEmail:
		nameID = user.Email
	case NameIDTransient:
		nameID = uuid.NewString()
	default:
		nameID = user.ID.String()
	}
	attributes, err := buildSAMLAttributes(provider, user)
	if err != nil {
		return nil, err
	}
	index := strings.TrimSpace(sessionID)
	if index == "" {
		index = uuid.NewString()
	}
	return &saml.Session{
		ID:               user.ID.String(),
		CreateTime:       now,
		ExpireTime:       now.Add(5 * time.Minute),
		Index:            index,
		NameID:           nameID,
		NameIDFormat:     format,
		CustomAttributes: attributes,
	}, nil
}

func buildSAMLAttributes(provider *models.SAMLServiceProvider, user *models.User) ([]saml.Attribute, error) {
	mapping := map[string]string{}
	if len(provider.AttributeMapping) > 0 {
		if err := json.Unmarshal(provider.AttributeMapping, &mapping); err != nil {
			return nil, fmt.Errorf("saml idp: attribute mapping is invalid: %w", err)
		}
	}
	if len(mapping) == 0 {
		mapping = defaultAttributeMapping()
	}
	values := map[string]string{
		"email":      user.Email,
		"givenName":  user.FirstName,
		"familyName": user.LastName,
		"name":       strings.TrimSpace(user.Name),
	}
	if values["name"] == "" {
		values["name"] = strings.TrimSpace(strings.TrimSpace(user.FirstName) + " " + strings.TrimSpace(user.LastName))
	}
	attributes := make([]saml.Attribute, 0, len(orderedAttributeKeys))
	for _, key := range orderedAttributeKeys {
		samlName := strings.TrimSpace(mapping[key])
		value := strings.TrimSpace(values[key])
		if samlName == "" || value == "" {
			continue
		}
		attributes = append(attributes, saml.Attribute{
			Name:       samlName,
			NameFormat: attrname.FormatBasic,
			Values: []saml.AttributeValue{{
				Type:  "xs:string",
				Value: value,
			}},
		})
	}
	return attributes, nil
}

// assertionReplayMaker wraps the library's default assertion maker and consumes the
// generated assertion ID in the shared replay store before the response is released.
type assertionReplayMaker struct {
	cache saml.AssertionReplayCache
}

func (m assertionReplayMaker) MakeAssertion(req *saml.IdpAuthnRequest, session *saml.Session) error {
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(req, session); err != nil {
		return err
	}
	if req.Assertion == nil || req.Assertion.Conditions == nil {
		return errors.New("saml assertion conditions are missing")
	}
	if m.cache == nil {
		return errors.New("saml replay cache is not configured")
	}
	if err := m.cache.Consume(req.Assertion.ID, req.Assertion.Conditions.NotOnOrAfter); err != nil {
		return err
	}
	return nil
}
