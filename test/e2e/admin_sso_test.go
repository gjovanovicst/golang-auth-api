//go:build e2e

package e2e

import (
	"encoding/xml"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const adminSessionCookie = "admin_session"

var (
	metaRefreshPattern = regexp.MustCompile(`http-equiv="refresh" content="0;url=([^"]+)"`)
	formTagPattern     = regexp.MustCompile(`<form[^>]*method="(\w+)" action="([^"]+)"`)
	hiddenInputPattern = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	csrfPattern        = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)
)

// ssoBrowser applies the browser rules that decide whether admin SSO works for a real user:
//   - a SameSite=Strict cookie is withheld for the whole redirect chain of a navigation that
//     another site started;
//   - a form may not be redirected to another origin when the page's CSP has form-action 'self';
//   - form posts carry an Origin header.
//
// Secure cookies are sent to the local test server because browsers trust localhost.
type ssoBrowser struct {
	base    *url.URL
	cookies map[string]*http.Cookie
}

type ssoPage struct {
	status int
	url    *url.URL
	body   string
}

func newSSOBrowser(t *testing.T) *ssoBrowser {
	t.Helper()
	base := mustURL(t, strings.TrimRight(env("BASE_URL", "http://localhost:8080"), "/"))
	return &ssoBrowser{base: &base, cookies: map[string]*http.Cookie{}}
}

func originOf(u *url.URL) string { return u.Scheme + "://" + u.Host }

func (b *ssoBrowser) api() string { return originOf(b.base) }

// navigate performs one navigation including redirects. initiator is the origin of the page
// that started it; an empty initiator is an address typed by the user.
func (b *ssoBrowser) navigate(t *testing.T, method, target, initiator string, form url.Values) ssoPage {
	t.Helper()
	current, err := b.base.Parse(target)
	if err != nil {
		t.Fatalf("parse %q: %v", target, err)
	}
	client := &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	guiForm := method == http.MethodPost && initiator == b.api()
	for hop := 0; hop < 10; hop++ {
		request, err := http.NewRequest(method, current.String(), strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatalf("build %s %s: %v", method, current, err)
		}
		if method == http.MethodPost {
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set("Origin", initiator)
		}
		toAPI := originOf(current) == b.api()
		if toAPI {
			crossSite := initiator != "" && initiator != b.api()
			for _, cookie := range b.cookies {
				if strings.HasPrefix(current.Path, cookie.Path) && !(crossSite && cookie.SameSite == http.SameSiteStrictMode) {
					request.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
				}
			}
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("%s %s: %v", method, current, err)
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
		_ = response.Body.Close()
		if err != nil {
			t.Fatalf("read %s: %v", current, err)
		}
		if toAPI {
			for _, cookie := range response.Cookies() {
				if cookie.MaxAge < 0 {
					delete(b.cookies, cookie.Name)
				} else {
					b.cookies[cookie.Name] = cookie
				}
			}
		}
		next := ""
		if location := response.Header.Get("Location"); location != "" {
			next = location
		} else if refresh := metaRefreshPattern.FindStringSubmatch(string(body)); len(refresh) == 2 {
			// The page itself starts this navigation: its own origin is the initiator and no
			// form submission is in progress any more.
			next, initiator, guiForm = html.UnescapeString(refresh[1]), originOf(current), false
		}
		if next == "" {
			return ssoPage{status: response.StatusCode, url: current, body: string(body)}
		}
		target, err := current.Parse(next)
		if err != nil {
			t.Fatalf("parse redirect %q: %v", next, err)
		}
		if guiForm && originOf(target) != b.api() {
			t.Fatalf("form-action 'self' blocks the redirect of a GUI form to %s", originOf(target))
		}
		method, form, current = http.MethodGet, nil, target
	}
	t.Fatalf("too many redirects for %s", target)
	return ssoPage{}
}

func parseIdPPage(t *testing.T, page ssoPage) (string, string, url.Values) {
	t.Helper()
	form := formTagPattern.FindStringSubmatch(page.body)
	if !strings.Contains(page.body, "Fake IdP") || len(form) != 3 {
		t.Fatalf("browser did not reach the IdP: %s %d: %s", page.url, page.status, truncate([]byte(page.body)))
	}
	fields := url.Values{}
	for _, input := range hiddenInputPattern.FindAllStringSubmatch(page.body, -1) {
		fields.Set(input[1], html.UnescapeString(input[2]))
	}
	return form[1], html.UnescapeString(form[2]), fields
}

// submitIdPPage presses "Sign in" on the fake IdP page.
func (b *ssoBrowser) submitIdPPage(t *testing.T, page ssoPage) ssoPage {
	t.Helper()
	method, action, fields := parseIdPPage(t, page)
	if method == http.MethodGet {
		return b.navigate(t, method, action+"?"+fields.Encode(), originOf(page.url), nil)
	}
	return b.navigate(t, method, action, originOf(page.url), fields)
}

func (b *ssoBrowser) localLogin(t *testing.T, account *models.AdminAccount) ssoPage {
	t.Helper()
	return b.navigate(t, http.MethodPost, "/gui/login", b.api(),
		url.Values{"username": {account.Username}, "password": {testPassword}})
}

func (b *ssoBrowser) startSSO(t *testing.T, providerID string) ssoPage {
	t.Helper()
	return b.navigate(t, http.MethodPost, "/gui/sso/login/"+providerID, b.api(), url.Values{"redirect": {"/gui/my-account"}})
}

func (b *ssoBrowser) csrf(t *testing.T) string {
	t.Helper()
	page := b.navigate(t, http.MethodGet, "/gui/my-account", "", nil)
	token := csrfPattern.FindStringSubmatch(page.body)
	if len(token) != 2 {
		t.Fatalf("no CSRF token on %s (%d)", page.url, page.status)
	}
	return html.UnescapeString(token[1])
}

func (b *ssoBrowser) linkProvider(t *testing.T, providerID string) ssoPage {
	t.Helper()
	return b.submitIdPPage(t, b.navigate(t, http.MethodPost, "/gui/my-account/sso/link", b.api(),
		url.Values{"provider_id": {providerID}, "_csrf": {b.csrf(t)}}))
}

func expectSignedIn(t *testing.T, page ssoPage, account *models.AdminAccount, what string) {
	t.Helper()
	if page.status != http.StatusOK || page.url.Path != "/gui/my-account" || !strings.Contains(page.body, account.Username) {
		t.Fatalf("%s: landed on %s with %d, want the signed-in account page", what, page.url, page.status)
	}
}

func expectRefused(t *testing.T, b *ssoBrowser, page ssoPage, what string) {
	t.Helper()
	if page.url.Path != "/gui/login" || page.url.Query().Get("sso_error") == "" {
		t.Fatalf("%s: landed on %s with %d, want a generic SSO error", what, page.url, page.status)
	}
	if _, signedIn := b.cookies[adminSessionCookie]; signedIn {
		t.Fatalf("%s: an admin session was issued", what)
	}
}

func createE2EAdmin(t *testing.T, db *gorm.DB, domain string) *models.AdminAccount {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	name := "e2e-sso-" + uuid.NewString()[:8]
	account := &models.AdminAccount{ID: uuid.New(), Username: name, Email: name + "@" + domain, PasswordHash: string(hash)}
	if err := db.Create(account).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	t.Cleanup(func() { db.Delete(&models.AdminAccount{}, "id = ?", account.ID) })
	// The column defaults to true, which GORM also applies to a zero value on insert.
	if err := db.Model(account).Update("is_super_admin", false).Error; err != nil {
		t.Fatalf("make the admin organisation-scoped: %v", err)
	}
	if err := db.Create(&models.AdminOrgMembership{
		AdminID: account.ID, OrganizationID: uuid.MustParse(defaultOrganizationID), Role: "owner",
	}).Error; err != nil {
		t.Fatalf("create admin membership: %v", err)
	}
	return account
}

func setupAdminSSO(t *testing.T) (*gorm.DB, *fakeOrgIdP, string) {
	t.Helper()
	if os.Getenv("ADMIN_API_KEY") == "" {
		t.Skip("ADMIN_API_KEY is not set")
	}
	waitForReady(t, newClient())
	db := openDatabase(t)
	seedFixtures(t, db)
	verifiedAt := time.Now().UTC()
	row := &models.OrganizationDomain{
		OrganizationID: uuid.MustParse(defaultOrganizationID), Domain: "sso-" + uuid.NewString()[:8] + ".example.test",
		VerificationToken: uuid.NewString(), VerifiedAt: &verifiedAt,
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatalf("create verified domain: %v", err)
	}
	t.Cleanup(func() { db.Delete(row) })
	return db, newFakeOrgIdP(t), row.Domain
}

// createProvider registers the fake IdP through the admin API and returns the provider ID.
func createProvider(t *testing.T, path, domain string, payload map[string]any) string {
	t.Helper()
	payload["name"], payload["enabled"] = "E2E IdP "+uuid.NewString()[:8], true
	payload["allowed_email_domains"] = []string{domain}
	base := "/admin/organizations/" + defaultOrganizationID + "/sso-providers"
	status, body := adminCall(t, http.MethodPost, base+path, payload)
	if status != http.StatusCreated {
		t.Fatalf("create SSO provider: status %d, body %v", status, body)
	}
	if _, leaked := body["client_secret"]; leaked {
		t.Fatal("provider response contains the client secret")
	}
	id := mustString(t, body, "id", "create SSO provider")
	t.Cleanup(func() { adminCall(t, http.MethodDelete, base+"/"+id, nil) })
	return id
}

func createOIDCProvider(t *testing.T, idp *fakeOrgIdP, domain string) string {
	t.Helper()
	return createProvider(t, "", domain, map[string]any{
		"issuer": idp.server.URL, "client_id": fakeOIDCClientID, "client_secret": "e2e-client-secret",
	})
}

func createSAMLProvider(t *testing.T, idp *fakeOrgIdP, domain string) string {
	t.Helper()
	id := createProvider(t, "/saml", domain, map[string]any{"idp_metadata_xml": idp.samlMetadata(t)})
	metadata := newSSOBrowser(t).navigate(t, http.MethodGet, "/auth/sso/saml/metadata/"+id, "", nil)
	var descriptor saml.EntityDescriptor
	if err := xml.Unmarshal([]byte(metadata.body), &descriptor); err != nil {
		t.Fatalf("parse SP metadata (%d): %v", metadata.status, err)
	}
	idp.trustSP(&descriptor)
	return id
}

// TestAdminSSOWithOrganisationOIDC signs an existing admin in to the admin GUI through a
// disposable organisation IdP.
func TestAdminSSOWithOrganisationOIDC(t *testing.T) {
	db, idp, domain := setupAdminSSO(t)
	account := createE2EAdmin(t, db, domain)
	providerID := createOIDCProvider(t, idp, domain)
	idp.signInAs("subject-"+uuid.NewString(), account.Email)

	// Before linking, a matching email is not enough and no admin is created.
	var adminsBefore, adminsAfter int64
	db.Model(&models.AdminAccount{}).Count(&adminsBefore)
	stranger := newSSOBrowser(t)
	expectRefused(t, stranger, stranger.submitIdPPage(t, stranger.startSSO(t, providerID)), "unlinked identity")
	db.Model(&models.AdminAccount{}).Count(&adminsAfter)
	if adminsAfter != adminsBefore {
		t.Fatalf("admin accounts %d -> %d: SSO created an admin", adminsBefore, adminsAfter)
	}

	local := newSSOBrowser(t)
	if page := local.localLogin(t, account); page.status != http.StatusOK || page.url.Path != "/gui/" {
		t.Fatalf("local login landed on %s with %d", page.url, page.status)
	}
	linked := local.linkProvider(t, providerID)
	expectSignedIn(t, linked, account, "link")
	if linked.url.Query().Get("sso_link") != "linked" {
		t.Fatalf("link landed on %s", linked.url)
	}

	browser := newSSOBrowser(t)
	discovery := browser.navigate(t, http.MethodPost, "/gui/sso/login", browser.api(), url.Values{"email": {account.Email}})
	if discovery.status != http.StatusOK || !strings.Contains(discovery.body, providerID) {
		t.Fatalf("discovery status %d does not offer the provider", discovery.status)
	}
	idpPage := browser.startSSO(t, providerID)
	expectSignedIn(t, browser.submitIdPPage(t, idpPage), account, "SSO login")

	// SSO does not count as local re-authentication for sensitive actions.
	var link models.AdminExternalIdentity
	if err := db.First(&link, "admin_id = ?", account.ID).Error; err != nil {
		t.Fatalf("load link: %v", err)
	}
	stepUp := browser.navigate(t, http.MethodPost, "/gui/my-account/sso/links/"+link.ID.String()+"/delete",
		browser.api(), url.Values{"_csrf": {browser.csrf(t)}})
	if stepUp.url.Path != "/gui/step-up" {
		t.Fatalf("sensitive action after SSO landed on %s, want step-up", stepUp.url)
	}

	// The callback is single-use and bound to the browser that started it.
	delete(browser.cookies, adminSessionCookie)
	expectRefused(t, browser, browser.submitIdPPage(t, idpPage), "replayed callback")
	victim := newSSOBrowser(t)
	expectRefused(t, victim, victim.submitIdPPage(t, browser.startSSO(t, providerID)), "callback in another browser")

	idp.useAudience("another-client")
	expectRefused(t, browser, browser.submitIdPPage(t, browser.startSSO(t, providerID)), "wrong audience")
	idp.useAudience("")

	// Local 2FA still applies after the IdP.
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "e2e", AccountName: account.Email})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(account).Updates(map[string]any{
		"two_fa_enabled": true, "two_fa_method": "totp", "two_fa_secret": key.Secret(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	challenge := browser.submitIdPPage(t, browser.startSSO(t, providerID))
	if _, signedIn := browser.cookies[adminSessionCookie]; signedIn || challenge.url.Path != "/gui/2fa-verify" {
		t.Fatalf("SSO with local 2FA landed on %s, session=%v", challenge.url, signedIn)
	}
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	query := challenge.url.Query()
	expectSignedIn(t, browser.navigate(t, http.MethodPost, "/gui/2fa-verify", browser.api(), url.Values{
		"temp_token": {query.Get("token")}, "method": {"totp"}, "code": {code}, "redirect": {query.Get("redirect")},
	}), account, "local 2FA after SSO")

	// A disabled provider stops SSO at once; the local break-glass path keeps working.
	if err := db.Model(&models.OrganizationSSOProvider{}).Where("id = ?", providerID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if page := newSSOBrowser(t).startSSO(t, providerID); page.status != http.StatusBadRequest {
		t.Fatalf("start with a disabled provider: status %d, want 400", page.status)
	}
	if page := newSSOBrowser(t).localLogin(t, account); page.url.Path != "/gui/2fa-verify" {
		t.Fatalf("break-glass login landed on %s, want local 2FA", page.url)
	}
}

// TestAdminSSOWithOrganisationSAML covers the cross-site ACS POST of a SAML IdP.
func TestAdminSSOWithOrganisationSAML(t *testing.T) {
	db, idp, domain := setupAdminSSO(t)
	account := createE2EAdmin(t, db, domain)
	providerID := createSAMLProvider(t, idp, domain)
	idp.signInAs("subject-"+uuid.NewString(), account.Email)

	local := newSSOBrowser(t)
	local.localLogin(t, account)
	expectSignedIn(t, local.linkProvider(t, providerID), account, "link")

	browser := newSSOBrowser(t)
	idpPage := browser.startSSO(t, providerID)
	expectSignedIn(t, browser.submitIdPPage(t, idpPage), account, "SAML login")

	delete(browser.cookies, adminSessionCookie)
	expectRefused(t, browser, browser.submitIdPPage(t, idpPage), "replayed response")

	// A response issued for one login cannot complete another one.
	_, action, captured := parseIdPPage(t, browser.startSSO(t, providerID))
	_, _, current := parseIdPPage(t, browser.startSSO(t, providerID))
	captured.Set("RelayState", current.Get("RelayState"))
	expectRefused(t, browser, browser.navigate(t, http.MethodPost, action, idp.server.URL, captured), "response for another request")
}
