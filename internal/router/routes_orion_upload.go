package router

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/gin-gonic/gin"
)

// OrionKnowledgeFilePath is the NS-SK-authenticated upload surface. It mirrors
// the existing JWT/API-key route but derives the caller from Orion, so it is
// mounted before the global Auth middleware.
const OrionKnowledgeFilePath = "/api/v1/orion/knowledge-bases/:id/knowledge/file"

// OrionKnowledgeBasesPath is the NS-SK-authenticated knowledge-base list
// surface. It returns the same caller-filtered view as the regular v1 list.
const OrionKnowledgeBasesPath = "/api/v1/orion/knowledge-bases"

// RegisterOrionSKUploadRoutes wires the Orion NS-SK upload API. The shared
// resolver makes an identity resolved here immediately reusable by the other
// NS-SK surfaces, and the regular KB guards keep the same ownership/write
// matrix as the existing upload route.
func RegisterOrionSKUploadRoutes(
	r *gin.Engine,
	params RouterParams,
	resolver *middleware.OrionIdentityResolver,
	g *rbacGuards,
) {
	if r == nil || params.KnowledgeHandler == nil || resolver == nil || g == nil {
		return
	}
	r.Handle(
		http.MethodPost,
		OrionKnowledgeFilePath,
		middleware.OrionSKAuth(
			resolver,
			params.TenantMemberService,
			params.TenantService,
			params.Config,
		),
		middleware.KBUserGrantProvider(params.KBUserGrantService),
		g.OwnedKBOrAdmin(),
		g.KBAccessWrite("id"),
		params.KnowledgeHandler.CreateKnowledgeFromFile,
	)
}

// RegisterOrionSKKnowledgeBaseRoutes wires the read-only Orion NS-SK
// knowledge-base list. It reuses the regular v1 handler so the caller sees the
// same per-user filtered fields (id, name, description, permissions, counts).
func RegisterOrionSKKnowledgeBaseRoutes(
	r *gin.Engine,
	params RouterParams,
	resolver *middleware.OrionIdentityResolver,
	g *rbacGuards,
) {
	if r == nil || params.KBHandler == nil || resolver == nil || g == nil {
		return
	}
	r.Handle(
		http.MethodGet,
		OrionKnowledgeBasesPath,
		middleware.OrionSKAuth(
			resolver,
			params.TenantMemberService,
			params.TenantService,
			params.Config,
		),
		middleware.KBUserGrantProvider(params.KBUserGrantService),
		g.Viewer(),
		params.KBHandler.ListKnowledgeBases,
	)
}
