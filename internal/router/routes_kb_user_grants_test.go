package router

import (
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// The intra-tenant user-grant routes are a management surface: only
// full-access API keys may reach them, so a scoped key cannot rewrite a KB's
// ACL outside its own allow-list.
func TestKBUserGrantRoutesRequireFullAccessAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := &rbacGuards{}
	v1 := gin.New().Group("/api/v1")
	RegisterKnowledgeBaseRoutes(v1, &handler.KnowledgeBaseHandler{}, g)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/knowledge-bases/:id/user-grants"},
		{http.MethodPost, "/api/v1/knowledge-bases/:id/user-grants"},
		{http.MethodPut, "/api/v1/knowledge-bases/:id/user-grants/:grant_id"},
		{http.MethodDelete, "/api/v1/knowledge-bases/:id/user-grants/:grant_id"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			policy := mustLookupAPIKeyPolicy(t, g, tc.method, tc.path)
			if !policy.RequireFullAccess {
				t.Fatalf("policy should require full access, got %#v", policy)
			}
		})
	}
}
