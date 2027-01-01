package admin

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	goredis "github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func setupAdminSSOIntegration(t *testing.T) (*gorm.DB, *GUIHandler, *models.Organization, *models.OrganizationSSOProvider) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping admin SSO PostgreSQL integration test")
	}
	redisAddr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if redisAddr == "" {
		t.Skip("REDIS_ADDR is not set; skipping admin SSO Redis integration test")
	}
	client := goredis.NewClient(&goredis.Options{
		Addr:     redisAddr,
		Password: os.Getenv("REDIS_PASSWORD"),
	})
	pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		t.Skipf("Redis is not reachable at %s: %v", redisAddr, err)
	}
	previousRedis := redis.Rdb
	redis.Rdb = client
	t.Cleanup(func() {
		_ = client.Close()
		redis.Rdb = previousRedis
	})

	ctx := context.Background()
	conn, dbName, adminConn, dsn := newMembershipTestDB(t, ctx)
	t.Cleanup(func() {
		_ = conn.Close(ctx)
		_, _ = adminConn.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
		_ = adminConn.Close(ctx)
	})
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&models.AdminAccount{},
		&models.Organization{},
		&models.AdminOrgMembership{},
		&models.OrganizationDomain{},
		&models.OrganizationSSOProvider{},
		&models.OrganizationSSOBranding{},
		&models.AdminExternalIdentity{},
	); err != nil {
		t.Fatal(err)
	}
	org := &models.Organization{ID: uuid.New(), Name: "Acme SSO"}
	if err := db.Create(org).Error; err != nil {
		t.Fatal(err)
	}
	provider := &models.OrganizationSSOProvider{
		ID:             uuid.New(),
		OrganizationID: org.ID,
		Kind:           orgsso.KindOIDC,
		Name:           "Corp IdP",
		Enabled:        true,
	}
	if err := db.Create(provider).Error; err != nil {
		t.Fatal(err)
	}
	accountRepo := NewAccountRepository(db)
	accountService := NewAccountService(accountRepo, nil)
	orgSSOService := orgsso.NewService(orgsso.NewGormStore(db), nil)
	handler := &GUIHandler{
		AccountService: accountService,
		Repo:           NewRepository(db),
		SSOService:     orgSSOService,
		AdminSSOLogin:  &orgsso.AdminLoginService{Config: orgSSOService},
	}
	return db, handler, org, provider
}

func createAdminSSOAccount(t *testing.T, db *gorm.DB, orgID uuid.UUID, username string) (*models.AdminAccount, string) {
	t.Helper()
	password := "break-glass-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	account, err := NewRepository(db).CreateOrgAdminAccount(
		username, username+"@example.com", string(hash), orgID, orgRoleOwner,
	)
	if err != nil {
		t.Fatal(err)
	}
	return account, password
}

func adminSSOIdentity(
	provider *models.OrganizationSSOProvider,
	adminID string,
	subject string,
	email string,
	purpose string,
	redirect string,
) *orgsso.AdminIdentity {
	return &orgsso.AdminIdentity{
		ProviderID:     provider.ID,
		OrganizationID: provider.OrganizationID,
		ProviderName:   provider.Name,
		Subject:        subject,
		Email:          email,
		Purpose:        purpose,
		AdminID:        adminID,
		RedirectTo:     redirect,
	}
}

func adminSSORequestContext(
	method string,
	target string,
	adminID string,
	params gin.Params,
	form url.Values,
) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	c.Request = httptest.NewRequest(method, target, body)
	if form != nil {
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	c.Params = params
	if adminID != "" {
		c.Set(web.GUIAdminIDKey, adminID)
	}
	return c, recorder
}

func adminSessionFromRecorder(recorder *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == web.AdminSessionCookie {
			return cookie
		}
	}
	return nil
}

func TestAdminSSOLinkAndLoginLifecycle(t *testing.T) {
	db, handler, org, provider := setupAdminSSOIntegration(t)
	account, password := createAdminSSOAccount(t, db, org.ID, "sso-lifecycle")
	link := func(subject string) *httptest.ResponseRecorder {
		c, recorder := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
		handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLink,
			adminSSOIdentity(provider, account.ID.String(), subject, "alice@example.com", orgsso.AdminSSOPurposeLink, ""), nil)
		c.Writer.WriteHeaderNow()
		return recorder
	}

	recorder := link("subject-1")
	if adminSSOTarget(recorder) != "/gui/my-account?sso_link=linked" {
		t.Fatalf("link callback: status=%d location=%q", recorder.Code, adminSSOTarget(recorder))
	}
	created, err := handler.Repo.GetAdminExternalIdentityByProviderSubject(provider.ID, "subject-1")
	if err != nil || created == nil || !created.Enabled || created.AdminID != account.ID {
		t.Fatalf("created link=(%+v,%v)", created, err)
	}

	// A second subject for the same provider/admin is a unique conflict. A duplicate link
	// callback never rewrites the existing link.
	recorder = link("subject-2")
	if adminSSOTarget(recorder) != "/gui/my-account?sso_error=1" {
		t.Fatalf("duplicate link callback: status=%d location=%q", recorder.Code, adminSSOTarget(recorder))
	}
	var linkCount int64
	db.Model(&models.AdminExternalIdentity{}).Where("admin_id = ?", account.ID).Count(&linkCount)
	if linkCount != 1 {
		t.Fatalf("link count=%d, want 1", linkCount)
	}

	// Local password login remains a break-glass path for the linked admin.
	c, localLogin := adminSSORequestContext(http.MethodPost, "/gui/login", "", nil, url.Values{
		"username": {account.Username},
		"password": {password},
	})
	handler.LoginSubmit(c)
	c.Writer.WriteHeaderNow()
	if localLogin.Code != http.StatusFound || adminSessionFromRecorder(localLogin) == nil {
		t.Fatalf("local login: status=%d location=%q", localLogin.Code, adminSSOTarget(localLogin))
	}
	if localSession := adminSessionFromRecorder(localLogin); localSession != nil {
		if marker, err := redis.GetAdminStepUp(localSession.Value); err != nil || marker != account.ID.String() {
			t.Fatalf("local password login step-up marker=(%q,%v), want %s", marker, err, account.ID)
		}
	}

	// SSO resolves by immutable subject; a changed IdP email does not break or rewrite it.
	c, ssoLogin := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-1", "changed@example.com", orgsso.AdminSSOPurposeLogin, "/gui/applications"), nil)
	c.Writer.WriteHeaderNow()
	if adminSSOTarget(ssoLogin) != "/gui/applications" {
		t.Fatalf("SSO login: status=%d location=%q", ssoLogin.Code, adminSSOTarget(ssoLogin))
	}
	sessionCookie := adminSessionFromRecorder(ssoLogin)
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("SSO login did not set the normal admin session cookie")
	}
	if storedAdmin, err := redis.GetAdminSession(sessionCookie.Value); err != nil || storedAdmin != account.ID.String() {
		t.Fatalf("admin session=(%q,%v), want %s", storedAdmin, err, account.ID)
	}
	if marker, err := redis.GetAdminStepUp(sessionCookie.Value); err != nil || marker != "" {
		t.Fatalf("SSO login must not issue a step-up marker: (%q,%v)", marker, err)
	}

	// An unlinked subject gets the generic login failure and is never auto-created or
	// auto-linked, even when its email matches an existing admin.
	var adminsBefore, linksBefore int64
	db.Model(&models.AdminAccount{}).Count(&adminsBefore)
	db.Model(&models.AdminExternalIdentity{}).Count(&linksBefore)
	c, unknownLogin := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "unlinked-subject", account.Email, orgsso.AdminSSOPurposeLogin, ""), nil)
	c.Writer.WriteHeaderNow()
	if unknownLogin.Code != http.StatusFound || adminSSOTarget(unknownLogin) != "/gui/login?sso_error=1" {
		t.Fatalf("unknown subject: status=%d location=%q", unknownLogin.Code, adminSSOTarget(unknownLogin))
	}
	if adminSessionFromRecorder(unknownLogin) != nil {
		t.Fatal("unknown subject received an admin session")
	}
	var adminsAfter, linksAfter int64
	db.Model(&models.AdminAccount{}).Count(&adminsAfter)
	db.Model(&models.AdminExternalIdentity{}).Count(&linksAfter)
	if adminsAfter != adminsBefore || linksAfter != linksBefore {
		t.Fatalf("unknown subject created rows: admins %d->%d links %d->%d", adminsBefore, adminsAfter, linksBefore, linksAfter)
	}

	// Disabling the link denies login generically.
	c, disable := adminSSORequestContext(http.MethodPost, "/gui/my-account/sso/links/"+created.ID.String()+"/toggle",
		account.ID.String(), gin.Params{{Key: "id", Value: created.ID.String()}}, nil)
	handler.AdminSSOLinkToggle(c)
	c.Writer.WriteHeaderNow()
	if disable.Code != http.StatusFound || adminSSOTarget(disable) != "/gui/my-account?sso_link=updated" {
		t.Fatalf("disable link: status=%d location=%q", disable.Code, adminSSOTarget(disable))
	}
	c, disabledLogin := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-1", "", orgsso.AdminSSOPurposeLogin, ""), nil)
	c.Writer.WriteHeaderNow()
	if disabledLogin.Code != http.StatusFound || adminSSOTarget(disabledLogin) != "/gui/login?sso_error=1" {
		t.Fatalf("disabled link login: status=%d location=%q", disabledLogin.Code, adminSSOTarget(disabledLogin))
	}
	if adminSessionFromRecorder(disabledLogin) != nil {
		t.Fatal("disabled link received an admin session")
	}
	c, enable := adminSSORequestContext(http.MethodPost, "/gui/my-account/sso/links/"+created.ID.String()+"/toggle",
		account.ID.String(), gin.Params{{Key: "id", Value: created.ID.String()}}, nil)
	handler.AdminSSOLinkToggle(c)
	c.Writer.WriteHeaderNow()
	if enable.Code != http.StatusFound {
		t.Fatalf("enable link status=%d", enable.Code)
	}

	// Losing the organisation membership denies both SSO login and new link starts.
	if err := db.Where("admin_id = ? AND organization_id = ?", account.ID, org.ID).
		Delete(&models.AdminOrgMembership{}).Error; err != nil {
		t.Fatal(err)
	}
	c, membershipLogin := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-1", "", orgsso.AdminSSOPurposeLogin, ""), nil)
	c.Writer.WriteHeaderNow()
	if membershipLogin.Code != http.StatusFound || adminSSOTarget(membershipLogin) != "/gui/login?sso_error=1" {
		t.Fatalf("membership-lost login: status=%d location=%q", membershipLogin.Code, adminSSOTarget(membershipLogin))
	}
	if adminSessionFromRecorder(membershipLogin) != nil {
		t.Fatal("membership-lost account received an admin session")
	}
	c, startLink := adminSSORequestContext(http.MethodPost, "/gui/my-account/sso/link", account.ID.String(), nil,
		url.Values{"provider_id": {provider.ID.String()}})
	handler.AdminSSOLinkStart(c)
	c.Writer.WriteHeaderNow()
	if startLink.Code != http.StatusFound || adminSSOTarget(startLink) != "/gui/my-account?sso_error=1" {
		t.Fatalf("membership-lost link start: status=%d location=%q", startLink.Code, adminSSOTarget(startLink))
	}
	if err := db.Create(&models.AdminOrgMembership{
		AdminID: account.ID, OrganizationID: org.ID, Role: orgRoleOwner,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// Unlink removes the explicit link; subsequent SSO login stays generic.
	c, unlink := adminSSORequestContext(http.MethodPost, "/gui/my-account/sso/links/"+created.ID.String()+"/delete",
		account.ID.String(), gin.Params{{Key: "id", Value: created.ID.String()}}, nil)
	handler.AdminSSOLinkDelete(c)
	c.Writer.WriteHeaderNow()
	if unlink.Code != http.StatusFound || adminSSOTarget(unlink) != "/gui/my-account?sso_link=unlinked" {
		t.Fatalf("unlink: status=%d location=%q", unlink.Code, adminSSOTarget(unlink))
	}
	if remaining, err := handler.Repo.GetAdminExternalIdentityByProviderSubject(provider.ID, "subject-1"); err != nil || remaining != nil {
		t.Fatalf("link after unlink=(%+v,%v)", remaining, err)
	}
	c, unlinkedLogin := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-1", "", orgsso.AdminSSOPurposeLogin, ""), nil)
	c.Writer.WriteHeaderNow()
	if unlinkedLogin.Code != http.StatusFound || adminSSOTarget(unlinkedLogin) != "/gui/login?sso_error=1" ||
		adminSessionFromRecorder(unlinkedLogin) != nil {
		t.Fatalf("unlinked login: status=%d location=%q session=%v", unlinkedLogin.Code,
			adminSSOTarget(unlinkedLogin), adminSessionFromRecorder(unlinkedLogin))
	}
}

func TestAdminSSOLoginRequiresLocal2FAAndCompletes(t *testing.T) {
	db, handler, org, provider := setupAdminSSOIntegration(t)
	account, password := createAdminSSOAccount(t, db, org.ID, "sso-twofa")
	secret := "JBSWY3DPEHPK3PXP"
	if err := db.Model(account).Updates(map[string]interface{}{
		"two_fa_enabled": true,
		"two_fa_method":  "totp",
		"two_fa_secret":  secret,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// Local password login remains the break-glass path and still stops at local 2FA.
	c, localLogin := adminSSORequestContext(http.MethodPost, "/gui/login", "", nil, url.Values{
		"username": {account.Username},
		"password": {password},
	})
	handler.LoginSubmit(c)
	c.Writer.WriteHeaderNow()
	if localLogin.Code != http.StatusFound || !strings.HasPrefix(adminSSOTarget(localLogin), "/gui/2fa-verify?") ||
		adminSessionFromRecorder(localLogin) != nil {
		t.Fatalf("local 2FA break-glass login: status=%d location=%q session=%v", localLogin.Code,
			adminSSOTarget(localLogin), adminSessionFromRecorder(localLogin))
	}

	c, linkRecorder := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLink,
		adminSSOIdentity(provider, account.ID.String(), "subject-2fa", "alice@example.com", orgsso.AdminSSOPurposeLink, ""), nil)
	c.Writer.WriteHeaderNow()
	if adminSSOTarget(linkRecorder) != "/gui/my-account?sso_link=linked" {
		t.Fatalf("link location=%q", adminSSOTarget(linkRecorder))
	}
	c, callback := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-2fa", "alice@example.com", orgsso.AdminSSOPurposeLogin, "/gui/applications"), nil)
	c.Writer.WriteHeaderNow()
	if callback.Code != http.StatusFound {
		t.Fatalf("callback status=%d", callback.Code)
	}
	if adminSessionFromRecorder(callback) != nil {
		t.Fatal("2FA-enabled admin received a full session before local 2FA")
	}
	location, err := url.Parse(adminSSOTarget(callback))
	if err != nil {
		t.Fatal(err)
	}
	if location.Path != "/gui/2fa-verify" {
		t.Fatalf("2FA redirect path=%q, want /gui/2fa-verify", location.Path)
	}
	tempToken := location.Query().Get("token")
	if tempToken == "" || location.Query().Get("method") != "totp" {
		t.Fatalf("2FA redirect query=%v", location.Query())
	}
	if origin, err := redis.GetAdmin2FALoginOrigin(tempToken); err != nil || origin != provider.ID.String() {
		t.Fatalf("2FA SSO origin=(%q,%v), want %s", origin, err, provider.ID)
	}

	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, verified := adminSSORequestContext(http.MethodPost, "/gui/2fa-verify", "", nil, url.Values{
		"temp_token": {tempToken},
		"method":     {"totp"},
		"code":       {code},
		"redirect":   {"/gui/applications"},
	})
	handler.TwoFAVerifySubmit(c)
	c.Writer.WriteHeaderNow()
	if verified.Code != http.StatusFound || adminSSOTarget(verified) != "/gui/applications" {
		t.Fatalf("2FA verify: status=%d location=%q", verified.Code, adminSSOTarget(verified))
	}
	sessionCookie := adminSessionFromRecorder(verified)
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("local 2FA completion did not set the admin session cookie")
	}
	if storedAdmin, err := redis.GetAdminSession(sessionCookie.Value); err != nil || storedAdmin != account.ID.String() {
		t.Fatalf("post-2FA admin session=(%q,%v), want %s", storedAdmin, err, account.ID)
	}
	if marker, err := redis.GetAdminStepUp(sessionCookie.Value); err != nil || marker != "" {
		t.Fatalf("SSO 2FA login must not issue a step-up marker: (%q,%v)", marker, err)
	}
	if origin, err := redis.GetAdmin2FALoginOrigin(tempToken); err != nil || origin != "" {
		t.Fatalf("2FA SSO origin after completion=(%q,%v), want empty", origin, err)
	}
}

func TestAdminSSOLoginRejectsDisabledAndRemovedProvider(t *testing.T) {
	db, handler, org, provider := setupAdminSSOIntegration(t)
	account, _ := createAdminSSOAccount(t, db, org.ID, "sso-provider")
	c, recorder := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLink,
		adminSSOIdentity(provider, account.ID.String(), "subject-provider", "", orgsso.AdminSSOPurposeLink, ""), nil)
	c.Writer.WriteHeaderNow()
	if adminSSOTarget(recorder) != "/gui/my-account?sso_link=linked" {
		t.Fatalf("link location=%q", adminSSOTarget(recorder))
	}

	if err := db.Model(provider).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	c, disabled := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-provider", "", orgsso.AdminSSOPurposeLogin, ""), nil)
	c.Writer.WriteHeaderNow()
	if adminSSOTarget(disabled) != "/gui/login?sso_error=1" || adminSessionFromRecorder(disabled) != nil {
		t.Fatalf("disabled provider: location=%q session=%v", adminSSOTarget(disabled), adminSessionFromRecorder(disabled))
	}

	if err := db.Model(provider).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(provider).Error; err != nil {
		t.Fatal(err)
	}
	c, removed := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLogin,
		adminSSOIdentity(provider, "", "subject-provider", "", orgsso.AdminSSOPurposeLogin, ""), nil)
	c.Writer.WriteHeaderNow()
	if adminSSOTarget(removed) != "/gui/login?sso_error=1" || adminSessionFromRecorder(removed) != nil {
		t.Fatalf("removed provider: location=%q session=%v", adminSSOTarget(removed), adminSessionFromRecorder(removed))
	}
}

var adminSSOContinuePattern = regexp.MustCompile(`http-equiv="refresh" content="0;url=([^"]+)"`)

// adminSSOTarget returns where the browser goes next: a redirect or a same-site continue page.
func adminSSOTarget(recorder *httptest.ResponseRecorder) string {
	if match := adminSSOContinuePattern.FindStringSubmatch(recorder.Body.String()); len(match) == 2 {
		return html.UnescapeString(match[1])
	}
	return recorder.Header().Get("Location")
}
