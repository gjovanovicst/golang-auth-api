package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// A browser withholds a SameSite=Strict cookie for every redirect of a navigation that
// another site (webmail) started, so a 302 to the GUI would show the login page. The
// sign-in must end on a page of our own that starts a new, same-site navigation.
func TestMagicLinkFromAnotherSiteContinuesOnOwnPage(t *testing.T) {
	db, handler, org, _ := setupAdminSSOIntegration(t)
	account, _ := createAdminSSOAccount(t, db, org.ID, "magic-link")
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.HTMLRender = renderer
	router.GET("/gui/magic-link-login/verify", handler.MagicLinkLoginVerify)
	verify := func(token string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/gui/magic-link-login/verify?token="+token, nil)
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	token := uuid.NewString()
	if err := redis.SetAdminMagicLinkToken(account.ID.String(), token, time.Minute); err != nil {
		t.Fatal(err)
	}
	recorder := verify(token)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Location") != "" ||
		!strings.Contains(recorder.Body.String(), `content="0;url=/gui/"`) {
		t.Fatalf("status=%d location=%q body=%s, want the continue page",
			recorder.Code, recorder.Header().Get("Location"), recorder.Body.String())
	}
	var session *http.Cookie
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == web.AdminSessionCookie {
			session = cookie
		}
	}
	if session == nil || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie=%v, want SameSite=Strict", session)
	}
	t.Cleanup(func() { _ = redis.DeleteAdminSession(session.Value) })
	if got, err := handler.AccountService.ValidateSession(session.Value); err != nil || got.ID != account.ID {
		t.Fatalf("session account=(%v,%v)", got, err)
	}

	for name, refused := range map[string]struct {
		token string
		code  int
	}{
		"used":    {token, http.StatusUnauthorized},
		"unknown": {uuid.NewString(), http.StatusUnauthorized},
		"missing": {"", http.StatusBadRequest},
	} {
		if recorder := verify(refused.token); recorder.Code != refused.code || recorder.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s token: status=%d set-cookie=%q", name, recorder.Code, recorder.Header().Get("Set-Cookie"))
		}
	}
}
