package util

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"
)

// GetClientIP returns the client IP as resolved by Gin's trusted-proxy logic.
// X-Forwarded-For, X-Real-IP and similar headers are honoured only when the direct
// peer is listed in TRUSTED_PROXIES (the default trusts no proxy); never read those
// headers directly here, or any client can spoof its IP for rate limits and IP rules.
func GetClientIP(c *gin.Context) string {
	if ip := strings.TrimSpace(c.ClientIP()); ip != "" {
		return ip
	}

	// Fallback to RemoteAddr when Gin could not resolve a value.
	ip, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return ip
}

// GetUserAgent extracts the User-Agent from the request
func GetUserAgent(c *gin.Context) string {
	userAgent := c.GetHeader("User-Agent")
	if userAgent == "" {
		return "Unknown"
	}
	return userAgent
}

// GetClientInfo returns both IP address and User-Agent
func GetClientInfo(c *gin.Context) (string, string) {
	return GetClientIP(c), GetUserAgent(c)
}
