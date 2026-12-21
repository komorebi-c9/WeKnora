package middleware

import (
	"net"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// resolveForwardedClientIP returns the operator's client IP for audit
// attribution.
//
// WeKnora sits behind several proxy hops (cloud LB / NAT, Orion gateway,
// in-pod nginx) whose addresses can change dynamically, so gin's trusted-proxy
// hop skipping cannot identify the original client by fixed CIDRs. The edge is
// expected to put the real client IP first in X-Forwarded-For and every later
// hop appends its own address; therefore the leftmost valid IP is the
// operator. When X-Forwarded-For is absent, fall back to gin's ClientIP so
// direct requests still resolve through X-Real-IP / remote address.
func resolveForwardedClientIP(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	for _, raw := range c.Request.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(raw, ",") {
			if ip := net.ParseIP(strings.TrimSpace(part)); ip != nil {
				return ip.String()
			}
		}
	}
	return c.ClientIP()
}

// countForwardedEntries counts the non-empty comma-separated entries in an
// X-Forwarded-For value, for diagnostic logging only.
func countForwardedEntries(raw string) int {
	count := 0
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) != "" {
			count++
		}
	}
	return count
}

// ClientIPContext resolves the inbound request's client IP and stores it on
// the request context. Downstream audit publishers forward this value when
// reporting to Orion.
func ClientIPContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request != nil {
			rawXFF := strings.Join(c.Request.Header.Values("X-Forwarded-For"), ",")
			xRealIP := c.Request.Header.Get("X-Real-IP")
			resolved := resolveForwardedClientIP(c)
			logger.Infof(c.Request.Context(),
				"[orion-audit][client-ip] remote_addr=%q x_forwarded_for=%q xff_entries=%d x_real_ip=%q resolved=%q",
				secutils.SanitizeForLog(c.Request.RemoteAddr),
				secutils.SanitizeForLog(rawXFF),
				countForwardedEntries(rawXFF),
				secutils.SanitizeForLog(xRealIP),
				secutils.SanitizeForLog(resolved))
			if resolved != "" {
				c.Request = c.Request.WithContext(
					types.WithClientIP(c.Request.Context(), resolved),
				)
			}
		}
		c.Next()
	}
}
