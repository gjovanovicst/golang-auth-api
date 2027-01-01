package samlidp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
)

func assertSAMLRetryable(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
		t.Fatalf("status=%d retry-after=%q body=%s, want a retryable 503",
			recorder.Code, recorder.Header().Get("Retry-After"), recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), `name="SAMLResponse"`) {
		t.Fatal("a SAML response was released during the outage")
	}
}

func (e *samlSSOEnv) get(target string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	e.router.ServeHTTP(recorder, request)
	return recorder
}

func (e *samlSSOEnv) ssoURL(t *testing.T) string {
	t.Helper()
	request, err := e.sp.MakeAuthenticationRequest(
		e.sp.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatal(err)
	}
	target, err := request.Redirect("relay-state", e.sp)
	if err != nil {
		t.Fatal(err)
	}
	return target.RequestURI()
}

func (e *samlSSOEnv) sloURL(t *testing.T) string {
	t.Helper()
	request, err := e.sp.MakeLogoutRequest(e.sp.GetSLOBindingLocation(saml.HTTPRedirectBinding), e.user.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	target, err := e.sp.RedirectLogoutRequestURL(request, "relay-slo")
	if err != nil {
		t.Fatal(err)
	}
	return target.RequestURI()
}

// useInstance gives the handler fresh Redis-backed stores, as another API process would have.
func (e *samlSSOEnv) useInstance() {
	e.handler.State = NewRedisStateStore()
	e.handler.ReplayCache = NewRedisReplayCache()
}

func TestSAMLIdPStartAndLogoutFailClosedDuringOutage(t *testing.T) {
	env := newSAMLTESTEnv(t)
	env.useInstance()
	redistest.Break(t)
	assertSAMLRetryable(t, env.get(env.ssoURL(t), nil))
	assertSAMLRetryable(t, env.get(env.sloURL(t), nil))
}

// The login state is readable but the replay store is not: no assertion may be released.
func TestSAMLIdPReplayStoreOutageReleasesNoAssertion(t *testing.T) {
	env := newSAMLTESTEnv(t)
	_, state, cookie := env.startLogin(t, env.sp, "relay-state")
	env.handler.ReplayCache = NewRedisReplayCache()
	redistest.Break(t)
	assertSAMLRetryable(t, env.complete(t, state, cookie))
}

func TestSAMLIdPLoginSurvivesOutageAndIsSingleUseAcrossInstances(t *testing.T) {
	redistest.Connect(t)
	env := newSAMLTESTEnv(t)
	env.useInstance()
	_, state, cookie := env.startLogin(t, env.sp, "relay-state")
	loginPage := "/saml/idp/" + env.appID.String() + "/login?state=" + state

	recoverRedis := redistest.Break(t)
	assertSAMLRetryable(t, env.get(loginPage, cookie))
	assertSAMLRetryable(t, env.complete(t, state, cookie))
	recoverRedis()

	env.useInstance()
	if recorder := env.get(loginPage, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("login page after recovery: status=%d", recorder.Code)
	}
	if recorder := env.complete(t, state, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("completion after recovery: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	env.useInstance()
	if recorder := env.complete(t, state, cookie); recorder.Code != http.StatusBadRequest {
		t.Fatalf("completion replayed on another instance: status=%d", recorder.Code)
	}
}

func TestSAMLIdPSignedRequestReplayIsRejectedByAnotherInstance(t *testing.T) {
	redistest.Connect(t)
	env := newSAMLTESTEnv(t)

	// The same signed AuthnRequest may open two login pages but yields one assertion.
	target := env.ssoURL(t)
	complete := func() int {
		env.useInstance()
		started := env.get(target, nil)
		if started.Code != http.StatusFound {
			t.Fatalf("SSO start: status=%d body=%s", started.Code, started.Body.String())
		}
		for _, cookie := range started.Result().Cookies() {
			if cookie.Name == samlLoginCookieName {
				return env.complete(t, cookie.Value, cookie).Code
			}
		}
		t.Fatal("SSO start set no login cookie")
		return 0
	}
	if code := complete(); code != http.StatusOK {
		t.Fatalf("first use: status=%d", code)
	}
	if code := complete(); code != http.StatusBadRequest {
		t.Fatalf("AuthnRequest replayed on another instance: status=%d, want 400", code)
	}

	logout := env.sloURL(t)
	env.useInstance()
	if recorder := env.get(logout, nil); recorder.Code != http.StatusFound {
		t.Fatalf("logout: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	env.useInstance()
	if recorder := env.get(logout, nil); recorder.Code != http.StatusBadRequest {
		t.Fatalf("LogoutRequest replayed on another instance: status=%d, want 400", recorder.Code)
	}
}
