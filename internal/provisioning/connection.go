package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gjovanovicst/auth_api/internal/outbound"
	"github.com/google/uuid"
)

const maxResponseBytes = 1 << 20

// Outcome is the fixed class of a request to a target. Response text from the server is never
// stored, logged or shown, because it can contain personal data or reflect the credential.
type Outcome string

// Outcomes of a request to a target.
const (
	OutcomeOK                 Outcome = "ok"
	OutcomeAddressNotAllowed  Outcome = "address_not_allowed"
	OutcomeConnectionFailed   Outcome = "connection_failed"
	OutcomeTimeout            Outcome = "timeout"
	OutcomeCredentialRejected Outcome = "credential_rejected" // #nosec G101 -- outcome name, not a credential
	OutcomeNotFound           Outcome = "not_found"
	OutcomeRateLimited        Outcome = "rate_limited"
	OutcomeServerError        Outcome = "server_error"
	OutcomeUnexpectedResponse Outcome = "unexpected_response"
	OutcomeCredentialMissing  Outcome = "credential_unreadable" // #nosec G101 -- outcome name, not a credential
)

// #nosec G101 -- messages for administrators, not credentials
var outcomeMessages = map[Outcome]string{
	OutcomeOK:                 "Connected. The server accepts the credential.",
	OutcomeAddressNotAllowed:  "The address of the server is not allowed.",
	OutcomeConnectionFailed:   "The server cannot be reached, or its TLS certificate is not valid.",
	OutcomeTimeout:            "The server did not answer in time.",
	OutcomeCredentialRejected: "The server rejected the credential.",
	OutcomeNotFound:           "No SCIM service was found at this base URL.",
	OutcomeRateLimited:        "The server is limiting requests. Try again later.",
	OutcomeServerError:        "The server reported an internal error.",
	OutcomeUnexpectedResponse: "The server did not answer like a SCIM 2.0 service.",
	OutcomeCredentialMissing:  "The stored credential cannot be decrypted. Enter it again.",
}

// Message describes the outcome to an administrator.
func (o Outcome) Message() string { return outcomeMessages[o] }

// TestTarget checks that the server answers as a SCIM 2.0 service and accepts the stored
// credential. Many servers return ServiceProviderConfig without authentication, so it also
// runs the user lookup that synchronisation needs, for a name that cannot exist. Nothing is
// changed at the server and no personal data is read.
func (s *Service) TestTarget(ctx context.Context, organizationID, targetID uuid.UUID) (Outcome, error) {
	target, err := s.GetTarget(organizationID, targetID)
	if err != nil {
		return "", err
	}
	if s.checkURL(target.BaseURL) != nil {
		return OutcomeAddressNotAllowed, nil
	}
	credential, err := s.Cipher.Decrypt(target.CredentialEnc, target.CredentialKeyVersion)
	if err != nil {
		return OutcomeCredentialMissing, nil
	}

	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	client := s.policy.Client(requestTimeout)
	defer client.CloseIdleConnections()

	lookup := url.Values{"filter": {`userName eq "connection-test-` + uuid.NewString() + `"`}, "count": {"1"}}
	for _, check := range []struct{ path, schema string }{
		{"/ServiceProviderConfig", "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
		{"/Users?" + lookup.Encode(), "urn:ietf:params:scim:api:messages:2.0:ListResponse"},
	} {
		if outcome := get(ctx, client, target.BaseURL+check.path, credential, check.schema); outcome != OutcomeOK {
			return outcome, nil
		}
	}
	return OutcomeOK, nil
}

func get(ctx context.Context, client *http.Client, address, credential, schema string) Outcome {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return OutcomeConnectionFailed
	}
	request.Header.Set("Authorization", "Bearer "+credential)
	request.Header.Set("Accept", "application/scim+json, application/json")
	response, err := client.Do(request)
	if err != nil {
		return requestOutcome(err)
	}
	defer func() { _ = response.Body.Close() }()
	if outcome := statusOutcome(response.StatusCode); outcome != OutcomeOK {
		return outcome
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return requestOutcome(err)
	}
	var message struct {
		Schemas []string `json:"schemas"`
	}
	if len(body) > maxResponseBytes || json.Unmarshal(body, &message) != nil {
		return OutcomeUnexpectedResponse
	}
	for _, value := range message.Schemas {
		if strings.EqualFold(value, schema) {
			return OutcomeOK
		}
	}
	return OutcomeUnexpectedResponse
}

func requestOutcome(err error) Outcome {
	var netErr net.Error
	switch {
	case errors.Is(err, outbound.ErrAddressNotAllowed):
		return OutcomeAddressNotAllowed
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return OutcomeTimeout
	default:
		return OutcomeConnectionFailed
	}
}

func statusOutcome(status int) Outcome {
	switch {
	case status == http.StatusOK:
		return OutcomeOK
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return OutcomeCredentialRejected
	case status == http.StatusNotFound:
		return OutcomeNotFound
	case status == http.StatusTooManyRequests:
		return OutcomeRateLimited
	case status >= http.StatusInternalServerError:
		return OutcomeServerError
	default:
		return OutcomeUnexpectedResponse
	}
}
