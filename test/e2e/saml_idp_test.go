//go:build e2e

package e2e

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var e2eSAMLResponsePattern = regexp.MustCompile(`name="SAMLResponse" value="([^"]+)"`)
var e2eRelayStatePattern = regexp.MustCompile(`name="RelayState" value="([^"]*)"`)

func TestSAMLIdPSPInitiatedSSOEndToEnd(t *testing.T) {
	if strings.TrimSpace(os.Getenv("ADMIN_API_KEY")) == "" {
		t.Skip("ADMIN_API_KEY is not set; skipping SAML IdP e2e test")
	}
	if strings.TrimSpace(os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY")) == "" {
		t.Skip("WEBHOOK_SECRET_ENCRYPTION_KEY is not set; skipping SAML IdP e2e test")
	}
	db := openDatabase(t)
	seedFixtures(t, db)
	c := newClient()
	waitForReady(t, c)

	email := fmt.Sprintf("saml-e2e-%s@example.com", uuid.NewString()[:8])
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash E2E password: %v", err)
	}
	user := models.User{
		ID:             uuid.New(),
		OrganizationID: uuid.MustParse(defaultOrganizationID),
		Email:          email,
		PasswordHash:   string(passwordHash),
		EmailVerified:  true,
		IsActive:       true,
		Name:           "SAML E2E User",
		FirstName:      "SAML",
		LastName:       "E2E",
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create E2E user: %v", err)
	}
	if err := db.Create(&models.UserAppMembership{
		UserID: user.ID,
		AppID:  uuid.MustParse(defaultAppID),
		Source: "admin",
	}).Error; err != nil {
		t.Fatalf("create E2E user membership: %v", err)
	}
	userID := user.ID.String()

	res := c.call(t, http.MethodPost, "/login", map[string]any{
		"email":    email,
		"password": testPassword,
	}, "")
	c.expect(t, res, http.StatusOK, "login SAML user")
	accessToken := mustString(t, res.body, "access_token", "login SAML user")

	status, body := adminCall(t, http.MethodPut, "/admin/apps/"+defaultAppID+"/saml-idp", map[string]any{"enabled": true})
	if status != http.StatusOK {
		t.Fatalf("enable SAML IdP: status %d, body %v", status, body)
	}
	spEntityID := "https://sp-e2e-" + uuid.NewString() + ".example.test/entity"
	spACSURL := "https://sp-e2e.example.test/acs"
	spSLOURL := "https://sp-e2e.example.test/slo"
	status, body = adminCall(t, http.MethodPost, "/admin/apps/"+defaultAppID+"/saml-idp/service-providers", map[string]any{
		"name":              "E2E SAML SP",
		"entity_id":         spEntityID,
		"acs_url":           spACSURL,
		"slo_url":           spSLOURL,
		"name_id_format":    "persistent",
		"attribute_mapping": map[string]string{"email": "email", "givenName": "givenName", "familyName": "familyName", "name": "name"},
		"enabled":           true,
	})
	if status != http.StatusCreated {
		t.Fatalf("register SAML SP: status %d, body %v", status, body)
	}

	metadataResponse, err := http.Get(strings.TrimRight(c.baseURL, "/") + "/saml/idp/" + defaultAppID + "/metadata")
	if err != nil {
		t.Fatalf("fetch IdP metadata: %v", err)
	}
	metadataRaw, err := io.ReadAll(io.LimitReader(metadataResponse.Body, 4<<20))
	_ = metadataResponse.Body.Close()
	if err != nil {
		t.Fatalf("read IdP metadata: %v", err)
	}
	if metadataResponse.StatusCode != http.StatusOK {
		t.Fatalf("fetch IdP metadata: status %d: %s", metadataResponse.StatusCode, truncate(metadataRaw))
	}
	var idpMetadata saml.EntityDescriptor
	if err := xml.Unmarshal(metadataRaw, &idpMetadata); err != nil {
		t.Fatalf("parse IdP metadata: %v", err)
	}
	sp := &saml.ServiceProvider{
		EntityID:          spEntityID,
		AcsURL:            mustURL(t, spACSURL),
		SloURL:            mustURL(t, spSLOURL),
		MetadataURL:       mustURL(t, "https://sp-e2e.example.test/metadata"),
		IDPMetadata:       &idpMetadata,
		AuthnNameIDFormat: saml.PersistentNameIDFormat,
		ClientAddress:     func(*http.Request) string { return "" },
	}
	ssoRequest, err := sp.MakeAuthenticationRequest(
		sp.GetSSOBindingLocation(saml.HTTPRedirectBinding),
		saml.HTTPRedirectBinding,
		saml.HTTPPostBinding,
	)
	if err != nil {
		t.Fatalf("MakeAuthenticationRequest: %v", err)
	}
	redirectURL, err := ssoRequest.Redirect("e2e-relay-state", sp)
	if err != nil {
		t.Fatalf("AuthnRequest.Redirect: %v", err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	browser := &http.Client{
		Timeout: 20 * time.Second,
		Jar:     jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	authnResponse, err := browser.Get(redirectURL.String())
	if err != nil {
		t.Fatalf("start SAML login: %v", err)
	}
	_ = authnResponse.Body.Close()
	if authnResponse.StatusCode != http.StatusFound {
		t.Fatalf("start SAML login status = %d, want 302", authnResponse.StatusCode)
	}
	loginURL, err := url.Parse(authnResponse.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse SAML login location: %v", err)
	}
	state := loginURL.Query().Get("state")
	if state == "" {
		t.Fatalf("SAML login redirect has no state: %s", authnResponse.Header.Get("Location"))
	}

	completePayload, err := json.Marshal(map[string]string{"state": state})
	if err != nil {
		t.Fatalf("marshal completion payload: %v", err)
	}
	completeRequest, err := http.NewRequest(http.MethodPost,
		strings.TrimRight(c.baseURL, "/")+"/saml/idp/"+defaultAppID+"/sso/complete",
		strings.NewReader(string(completePayload)))
	if err != nil {
		t.Fatalf("build completion request: %v", err)
	}
	completeRequest.Header.Set("Content-Type", "application/json")
	completeRequest.Header.Set("Authorization", "Bearer "+accessToken)
	completeResponse, err := browser.Do(completeRequest)
	if err != nil {
		t.Fatalf("complete SAML login: %v", err)
	}
	completeBody, err := io.ReadAll(io.LimitReader(completeResponse.Body, 4<<20))
	_ = completeResponse.Body.Close()
	if err != nil {
		t.Fatalf("read completion response: %v", err)
	}
	if completeResponse.StatusCode != http.StatusOK {
		t.Fatalf("complete SAML login status = %d: %s", completeResponse.StatusCode, truncate(completeBody))
	}
	responseMatch := e2eSAMLResponsePattern.FindStringSubmatch(string(completeBody))
	if len(responseMatch) != 2 {
		t.Fatalf("completion response has no SAMLResponse: %s", truncate(completeBody))
	}
	relayState := ""
	if relayMatch := e2eRelayStatePattern.FindStringSubmatch(string(completeBody)); len(relayMatch) == 2 {
		relayState = html.UnescapeString(relayMatch[1])
	}
	if relayState != "e2e-relay-state" {
		t.Fatalf("RelayState = %q, want e2e-relay-state", relayState)
	}
	acsValues := url.Values{
		"SAMLResponse": {html.UnescapeString(responseMatch[1])},
		"RelayState":   {relayState},
	}
	parseRequest, err := http.NewRequest(http.MethodPost, sp.AcsURL.String(), strings.NewReader(acsValues.Encode()))
	if err != nil {
		t.Fatalf("build ACS request: %v", err)
	}
	parseRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := parseRequest.ParseForm(); err != nil {
		t.Fatalf("parse ACS form: %v", err)
	}
	assertion, err := sp.ParseResponse(parseRequest, []string{ssoRequest.ID})
	if err != nil {
		t.Fatalf("ParseResponse: %v", err)
	}
	if assertion.Subject == nil || assertion.Subject.NameID == nil || assertion.Subject.NameID.Value != userID {
		t.Fatalf("SAML NameID = %+v, want user ID %s", assertion.Subject, userID)
	}
	attributes := map[string]string{}
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			if len(attribute.Values) > 0 {
				attributes[attribute.Name] = attribute.Values[0].Value
			}
		}
	}
	if attributes["email"] != email {
		t.Fatalf("SAML email attribute = %q, want %q (attributes=%v)", attributes["email"], email, attributes)
	}
}

func mustURL(t *testing.T, raw string) url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return *parsed
}
