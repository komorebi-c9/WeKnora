package router

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// RegisterMCPEndpointRoutes registers the management API for workspace MCP
// endpoints. Endpoints are tenant-wide integration surfaces like embed
// channels: reads for every member, mutations for admins, and API keys need
// the manage_channels capability.
func RegisterMCPEndpointRoutes(r *gin.RouterGroup, h *handler.MCPEndpointHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	grp := g.apiKeyGroup(r.Group("/mcp-endpoints"), apiKeyManageChannels(apiKeyFullAccess()))
	grp.GET("", g.Viewer(), h.ListMCPEndpoints)
	grp.GET("/tools", g.Viewer(), h.ListToolCatalog)
	grp.POST("", g.Admin(), h.CreateMCPEndpoint)
	grp.GET("/:endpoint_id", g.Viewer(), h.GetMCPEndpoint)
	grp.PUT("/:endpoint_id", g.Admin(), h.UpdateMCPEndpoint)
	grp.DELETE("/:endpoint_id", g.Admin(), h.DeleteMCPEndpoint)
	grp.POST("/:endpoint_id/rotate-token", g.Admin(), h.RotateMCPEndpointToken)
}

// RegisterMCPServerRoutes mounts the public MCP server surface. Both routes
// carry their own auth and are registered before the global Auth middleware,
// like the embed public routes:
//   - /mcp is the shared surface, authenticated per caller by the caller's own
//     Orion API key (NS-SK header or Authorization bearer). The workspace is
//     derived from the credential, so the URL carries no tenant id;
//   - /mcp/:endpoint_id is the historical endpoint surface, authenticated by
//     that endpoint's mcp_ token.
//
// Both surfaces share one mcpserver.Server; the request context decides which
// endpoint configuration and knowledge-base scope each call sees.
func RegisterMCPServerRoutes(
	r *gin.Engine,
	srv *mcpserver.Server,
	endpointService interfaces.MCPEndpointService,
	tenantService interfaces.TenantService,
	userService interfaces.UserService,
	resolver *middleware.OrionIdentityResolver,
	memberService interfaces.TenantMemberService,
	kbService interfaces.KnowledgeBaseService,
	kbUserGrantService interfaces.KBUserGrantService,
	cfg *config.Config,
) {
	if srv == nil || endpointService == nil {
		return
	}
	if resolver == nil && userService != nil {
		resolver = middleware.NewOrionIdentityResolver(userService)
	}
	h := gin.WrapH(srv.Handler())
	endpointAuth := middleware.MCPEndpointAuth(endpointService, tenantService)
	orionAuth := middleware.MCPOrionAuthWithResolver(
		resolver,
		memberService,
		tenantService,
		endpointService,
		kbService,
		kbUserGrantService,
		cfg,
	)
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		r.Handle(method, handler.MCPSharedEndpointPath, orionAuth, h)
		r.Handle(method, handler.MCPEndpointPath+":endpoint_id", endpointAuth, h)
	}
}
