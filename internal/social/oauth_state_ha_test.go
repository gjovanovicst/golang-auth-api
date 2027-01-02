package social

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// oauthFlow is one start/callback route pair; the callback completes the state first.
type oauthFlow struct{ start, callback string }

var oauthFlows = []oauthFlow{
	{"/auth/google/login", "/auth/google/callback"},
	{"/auth/facebook/login", "/auth/facebook/callback"},
	{"/auth/github/login", "/auth/github/callback"},
	{"/auth/google/link", "/auth/google/link/callback"},
	{"/auth/facebook/link", "/auth/facebook/link/callback"},
	{"/auth/github/link", "/auth/github/link/callback"},
}

// setupSharedOAuthState uses the production nonce store. The returned function builds a
// router with its own handler, as another API process would have.
func setupSharedOAuthState(t *testing.T) (newInstance func() *gin.Engine) {
	t.Helper()
	setupOAuthStateTest(t)
	oauthStateNonces = redisNonceStore{}

	// Provider settings are the only query these routes reach; answer it without a database.
	db, err := gorm.Open(postgres.Open("host=localhost dbname=unused"),
		&gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		config, ok := tx.Statement.Dest.(*models.OAuthProviderConfig)
		if !ok {
			_ = tx.AddError(errors.New("unexpected query"))
			return
		}
		config.ClientID, config.ClientSecret, config.IsEnabled = "client", "secret", true
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	return func() *gin.Engine {
		h := NewHandler(NewService(nil, NewRepository(db)))
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set("app_id", uuid.MustParse(testAppID))
			c.Set("userID", testVictimID)
		})
		router.GET("/auth/google/login", h.GoogleLogin)
		router.GET("/auth/google/callback", h.GoogleCallback)
		router.GET("/auth/facebook/login", h.FacebookLogin)
		router.GET("/auth/facebook/callback", h.FacebookCallback)
		router.GET("/auth/github/login", h.GithubLogin)
		router.GET("/auth/github/callback", h.GithubCallback)
		router.GET("/auth/google/link", h.GoogleLink)
		router.GET("/auth/google/link/callback", h.GoogleLinkCallback)
		router.GET("/auth/facebook/link", h.FacebookLink)
		router.GET("/auth/facebook/link/callback", h.FacebookLinkCallback)
		router.GET("/auth/github/link", h.GithubLink)
		router.GET("/auth/github/link/callback", h.GithubLinkCallback)
		return router
	}
}

func startOAuth(router *gin.Engine, flow oauthFlow) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		flow.start+"?redirect_uri="+url.QueryEscape(testRedirectURI), nil))
	return recorder
}

func startedState(t *testing.T, recorder *httptest.ResponseRecorder) (string, *http.Cookie) {
	t.Helper()
	location, err := url.Parse(recorder.Header().Get("Location"))
	if err != nil || recorder.Code != http.StatusTemporaryRedirect || location.Query().Get("state") == "" {
		t.Fatalf("start: status=%d location=%q body=%s", recorder.Code, location, recorder.Body.String())
	}
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == oauthStateCookieName {
			return location.Query().Get("state"), cookie
		}
	}
	t.Fatal("start did not set the binding cookie")
	return "", nil
}

// callbackOAuth omits the code, so an accepted state ends with authorization_code_missing
// instead of a call to the provider.
func callbackOAuth(router *gin.Engine, flow oauthFlow, state string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, flow.callback+"?state="+url.QueryEscape(state), nil)
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func stateAccepted(recorder *httptest.ResponseRecorder) bool {
	return recorder.Code == http.StatusFound &&
		strings.Contains(recorder.Header().Get("Location"), "error=authorization_code_missing")
}

func stateRefused(recorder *httptest.ResponseRecorder) bool {
	return recorder.Code == http.StatusFound &&
		strings.Contains(recorder.Header().Get("Location"), "error=Invalid+state")
}

func assertSocialRetryable(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
		t.Fatalf("status=%d retry-after=%q body=%s, want a retryable 503",
			recorder.Code, recorder.Header().Get("Retry-After"), recorder.Body.String())
	}
	if recorder.Header().Get("Set-Cookie") != "" {
		t.Fatalf("outage changed the browser binding: %q", recorder.Header().Get("Set-Cookie"))
	}
}

func TestSocialLoginFailsClosedDuringOutage(t *testing.T) {
	router := setupSharedOAuthState(t)()
	redistest.Break(t)
	for _, flow := range oauthFlows {
		t.Run(flow.start, func(t *testing.T) {
			assertSocialRetryable(t, startOAuth(router, flow))

			kind, user := FlowLogin, ""
			if strings.HasSuffix(flow.start, "/link") {
				kind, user = FlowLink, testVictimID
			}
			token, state, err := NewOAuthState(testRedirectURI, testAppID, kind, user)
			if err != nil {
				t.Fatal(err)
			}
			cookie := &http.Cookie{Name: oauthStateCookieName, Value: state.Nonce}
			assertSocialRetryable(t, callbackOAuth(router, flow, token, cookie))

			// An invalid state is still reported as invalid, not as an outage.
			if recorder := callbackOAuth(router, flow, token+"x", cookie); !stateRefused(recorder) {
				t.Fatalf("invalid state: status=%d location=%q", recorder.Code, recorder.Header().Get("Location"))
			}
		})
	}
}

func TestSocialLoginSurvivesOutageAndStaysSingleUseAcrossInstances(t *testing.T) {
	redistest.Connect(t)
	newInstance := setupSharedOAuthState(t)
	instanceA, instanceB := newInstance(), newInstance()
	for _, flow := range oauthFlows {
		t.Run(flow.start, func(t *testing.T) {
			state, cookie := startedState(t, startOAuth(instanceA, flow))

			recoverRedis := redistest.Break(t)
			assertSocialRetryable(t, callbackOAuth(instanceB, flow, state, cookie))
			recoverRedis()

			if recorder := callbackOAuth(instanceB, flow, state, cookie); !stateAccepted(recorder) {
				t.Fatalf("after recovery: status=%d location=%q", recorder.Code, recorder.Header().Get("Location"))
			}
			if recorder := callbackOAuth(instanceA, flow, state, cookie); !stateRefused(recorder) {
				t.Fatalf("replay on the first instance: status=%d location=%q", recorder.Code, recorder.Header().Get("Location"))
			}
		})
	}
}

func TestSocialStateIsRedeemedOnceByRacingInstances(t *testing.T) {
	redistest.Connect(t)
	newInstance := setupSharedOAuthState(t)
	instances := []*gin.Engine{newInstance(), newInstance()}
	state, cookie := startedState(t, startOAuth(instances[0], oauthFlows[0]))
	var accepted atomic.Int32
	var wait sync.WaitGroup
	for i := 0; i < 20; i++ {
		wait.Add(1)
		go func(router *gin.Engine) {
			defer wait.Done()
			if stateAccepted(callbackOAuth(router, oauthFlows[0], state, cookie)) {
				accepted.Add(1)
			}
		}(instances[i%2])
	}
	wait.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("state accepted %d times, want 1", accepted.Load())
	}
}
