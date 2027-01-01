package samlidp

import (
	"context"
	"encoding/xml"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
	"github.com/russellhaering/goxmldsig"
	"gorm.io/gorm"
)

const (
	testSPEntityID = "https://sp.example.test/entity"
	testSPAcsURL   = "https://sp.example.test/acs"
	testSPSLOURL   = "https://sp.example.test/slo"
)

type fakeUserLookup struct {
	users map[string]*models.User
}

func (f fakeUserLookup) GetUserByID(id string) (*models.User, error) {
	user, ok := f.users[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return user, nil
}

// Test-only: production uses the shared Redis store and has no in-memory fallback.
type memoryLoginStateStore struct {
	entries map[string]string
}

func newMemoryLoginStateStore() *memoryLoginStateStore {
	return &memoryLoginStateStore{entries: map[string]string{}}
}

func (s *memoryLoginStateStore) SaveLogin(nonce, payload string, _ time.Duration) error {
	s.entries[nonce] = payload
	return nil
}

func (s *memoryLoginStateStore) GetLogin(nonce string) (string, error) {
	return s.entries[nonce], nil
}

func (s *memoryLoginStateStore) ConsumeLogin(nonce string) (string, error) {
	payload := s.entries[nonce]
	delete(s.entries, nonce)
	return payload, nil
}

// Test-only: production uses the shared Redis store and has no in-memory fallback.
type memoryReplayCache struct {
	entries map[string]time.Time
}

func newMemoryReplayCache() *memoryReplayCache {
	return &memoryReplayCache{entries: map[string]time.Time{}}
}

func (c *memoryReplayCache) Consume(key string, expiresAt time.Time) error {
	if _, exists := c.entries[key]; exists {
		return saml.ErrAssertionReplayed
	}
	if !expiresAt.After(time.Now()) {
		return errors.New("already expired")
	}
	c.entries[key] = expiresAt
	return nil
}

type samlSSOEnv struct {
	handler        *Handler
	router         *gin.Engine
	service        *Service
	appID          uuid.UUID
	user           *models.User
	sp             *saml.ServiceProvider
	spRegistration *models.SAMLServiceProvider
	state          *memoryLoginStateStore
	replay         *memoryReplayCache
	authUserID     string
	authAppID      string
	authSession    string
}

func mustParseURL(t *testing.T, raw string) url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return *parsed
}

func newSAMLTESTEnv(t *testing.T) *samlSSOEnv {
	t.Helper()
	service, _, _ := newTestService(t)
	service.Now = nil
	ctx := context.Background()
	appID := uuid.New()
	if _, err := service.UpdateConfig(ctx, appID, true, ""); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	material, err := service.generateKeyMaterial()
	if err != nil {
		t.Fatalf("generate SP key: %v", err)
	}
	sp := &saml.ServiceProvider{
		EntityID:          testSPEntityID,
		Key:               material.PrivateKey,
		Certificate:       material.Cert,
		AcsURL:            mustParseURL(t, testSPAcsURL),
		SloURL:            mustParseURL(t, testSPSLOURL),
		MetadataURL:       mustParseURL(t, "https://sp.example.test/metadata"),
		SignatureMethod:   "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256",
		AuthnNameIDFormat: saml.PersistentNameIDFormat,
		LogoutBindings: []string{
			saml.HTTPRedirectBinding,
			saml.HTTPPostBinding,
		},
	}
	spMetadata, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
	if err != nil {
		t.Fatalf("marshal SP metadata: %v", err)
	}
	enabled := true
	registration, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name:        "Test SP",
		MetadataXML: string(spMetadata),
		Enabled:     &enabled,
	})
	if err != nil {
		t.Fatalf("CreateServiceProvider: %v", err)
	}
	idpMetadataXML, err := service.Metadata(ctx, appID)
	if err != nil {
		t.Fatalf("Metadata: %v", err)
	}
	var idpMetadata saml.EntityDescriptor
	if err := xml.Unmarshal(idpMetadataXML, &idpMetadata); err != nil {
		t.Fatalf("parse IdP metadata: %v", err)
	}
	sp.IDPMetadata = &idpMetadata

	user := &models.User{
		ID:             uuid.New(),
		OrganizationID: uuid.New(),
		Email:          "alice@example.test",
		EmailVerified:  true,
		IsActive:       true,
		Name:           "Alice Example",
		FirstName:      "Alice",
		LastName:       "Example",
	}
	app := &models.Application{ID: appID, Name: "Acme", PasskeyLoginEnabled: true}
	handler := NewHandler(service, testAppLookup{apps: map[string]*models.Application{appID.String(): app}}, testOrgChecker{})
	stateStore := newMemoryLoginStateStore()
	replayCache := newMemoryReplayCache()
	handler.Users = fakeUserLookup{users: map[string]*models.User{user.ID.String(): user}}
	handler.State = stateStore
	handler.ReplayCache = replayCache
	env := &samlSSOEnv{
		handler:        handler,
		service:        service,
		appID:          appID,
		user:           user,
		sp:             sp,
		spRegistration: registration,
		state:          stateStore,
		replay:         replayCache,
		authUserID:     user.ID.String(),
		authAppID:      appID.String(),
		authSession:    "session-1",
	}
	router := gin.New()
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	router.HTMLRender = renderer
	router.GET("/saml/idp/:app_id/sso", handler.SSO)
	router.POST("/saml/idp/:app_id/sso", handler.SSO)
	router.GET("/saml/idp/:app_id/login", handler.LoginPage)
	router.GET("/saml/idp/:app_id/slo", handler.SLO)
	router.POST("/saml/idp/:app_id/slo", handler.SLO)
	router.GET("/saml/idp/:app_id/metadata", handler.Metadata)
	router.POST("/saml/idp/:app_id/sso/complete",
		handler.CompleteAuditMiddleware(),
		func(c *gin.Context) {
			c.Set("userID", env.authUserID)
			c.Set("appID", env.authAppID)
			c.Set("sessionID", env.authSession)
			c.Next()
		},
		handler.CompleteSSO,
	)
	env.router = router
	return env
}

func (e *samlSSOEnv) startLogin(t *testing.T, sp *saml.ServiceProvider, relayState string) (string, string, *http.Cookie) {
	t.Helper()
	idpSSO := sp.GetSSOBindingLocation(saml.HTTPRedirectBinding)
	authnRequest, err := sp.MakeAuthenticationRequest(idpSSO, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatalf("MakeAuthenticationRequest: %v", err)
	}
	redirectURL, err := authnRequest.Redirect(relayState, sp)
	if err != nil {
		t.Fatalf("AuthnRequest.Redirect: %v", err)
	}
	recorder := httptest.NewRecorder()
	e.router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, redirectURL.RequestURI(), nil))
	if recorder.Code != http.StatusFound {
		t.Fatalf("SSO start status = %d, want 302; body=%s", recorder.Code, recorder.Body.String())
	}
	location, err := url.Parse(recorder.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse login location: %v", err)
	}
	state := location.Query().Get("state")
	if state == "" {
		t.Fatal("login redirect has no state")
	}
	var cookie *http.Cookie
	for _, candidate := range recorder.Result().Cookies() {
		if candidate.Name == samlLoginCookieName {
			cookie = candidate
			break
		}
	}
	if cookie == nil {
		t.Fatal("login redirect has no SAML state cookie")
	}
	return authnRequest.ID, state, cookie
}

func (e *samlSSOEnv) complete(t *testing.T, state string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/saml/idp/"+e.appID.String()+"/sso/complete",
		strings.NewReader(`{"state":"`+state+`"}`))
	request.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	e.router.ServeHTTP(recorder, request)
	return recorder
}

func (e *samlSSOEnv) loginResponse(t *testing.T) (string, string, string) {
	t.Helper()
	authnRequestID, state, cookie := e.startLogin(t, e.sp, "relay-state")
	recorder := e.complete(t, state, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("completion status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	samlResponse, relayState := extractSAMLResponse(t, recorder.Body.String())
	return authnRequestID, samlResponse, relayState
}

var samlResponsePattern = regexp.MustCompile(`name="SAMLResponse" value="([^"]+)"`)
var relayStatePattern = regexp.MustCompile(`name="RelayState" value="([^"]*)"`)

func extractSAMLResponse(t *testing.T, body string) (string, string) {
	t.Helper()
	responseMatch := samlResponsePattern.FindStringSubmatch(body)
	if len(responseMatch) != 2 {
		t.Fatalf("SAML response form has no SAMLResponse: %s", body)
	}
	relayState := ""
	if relayMatch := relayStatePattern.FindStringSubmatch(body); len(relayMatch) == 2 {
		relayState = html.UnescapeString(relayMatch[1])
	}
	return html.UnescapeString(responseMatch[1]), relayState
}

func parseSAMLResponseRaw(
	sp *saml.ServiceProvider,
	authnRequestID string,
	samlResponse string,
	relayState string,
) (*saml.Assertion, *http.Request, error) {
	values := url.Values{
		"SAMLResponse": {samlResponse},
		"RelayState":   {relayState},
	}
	parseRequest := httptest.NewRequest(http.MethodPost, sp.AcsURL.String(), strings.NewReader(values.Encode()))
	parseRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	parseRequest.RemoteAddr = "192.0.2.1:1234"
	if err := parseRequest.ParseForm(); err != nil {
		return nil, nil, err
	}
	assertion, err := sp.ParseResponse(parseRequest, []string{authnRequestID})
	return assertion, parseRequest, err
}

func parseSAMLResponse(
	t *testing.T,
	sp *saml.ServiceProvider,
	authnRequestID string,
	samlResponse string,
	relayState string,
) (*saml.Assertion, *http.Request) {
	t.Helper()
	assertion, parseRequest, err := parseSAMLResponseRaw(sp, authnRequestID, samlResponse, relayState)
	if err != nil {
		t.Fatalf("ParseResponse: %v", err)
	}
	return assertion, parseRequest
}

func TestSAMLSPInitiatedSSOCompletesAndValidates(t *testing.T) {
	env := newSAMLTESTEnv(t)
	authnRequestID, state, cookie := env.startLogin(t, env.sp, "relay-state")

	loginRequest := httptest.NewRequest(http.MethodGet, "/saml/idp/"+env.appID.String()+"/login?state="+url.QueryEscape(state), nil)
	loginRequest.AddCookie(cookie)
	loginRecorder := httptest.NewRecorder()
	env.router.ServeHTTP(loginRecorder, loginRequest)
	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("login page status = %d, want 200; body=%s", loginRecorder.Code, loginRecorder.Body.String())
	}
	if !strings.Contains(loginRecorder.Body.String(), "Sign in with a passkey") ||
		!strings.Contains(loginRecorder.Body.String(), "/2fa/login-verify") {
		t.Fatalf("login page is missing expected sign-in/2FA controls: %s", loginRecorder.Body.String())
	}

	recorder := env.complete(t, state, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("completion status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "PRIVATE KEY") {
		t.Fatal("SAML response leaked private key material")
	}
	samlResponse, relayState := extractSAMLResponse(t, recorder.Body.String())
	if relayState != "relay-state" {
		t.Fatalf("RelayState = %q, want relay-state", relayState)
	}
	spReplay := newMemoryReplayCache()
	env.sp.ReplayCache = spReplay
	assertion, parseRequest := parseSAMLResponse(t, env.sp, authnRequestID, samlResponse, relayState)
	if assertion.Subject == nil || assertion.Subject.NameID == nil {
		t.Fatal("assertion has no subject NameID")
	}
	if assertion.Subject.NameID.Value != env.user.ID.String() {
		t.Fatalf("NameID = %q, want %q", assertion.Subject.NameID.Value, env.user.ID.String())
	}
	if assertion.Subject.NameID.Format != string(saml.PersistentNameIDFormat) {
		t.Fatalf("NameID format = %q, want persistent", assertion.Subject.NameID.Format)
	}
	if assertion.Subject.SubjectConfirmations[0].SubjectConfirmationData.InResponseTo != authnRequestID {
		t.Fatalf("InResponseTo = %q, want %q",
			assertion.Subject.SubjectConfirmations[0].SubjectConfirmationData.InResponseTo, authnRequestID)
	}
	if assertion.Subject.SubjectConfirmations[0].SubjectConfirmationData.Recipient != testSPAcsURL {
		t.Fatalf("Recipient = %q, want %q", assertion.Subject.SubjectConfirmations[0].SubjectConfirmationData.Recipient, testSPAcsURL)
	}
	if len(assertion.Conditions.AudienceRestrictions) != 1 ||
		assertion.Conditions.AudienceRestrictions[0].Audience.Value != testSPEntityID {
		t.Fatalf("audience restrictions = %+v", assertion.Conditions.AudienceRestrictions)
	}
	attributeValues := map[string]string{}
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			if len(attribute.Values) > 0 {
				attributeValues[attribute.Name] = attribute.Values[0].Value
			}
		}
	}
	for name, want := range map[string]string{
		"email":      env.user.Email,
		"givenName":  env.user.FirstName,
		"familyName": env.user.LastName,
		"name":       env.user.Name,
	} {
		if attributeValues[name] != want {
			t.Fatalf("attribute %s = %q, want %q (all=%v)", name, attributeValues[name], want, attributeValues)
		}
	}

	if _, err := env.sp.ParseResponse(parseRequest, []string{authnRequestID}); !errors.Is(err, saml.ErrAssertionReplayed) {
		t.Fatalf("replayed assertion error = %v, want ErrAssertionReplayed", err)
	}

	// The login transaction is single-use even when the browser replays the completion request.
	replayRecorder := env.complete(t, state, cookie)
	if replayRecorder.Code == http.StatusOK {
		t.Fatalf("replayed login transaction was accepted: %s", replayRecorder.Body.String())
	}
}

func TestSAMLSSORejectsUnknownWrongACSAndDisabledSP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newSAMLTESTEnv(t)
	sendAuthnRequest := func(sp *saml.ServiceProvider) *httptest.ResponseRecorder {
		idpSSO := sp.GetSSOBindingLocation(saml.HTTPRedirectBinding)
		request, err := sp.MakeAuthenticationRequest(idpSSO, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
		if err != nil {
			t.Fatalf("MakeAuthenticationRequest: %v", err)
		}
		redirectURL, err := request.Redirect("relay", sp)
		if err != nil {
			t.Fatalf("redirect request: %v", err)
		}
		recorder := httptest.NewRecorder()
		env.router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, redirectURL.RequestURI(), nil))
		return recorder
	}

	unknown := *env.sp
	unknown.EntityID = "https://unknown.example.test/entity"
	unknown.IDPMetadata = env.sp.IDPMetadata
	if recorder := sendAuthnRequest(&unknown); recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown SP status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
	}

	wrongACS := *env.sp
	wrongACS.AcsURL = mustParseURL(t, "https://evil.example.test/acs")
	wrongACS.IDPMetadata = env.sp.IDPMetadata
	if recorder := sendAuthnRequest(&wrongACS); recorder.Code != http.StatusBadRequest {
		t.Fatalf("wrong ACS status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
	}

	disabled := false
	if _, err := env.service.UpdateServiceProvider(context.Background(), env.appID, env.spRegistration.ID, ServiceProviderInput{
		Name:         env.spRegistration.Name,
		EntityID:     env.spRegistration.EntityID,
		ACSURL:       env.spRegistration.ACSURL,
		SLOURL:       env.spRegistration.SLOURL,
		NameIDFormat: env.spRegistration.NameIDFormat,
		Enabled:      &disabled,
		MetadataXML:  env.spRegistration.MetadataXML,
	}); err != nil {
		t.Fatalf("disable SP: %v", err)
	}
	if recorder := sendAuthnRequest(env.sp); recorder.Code != http.StatusBadRequest {
		t.Fatalf("disabled SP status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestSAMLCompleteRejectsIneligibleUsersAndCrossApplication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newSAMLTESTEnv(t)
	users := env.handler.Users.(fakeUserLookup).users
	inactive := &models.User{
		ID: uuid.New(), Email: "inactive@example.test", EmailVerified: true, IsActive: false,
	}
	unverified := &models.User{
		ID: uuid.New(), Email: "unverified@example.test", EmailVerified: false, IsActive: true,
	}
	users[inactive.ID.String()] = inactive
	users[unverified.ID.String()] = unverified

	_, state, cookie := env.startLogin(t, env.sp, "relay")
	for _, testCase := range []struct {
		name       string
		userID     string
		appID      string
		wantStatus int
	}{
		{"inactive user", inactive.ID.String(), env.appID.String(), http.StatusForbidden},
		{"unverified user", unverified.ID.String(), env.appID.String(), http.StatusForbidden},
		{"cross-application token", env.user.ID.String(), uuid.NewString(), http.StatusUnauthorized},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			env.authUserID = testCase.userID
			env.authAppID = testCase.appID
			recorder := env.complete(t, state, cookie)
			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, testCase.wantStatus, recorder.Body.String())
			}
			body := recorder.Body.String()
			if !strings.Contains(body, "Sign-in could not be completed") {
				t.Fatalf("completion error is not generic: %s", body)
			}
			if strings.Contains(body, "inactive") || strings.Contains(body, "verified") {
				t.Fatalf("completion error leaked eligibility details: %s", body)
			}
		})
	}

	env.authUserID = env.user.ID.String()
	env.authAppID = env.appID.String()
	recorder := env.complete(t, state, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("valid completion after rejected attempts status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestSAMLAssertionRejectsWrongAudienceRecipientRequestAndClock(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newSAMLTESTEnv(t)
	authnRequestID, samlResponse, relayState := env.loginResponse(t)

	wrongAudience := *env.sp
	wrongAudience.EntityID = "https://other-sp.example.test/entity"
	wrongAudience.IDPMetadata = env.sp.IDPMetadata
	wrongAudience.ReplayCache = newMemoryReplayCache()
	if _, _, err := parseSAMLResponseRaw(&wrongAudience, authnRequestID, samlResponse, relayState); !errors.Is(err, saml.ErrAudienceMismatch) {
		t.Fatalf("wrong audience error = %v, want ErrAudienceMismatch", err)
	}

	wrongRecipient := *env.sp
	wrongRecipient.AcsURL = mustParseURL(t, "https://other-sp.example.test/acs")
	wrongRecipient.ReplayCache = newMemoryReplayCache()
	if _, _, err := parseSAMLResponseRaw(&wrongRecipient, authnRequestID, samlResponse, relayState); !errors.Is(err, saml.ErrDestinationMismatch) {
		t.Fatalf("wrong recipient error = %v, want ErrDestinationMismatch", err)
	}

	wrongRequest := *env.sp
	wrongRequest.ReplayCache = newMemoryReplayCache()
	if _, _, err := parseSAMLResponseRaw(&wrongRequest, "another-request-id", samlResponse, relayState); !errors.Is(err, saml.ErrRequestIDMismatch) {
		t.Fatalf("wrong InResponseTo error = %v, want ErrRequestIDMismatch", err)
	}

	expired := *env.sp
	expired.ReplayCache = newMemoryReplayCache()
	expired.Clock = dsig.NewFakeClockAt(time.Now().Add(10 * time.Minute))
	if _, _, err := parseSAMLResponseRaw(&expired, authnRequestID, samlResponse, relayState); !errors.Is(err, saml.ErrExpired) {
		t.Fatalf("expired assertion error = %v, want ErrExpired", err)
	}

	notYetValid := *env.sp
	notYetValid.ReplayCache = newMemoryReplayCache()
	notYetValid.MaxClockSkew = time.Second
	notYetValid.Clock = dsig.NewFakeClockAt(time.Now().Add(-1 * time.Minute))
	if _, _, err := parseSAMLResponseRaw(&notYetValid, authnRequestID, samlResponse, relayState); !errors.Is(err, saml.ErrNotYetValid) {
		t.Fatalf("not-yet-valid assertion error = %v, want ErrNotYetValid", err)
	}
}

func TestSAMLKeyRotationOverlapAndRetiredKeyRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newSAMLTESTEnv(t)
	clock := time.Now().UTC()
	env.service.Now = func() time.Time { return clock }
	env.service.PreviousKeyRetention = time.Second
	env.sp.Clock = dsig.NewFakeClockAt(clock)

	authnRequestID, samlResponse, relayState := env.loginResponse(t)

	if _, err := env.service.RotateKey(context.Background(), env.appID); err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	rotatedMetadataXML, err := env.service.Metadata(context.Background(), env.appID)
	if err != nil {
		t.Fatalf("rotated Metadata: %v", err)
	}
	var rotatedMetadata saml.EntityDescriptor
	if err := xml.Unmarshal(rotatedMetadataXML, &rotatedMetadata); err != nil {
		t.Fatalf("parse rotated metadata: %v", err)
	}
	if got := len(rotatedMetadata.IDPSSODescriptors[0].KeyDescriptors); got != 3 {
		t.Fatalf("overlap key descriptors = %d, want 3", got)
	}
	spOverlap := *env.sp
	spOverlap.IDPMetadata = &rotatedMetadata
	spOverlap.Clock = dsig.NewFakeClockAt(clock)
	spOverlap.ReplayCache = nil
	if _, _, err := parseSAMLResponseRaw(&spOverlap, authnRequestID, samlResponse, relayState); err != nil {
		t.Fatalf("assertion signed before rotation should verify during overlap: %v", err)
	}

	clock = clock.Add(2 * time.Second)
	retiredMetadataXML, err := env.service.Metadata(context.Background(), env.appID)
	if err != nil {
		t.Fatalf("retired Metadata: %v", err)
	}
	var retiredMetadata saml.EntityDescriptor
	if err := xml.Unmarshal(retiredMetadataXML, &retiredMetadata); err != nil {
		t.Fatalf("parse retired metadata: %v", err)
	}
	if got := len(retiredMetadata.IDPSSODescriptors[0].KeyDescriptors); got != 2 {
		t.Fatalf("retired key descriptors = %d, want 2", got)
	}
	spRetired := *env.sp
	spRetired.IDPMetadata = &retiredMetadata
	spRetired.Clock = dsig.NewFakeClockAt(clock)
	spRetired.ReplayCache = nil
	if _, _, err := parseSAMLResponseRaw(&spRetired, authnRequestID, samlResponse, relayState); err == nil {
		t.Fatal("assertion signed by the retired key was accepted after the overlap window")
	}
}

func TestSAMLSPInitiatedSLOAndReplayRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	env := newSAMLTESTEnv(t)
	idpSLO := env.sp.GetSLOBindingLocation(saml.HTTPRedirectBinding)
	if idpSLO == "" {
		t.Fatal("IdP metadata has no redirect SLO endpoint")
	}
	logoutRequest, err := env.sp.MakeLogoutRequest(idpSLO, env.user.ID.String())
	if err != nil {
		t.Fatalf("MakeLogoutRequest: %v", err)
	}
	logoutURL, err := env.sp.RedirectLogoutRequestURL(logoutRequest, "relay-slo")
	if err != nil {
		t.Fatalf("RedirectLogoutRequestURL: %v", err)
	}
	recorder := httptest.NewRecorder()
	env.router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, logoutURL.RequestURI(), nil))
	if recorder.Code != http.StatusFound {
		t.Fatalf("SLO status = %d, want 302; body=%s", recorder.Code, recorder.Body.String())
	}
	responseURL := recorder.Header().Get("Location")
	parseRequest := httptest.NewRequest(http.MethodGet, responseURL, nil)
	if err := parseRequest.ParseForm(); err != nil {
		t.Fatalf("parse logout response request: %v", err)
	}
	logoutResponse, err := env.sp.ParseLogoutResponse(parseRequest, []string{logoutRequest.ID})
	if err != nil {
		t.Fatalf("ParseLogoutResponse: %v", err)
	}
	if logoutResponse.Status.StatusCode.Value != saml.StatusSuccess {
		t.Fatalf("SLO status code = %q, want success", logoutResponse.Status.StatusCode.Value)
	}
	if logoutResponse.InResponseTo != logoutRequest.ID {
		t.Fatalf("LogoutResponse InResponseTo = %q, want %q", logoutResponse.InResponseTo, logoutRequest.ID)
	}

	replayRecorder := httptest.NewRecorder()
	env.router.ServeHTTP(replayRecorder, httptest.NewRequest(http.MethodGet, logoutURL.RequestURI(), nil))
	if replayRecorder.Code != http.StatusBadRequest {
		t.Fatalf("replayed SLO status = %d, want 400; body=%s", replayRecorder.Code, replayRecorder.Body.String())
	}
}
