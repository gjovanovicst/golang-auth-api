package orgsso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
	"github.com/gjovanovicst/auth_api/internal/social"
	apperrors "github.com/gjovanovicst/auth_api/pkg/errors"
)

func ssoTestRouter(login *LoginService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(login)
	router := gin.New()
	router.GET("/auth/sso/:app_id/:provider_id/start", handler.Start)
	router.GET("/auth/sso/oidc/callback", handler.OIDCCallback)
	router.POST("/auth/sso/saml/:provider_id/acs", handler.SAMLACS)
	router.POST("/auth/sso/exchange", handler.Exchange)
	return router
}

func assertRetryable(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
		t.Fatalf("status=%d retry-after=%q body=%s, want a retryable 503",
			recorder.Code, recorder.Header().Get("Retry-After"), recorder.Body.String())
	}
	if recorder.Header().Get("Set-Cookie") != "" {
		t.Fatalf("outage changed the browser binding: %q", recorder.Header().Get("Set-Cookie"))
	}
}

func (f *samlSecurityFixture) postACS(t *testing.T, router *gin.Engine, samlResponse, relayState string) *httptest.ResponseRecorder {
	t.Helper()
	target, err := url.Parse(f.service.SAMLACSURL(f.provider.ID))
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, target.Path,
		strings.NewReader(url.Values{"SAMLResponse": {samlResponse}, "RelayState": {relayState}}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(&http.Cookie{Name: orgSSOStateCookieName, Value: relayState})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// instance returns a login service with its own stores, as another API process would have.
func (f *samlSecurityFixture) instance() *LoginService {
	login := *f.login
	login.State = NewRedisStateStore()
	login.ReplayCache = NewRedisSAMLReplayCache()
	return &login
}

func TestSSOStartAndExchangeFailClosedDuringOutage(t *testing.T) {
	f := newSAMLSecurityFixture(t)
	login := f.instance()
	login.Social = &social.Service{}
	router := ssoTestRouter(login)
	redistest.Break(t)

	start := httptest.NewRecorder()
	router.ServeHTTP(start, httptest.NewRequest(http.MethodGet,
		"/auth/sso/"+f.appID.String()+"/"+f.provider.ID.String()+"/start?redirect_uri="+
			url.QueryEscape("http://localhost:5173/callback"), nil))
	assertRetryable(t, start)

	request := httptest.NewRequest(http.MethodPost, "/auth/sso/exchange", strings.NewReader(`{"code":"one-time-code"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: orgSSOStateCookieName, Value: "nonce"})
	exchange := httptest.NewRecorder()
	router.ServeHTTP(exchange, request)
	assertRetryable(t, exchange)
}

// The login state is readable but the replay store is not: a valid signed assertion must
// still be refused, as another instance may already have accepted it.
func TestSAMLReplayStoreOutageRefusesValidAssertion(t *testing.T) {
	f := newSAMLSecurityFixture(t)
	start := f.start(t)
	form := f.response(t, start)
	login := *f.login
	login.ReplayCache = NewRedisSAMLReplayCache()
	redistest.Break(t)

	assertRetryable(t, f.postACS(t, ssoTestRouter(&login), form.SAMLResponse, form.RelayState))
	if len(f.state.exchange) != 0 {
		t.Fatal("an exchange code was issued without a replay check")
	}
}

func TestSAMLLoginSurvivesOutageBetweenStartAndCallback(t *testing.T) {
	redistest.Connect(t)
	f := newSAMLSecurityFixture(t)
	instanceA, instanceB := f.instance(), f.instance()
	start, err := instanceA.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback")
	if err != nil {
		t.Fatal(err)
	}
	form := f.response(t, start)
	routerA, routerB := ssoTestRouter(instanceA), ssoTestRouter(instanceB)

	recoverRedis := redistest.Break(t)
	assertRetryable(t, f.postACS(t, routerB, form.SAMLResponse, form.RelayState))
	recoverRedis()

	// The state was not consumed during the outage: the other instance completes the login.
	if recorder := f.postACS(t, routerB, form.SAMLResponse, form.RelayState); recorder.Code != http.StatusFound {
		t.Fatalf("retry after recovery: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder := f.postACS(t, routerA, form.SAMLResponse, form.RelayState); recorder.Code != http.StatusBadRequest {
		t.Fatalf("callback replayed on the first instance: status=%d", recorder.Code)
	}
}

func TestSAMLAssertionReplayIsRejectedByAnotherInstance(t *testing.T) {
	redistest.Connect(t)
	f := newSAMLSecurityFixture(t)
	instanceA, instanceB := f.instance(), f.instance()
	start, err := instanceA.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback")
	if err != nil {
		t.Fatal(err)
	}
	transaction, err := instanceA.State.ConsumeLogin(start.StateNonce)
	if err != nil || transaction == "" {
		t.Fatalf("login transaction=(%q,%v)", transaction, err)
	}
	form := f.response(t, start)
	// Put the same login state back for each attempt, so only the assertion record can
	// tell the second one apart.
	complete := func(login *LoginService) error {
		if err := login.State.SaveLogin(start.StateNonce, transaction, time.Minute); err != nil {
			t.Fatal(err)
		}
		_, err := login.CompleteSAML(context.Background(), f.provider.ID, form.RelayState, start.StateNonce, f.acsRequest(t, form))
		return err
	}
	if err := complete(instanceA); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if err := complete(instanceB); err == nil || IsStateUnavailable(err) {
		t.Fatalf("replay on another instance: err=%v, want an invalid login", err)
	}
}

func TestOIDCCallbackStateIsSharedAndSingleUse(t *testing.T) {
	redistest.Connect(t)
	f := newOIDCSecurityFixture(t)
	instanceA, instanceB := *f.login, *f.login
	instanceA.State, instanceB.State = NewRedisStateStore(), NewRedisStateStore()
	start, err := instanceA.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/auth/callback")
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	f.idp.expectedNonce = authURL.Query().Get("nonce")
	callback := func(login *LoginService) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/auth/sso/oidc/callback?code=code-1&state="+
			url.QueryEscape(authURL.Query().Get("state")), nil)
		request.AddCookie(&http.Cookie{Name: orgSSOStateCookieName, Value: start.StateNonce})
		recorder := httptest.NewRecorder()
		ssoTestRouter(login).ServeHTTP(recorder, request)
		return recorder
	}

	recoverRedis := redistest.Break(t)
	assertRetryable(t, callback(&instanceB))
	recoverRedis()

	completed := callback(&instanceB)
	if completed.Code != http.StatusFound {
		t.Fatalf("callback on another instance: status=%d body=%s", completed.Code, completed.Body.String())
	}
	if replay := callback(&instanceA); replay.Code != http.StatusBadRequest {
		t.Fatalf("replayed callback: status=%d", replay.Code)
	}

	location, err := url.Parse(completed.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := location.Query().Get("sso_code")
	if payload, err := instanceA.State.ConsumeExchange(code); err != nil || payload == "" {
		t.Fatalf("exchange code on the first instance=(%q,%v)", payload, err)
	}
	if payload, err := instanceB.State.ConsumeExchange(code); err != nil || payload != "" {
		t.Fatalf("exchange code was redeemable twice: (%q,%v)", payload, err)
	}
}

func TestSessionStoreFailureIsRetryable(t *testing.T) {
	if err := sessionCreationError(apperrors.NewAppError(apperrors.ErrInternal, "store failed")); !IsStateUnavailable(err) {
		t.Fatalf("session store failure: err=%v, want a retryable error", err)
	}
	if err := sessionCreationError(apperrors.NewAppError(apperrors.ErrForbidden, "denied")); IsStateUnavailable(err) {
		t.Fatalf("refused session reported as an outage: %v", err)
	}
}
