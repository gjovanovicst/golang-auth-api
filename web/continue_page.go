package web

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// No script, style or form: the page works under the strictest Content-Security-Policy.
var continuePage = template.Must(template.New("continue").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta http-equiv="refresh" content="0;url={{.}}">
<title>Continue</title>
</head>
<body><p><a href="{{.}}">Continue</a></p></body>
</html>
`))

// ContinueTo sends the browser to target from a page of our own instead of a 302. Admin SSO
// needs this in both directions, the admin magic link only in the second:
//   - to the identity provider: the GUI policy form-action 'self' also applies to redirects
//     of a submitted form, so a 302 to another origin is blocked;
//   - back from the identity provider or a webmail site: a SameSite=Strict session cookie is withheld for the
//     whole redirect chain that another site started, so a 302 to a GUI page would show the
//     login page although the session exists.
//
// target must be a local path or an absolute http(s) URL.
func ContinueTo(c *gin.Context, target string) {
	parsed, err := url.Parse(target)
	local := err == nil && parsed.Scheme == "" && parsed.Host == "" &&
		strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "/\\")
	external := err == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http")
	if !local && !external {
		c.String(http.StatusInternalServerError, "The page could not be opened.")
		return
	}
	var page bytes.Buffer
	if err := continuePage.Execute(&page, target); err != nil {
		c.String(http.StatusInternalServerError, "The page could not be opened.")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", page.Bytes())
}
