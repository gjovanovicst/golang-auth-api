package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/pquerna/otp/totp"
)

func adminStepUpTestRouter(t *testing.T, handler *GUIHandler, account *models.AdminAccount, sessionID string) *gin.Engine {
	t.Helper()
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.HTMLRender = renderer
	router.Use(func(c *gin.Context) {
		c.Set(web.GUIAdminIDKey, account.ID.String())
		c.Set(web.GUIAdminUsernameKey, account.Username)
		c.Set(web.GUISessionIDKey, sessionID)
		c.Set(web.CSRFTokenKey, "csrf-token")
		c.Next()
	})
	router.GET("/gui/step-up", handler.AdminStepUpPage)
	router.POST("/gui/step-up", handler.AdminStepUpStart)
	router.GET("/gui/step-up/2fa", handler.AdminStepUp2FAPage)
	router.POST("/gui/step-up/2fa", handler.AdminStepUp2FASubmit)
	router.GET("/gui/logout", handler.Logout)
	return router
}

func TestAdminStepUpPasswordFlowAndLogout(t *testing.T) {
	db, handler, org, _ := setupAdminSSOIntegration(t)
	account, password := createAdminSSOAccount(t, db, org.ID, "step-up-password")
	sessionID, err := handler.AccountService.CreateSession(account.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = redis.DeleteAdminStepUp(sessionID)
		_ = redis.DeleteAdminSession(sessionID)
	})
	router := adminStepUpTestRouter(t, handler, account, sessionID)

	pageRecorder := httptest.NewRecorder()
	router.ServeHTTP(pageRecorder, httptest.NewRequest(http.MethodGet,
		"/gui/step-up?return="+url.QueryEscape("/gui/admins?page=2"), nil))
	if pageRecorder.Code != http.StatusOK || !strings.Contains(pageRecorder.Body.String(), `name="password"`) ||
		!strings.Contains(pageRecorder.Body.String(), `value="/gui/admins?page=2"`) {
		t.Fatalf("step-up page: status=%d body=%s", pageRecorder.Code, pageRecorder.Body.String())
	}

	post := func(values url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/gui/step-up", strings.NewReader(values.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	wrong := post(url.Values{"password": {"wrong-password"}, "return": {"/gui/admins?page=2"}})
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status=%d body=%s", wrong.Code, wrong.Body.String())
	}
	if marker, err := redis.GetAdminStepUp(sessionID); err != nil || marker != "" {
		t.Fatalf("wrong password marker=(%q,%v)", marker, err)
	}

	correct := post(url.Values{"password": {password}, "return": {"/gui/admins?page=2"}})
	if correct.Code != http.StatusFound || correct.Header().Get("Location") != "/gui/admins?page=2" {
		t.Fatalf("correct password: status=%d location=%q", correct.Code, correct.Header().Get("Location"))
	}
	if marker, err := redis.GetAdminStepUp(sessionID); err != nil || marker != account.ID.String() {
		t.Fatalf("step-up marker=(%q,%v), want %s", marker, err, account.ID)
	}
	ttl, err := redis.Rdb.TTL(context.Background(), "admin:step_up:"+sessionID).Result()
	if err != nil || ttl <= 0 || ttl > adminStepUpTTL {
		t.Fatalf("step-up marker TTL=(%v,%v), want (0, %v]", ttl, err, adminStepUpTTL)
	}

	logoutRequest := httptest.NewRequest(http.MethodGet, "/gui/logout", nil)
	logoutRequest.AddCookie(&http.Cookie{Name: web.AdminSessionCookie, Value: sessionID})
	logoutRecorder := httptest.NewRecorder()
	router.ServeHTTP(logoutRecorder, logoutRequest)
	if logoutRecorder.Code != http.StatusFound {
		t.Fatalf("logout status=%d", logoutRecorder.Code)
	}
	if marker, err := redis.GetAdminStepUp(sessionID); err != nil || marker != "" {
		t.Fatalf("marker after logout=(%q,%v)", marker, err)
	}
	if stored, err := redis.GetAdminSession(sessionID); err == nil && stored != "" {
		t.Fatalf("admin session after logout=%q", stored)
	}
}

func TestAdminLocalPassword2FALoginIssuesStepUpMarker(t *testing.T) {
	db, handler, org, _ := setupAdminSSOIntegration(t)
	account, password := createAdminSSOAccount(t, db, org.ID, "step-up-local-2fa")
	secret := "JBSWY3DPEHPK3PXP"
	if err := db.Model(account).Updates(map[string]interface{}{
		"two_fa_enabled": true,
		"two_fa_method":  "totp",
		"two_fa_secret":  secret,
	}).Error; err != nil {
		t.Fatal(err)
	}
	c, login := adminSSORequestContext(http.MethodPost, "/gui/login", "", nil, url.Values{
		"username": {account.Username},
		"password": {password},
	})
	handler.LoginSubmit(c)
	c.Writer.WriteHeaderNow()
	if login.Code != http.StatusFound || !strings.HasPrefix(login.Header().Get("Location"), "/gui/2fa-verify?") {
		t.Fatalf("password login: status=%d location=%q", login.Code, login.Header().Get("Location"))
	}
	location, err := url.Parse(login.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	tempToken := location.Query().Get("token")
	if tempToken == "" {
		t.Fatal("password login has no 2FA temp token")
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, verified := adminSSORequestContext(http.MethodPost, "/gui/2fa-verify", "", nil, url.Values{
		"temp_token": {tempToken},
		"method":     {"totp"},
		"code":       {code},
	})
	handler.TwoFAVerifySubmit(c)
	c.Writer.WriteHeaderNow()
	if verified.Code != http.StatusFound {
		t.Fatalf("local 2FA status=%d body=%s", verified.Code, verified.Body.String())
	}
	sessionCookie := adminSessionFromRecorder(verified)
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("local 2FA login did not set an admin session")
	}
	if marker, err := redis.GetAdminStepUp(sessionCookie.Value); err != nil || marker != account.ID.String() {
		t.Fatalf("local 2FA step-up marker=(%q,%v), want %s", marker, err, account.ID)
	}
}

func TestAdminStepUpRequiresEnabled2FA(t *testing.T) {
	db, handler, org, _ := setupAdminSSOIntegration(t)
	account, password := createAdminSSOAccount(t, db, org.ID, "step-up-2fa")
	secret := "JBSWY3DPEHPK3PXP"
	if err := db.Model(account).Updates(map[string]interface{}{
		"two_fa_enabled": true,
		"two_fa_method":  "totp",
		"two_fa_secret":  secret,
	}).Error; err != nil {
		t.Fatal(err)
	}
	sessionID, err := handler.AccountService.CreateSession(account.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = redis.DeleteAdminStepUp(sessionID)
		_ = redis.DeleteAdminSession(sessionID)
	})
	router := adminStepUpTestRouter(t, handler, account, sessionID)

	startRequest := httptest.NewRequest(http.MethodPost, "/gui/step-up",
		strings.NewReader(url.Values{"password": {password}, "return": {"/gui/applications"}}.Encode()))
	startRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	startRecorder := httptest.NewRecorder()
	router.ServeHTTP(startRecorder, startRequest)
	if startRecorder.Code != http.StatusFound {
		t.Fatalf("step-up password status=%d body=%s", startRecorder.Code, startRecorder.Body.String())
	}
	location, err := url.Parse(startRecorder.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if location.Path != "/gui/step-up/2fa" {
		t.Fatalf("2FA redirect=%q", location.Path)
	}
	token := location.Query().Get("token")
	if token == "" {
		t.Fatal("step-up 2FA redirect has no token")
	}
	if marker, err := redis.GetAdminStepUp(sessionID); err != nil || marker != "" {
		t.Fatalf("marker before 2FA=(%q,%v), want empty", marker, err)
	}
	if payload, err := redis.GetAdminStepUpPending(token); err != nil || payload == "" {
		t.Fatalf("pending step-up=(%q,%v)", payload, err)
	}

	pageRecorder := httptest.NewRecorder()
	router.ServeHTTP(pageRecorder, httptest.NewRequest(http.MethodGet, "/gui/step-up/2fa?token="+url.QueryEscape(token), nil))
	if pageRecorder.Code != http.StatusOK || !strings.Contains(pageRecorder.Body.String(), `name="temp_token"`) {
		t.Fatalf("step-up 2FA page: status=%d body=%s", pageRecorder.Code, pageRecorder.Body.String())
	}

	submit := func(code string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/gui/step-up/2fa", strings.NewReader(url.Values{
			"temp_token":   {token},
			"code":         {code},
			"use_recovery": {"false"},
			"return":       {"/gui/applications"},
		}.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	wrongCode, err := totp.GenerateCode(secret, time.Now().Add(-2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if recorder := submit(wrongCode); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong 2FA code status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if marker, err := redis.GetAdminStepUp(sessionID); err != nil || marker != "" {
		t.Fatalf("marker after wrong 2FA=(%q,%v)", marker, err)
	}

	currentCode, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	success := submit(currentCode)
	if success.Code != http.StatusFound || success.Header().Get("Location") != "/gui/applications" {
		t.Fatalf("step-up 2FA success: status=%d location=%q body=%s", success.Code, success.Header().Get("Location"), success.Body.String())
	}
	if marker, err := redis.GetAdminStepUp(sessionID); err != nil || marker != account.ID.String() {
		t.Fatalf("marker after 2FA=(%q,%v), want %s", marker, err, account.ID)
	}
	if payload, err := redis.GetAdminStepUpPending(token); err != nil || payload != "" {
		t.Fatalf("pending after 2FA=(%q,%v), want empty", payload, err)
	}
}
