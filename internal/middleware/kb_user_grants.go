package middleware

import (
	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/gin-gonic/gin"
)

// KBUserGrantProvider attaches the intra-tenant KB grant lookup to every
// authenticated request so access.ResolveKB, KBPermissions and service-layer
// read checks share the same authorization source.
func KBUserGrantProvider(lookup access.KBUserGrantLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		if lookup != nil {
			c.Request = c.Request.WithContext(access.WithKBUserGrantLookup(c.Request.Context(), lookup))
		}
		c.Next()
	}
}
