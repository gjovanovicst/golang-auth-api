package web

import (
	"html"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// PageError reports why an admin GUI page cannot be shown. Page navigation gets the message
// inside the normal layout, so the menu stays usable; HTMX fragments and form posts get only
// an alert. base.tmpl swaps the page in although the status is an error.
func PageError(c *gin.Context, status int, message string) {
	fragment := c.GetHeader("HX-Request") == "true" && c.GetHeader("HX-Target") != "page-content"
	if fragment || c.Request.Method != http.MethodGet {
		c.Data(status, "text/html; charset=utf-8",
			[]byte(`<div class="alert alert-danger">`+html.EscapeString(message)+`</div>`))
		return
	}
	activePage, _, _ := strings.Cut(strings.TrimPrefix(c.Request.URL.Path, "/gui/"), "/")
	c.HTML(status, "page_error", TemplateData{
		Theme:         GetTheme(c),
		ActivePage:    activePage,
		AdminUsername: c.GetString(GUIAdminUsernameKey),
		AdminID:       c.GetString(GUIAdminIDKey),
		CSRFToken:     c.GetString(CSRFTokenKey),
		Data:          message,
	})
}
