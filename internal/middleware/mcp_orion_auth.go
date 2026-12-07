package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

const (
	// mcpNoVisibleKnowledgeBaseID is a sentinel written into the request-local
	// endpoint when a user has no reachable knowledge base. The endpoint scope
	// treats an empty list as "the whole workspace", so an empty result must
	// never be passed through as-is.
	mcpNoVisibleKnowledgeBaseID = "__mcp_no_visible_knowledge_base__"
)

// MCPOrionAuth authenticates the shared MCP surface at /mcp.
//
// The caller presents their own Orion API key: in an explicit Orion header
// (NS-SK / NS-APIKEY / X-Orion-Api-Key) or as an Authorization bearer token.
// The credential is validated by /orion/v1/iam/me, the local account is
// provisioned on first sight through the same synchronization the Orion jump
// login uses, and the request runs as that user: a real caller identity, the
// caller's tenant role, and the KB grant lookup attached so access.ResolveKB
// applies per-user authorization.
//
// The workspace is not part of the URL: the identity response already carries
// the Orion organisation, which is this deployment's tenant id, and a person
// belongs to exactly one workspace. Deriving it from the credential removes
// a path segment that could neither grant nor withhold anything.
//
// The endpoint row is only a configuration carrier. A per-request copy carries
// the user-specific knowledge-base scope and subject, which is what the
// existing mcpserver package already reads from the request context.
func MCPOrionAuth(
	users interfaces.UserService,
	members interfaces.TenantMemberService,
	tenants interfaces.TenantService,
	endpoints interfaces.MCPEndpointService,
	kbService interfaces.KnowledgeBaseService,
	grants interfaces.KBUserGrantService,
	cfg *config.Config,
) gin.HandlerFunc {
	return MCPOrionAuthWithResolver(
		NewOrionIdentityResolver(users),
		members, tenants, endpoints, kbService, grants, cfg,
	)
}

// MCPOrionAuthWithResolver is MCPOrionAuth with a caller-supplied identity
// resolver, letting the router share one NS-SK cache across authenticated
// surfaces.
func MCPOrionAuthWithResolver(
	resolver *OrionIdentityResolver,
	members interfaces.TenantMemberService,
	tenants interfaces.TenantService,
	endpoints interfaces.MCPEndpointService,
	kbService interfaces.KnowledgeBaseService,
	grants interfaces.KBUserGrantService,
	cfg *config.Config,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if resolver == nil || resolver.users == nil || members == nil || tenants == nil || endpoints == nil || kbService == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "shared MCP authentication unavailable"})
			c.Abort()
			return
		}

		sk := orionSKFromRequest(c)
		if sk == "" {
			writeOrionAuthError(c, service.ErrOrionCredentialInvalid, "weknora-mcp")
			return
		}

		user, err := resolver.Resolve(ctx, sk)
		if err != nil {
			writeOrionAuthError(c, err, "weknora-mcp")
			return
		}
		if user == nil || !user.IsActive {
			writeOrionAuthError(c, service.ErrOrionCredentialInvalid, "weknora-mcp")
			return
		}
		// Orion's organisation id is this deployment's tenant id, so the
		// credential itself decides the workspace.
		tenantID := user.TenantID
		if tenantID == 0 {
			c.JSON(http.StatusForbidden, gin.H{"error": "workspace unavailable"})
			c.Abort()
			return
		}

		tenant, err := tenants.GetTenantByID(ctx, tenantID)
		if err != nil || tenant == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "workspace unavailable"})
			c.Abort()
			return
		}
		if strings.EqualFold(tenant.Status, "inactive") || strings.EqualFold(tenant.Status, "disabled") {
			c.JSON(http.StatusForbidden, gin.H{"error": "workspace inactive"})
			c.Abort()
			return
		}

		role, ok := resolveTenantRole(ctx, members, user, tenantID, false, cfg)
		if !ok {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden: not a member of this workspace"})
			c.Abort()
			return
		}

		ep, err := endpoints.GetShared(ctx, tenantID)
		if err != nil || ep == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "shared MCP is not enabled for this workspace"})
			c.Abort()
			return
		}

		visible, err := mcpVisibleKnowledgeBaseIDs(ctx, kbService, grants, user, role, ep)
		if err != nil {
			logger.Warnf(ctx, "[mcp-orion] failed to resolve knowledge bases for user %s: %v", user.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve knowledge base access"})
			c.Abort()
			return
		}

		ep2 := *ep
		ep2.CallerSubject = ep.ID + ":" + user.ID
		ep2.KnowledgeBaseIDs = visible

		// The grant lookup must be on the request context before the MCP
		// server runs so access.ResolveKB enforces the same per-user rule the
		// HTTP API uses.
		ctx = access.WithKBUserGrantLookup(ctx, grants)
		c.Request = c.Request.WithContext(ctx)

		applyAuthSession(c, authSession{
			User: user,
			// Keep the MCP-endpoint principal kind: ask sessions and sandbox
			// allocation already treat it as a shared machine surface. The
			// caller identity lives on types.Caller, which is what KB access
			// checks read.
			Principal:   types.MCPEndpointPrincipal(tenantID, ep2.AccessSubject()),
			TenantID:    tenantID,
			Tenant:      tenant,
			Role:        role,
			SystemAdmin: user.IsSystemAdmin,
			Extra:       map[types.ContextKey]any{types.MCPEndpointContextKey: &ep2},
			AuthSource:  types.AuthSourceMCPEndpoint,
		})
		c.Next()
	}
}

// mcpVisibleKnowledgeBaseIDs mirrors the HTTP knowledge-base list rule:
// administrators reach the whole workspace (or the endpoint's pinned cap),
// everyone else reaches knowledge bases they created themselves plus the
// explicit per-user grants. Under the public KB grant policy, grant-less
// knowledge bases are visible to every active member as viewers. The result
// is always narrowed by the endpoint's own cap.
func mcpVisibleKnowledgeBaseIDs(
	ctx context.Context,
	kbService interfaces.KnowledgeBaseService,
	grants interfaces.KBUserGrantService,
	user *types.User,
	role types.TenantRole,
	ep *types.MCPEndpoint,
) (types.StringArray, error) {
	if role.HasPermission(types.TenantRoleAdmin) {
		if ep.RestrictsKnowledgeBases() {
			return types.StringArray(append([]string(nil), ep.KnowledgeBaseIDs...)), nil
		}
		// An empty allow-list means "every knowledge base in the workspace".
		return nil, nil
	}

	kbs, err := kbService.ListKnowledgeBasesByTenantID(ctx, ep.TenantID)
	if err != nil {
		return nil, err
	}
	granted := map[string]types.KBUserRole{}
	if grants != nil {
		granted, err = grants.VisibleKnowledgeBaseIDs(ctx, user.ID, ep.TenantID)
		if err != nil {
			return nil, err
		}
	}

	visible := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		if kb == nil {
			continue
		}
		if _, ok := granted[kb.ID]; ok {
			visible = append(visible, kb.ID)
			continue
		}
		// access.localKBPermission only honours creator ownership at
		// Contributor or above, so mirror that here instead of listing a KB
		// the tool call would then refuse.
		if kb.CreatorID != "" && kb.CreatorID == user.ID &&
			role.HasPermission(types.TenantRoleContributor) {
			visible = append(visible, kb.ID)
		}
	}

	if ep.RestrictsKnowledgeBases() {
		allowed := make(map[string]struct{}, len(ep.KnowledgeBaseIDs))
		for _, id := range ep.KnowledgeBaseIDs {
			allowed[id] = struct{}{}
		}
		filtered := visible[:0]
		for _, id := range visible {
			if _, ok := allowed[id]; ok {
				filtered = append(filtered, id)
			}
		}
		visible = filtered
	}

	if len(visible) == 0 {
		return types.StringArray{mcpNoVisibleKnowledgeBaseID}, nil
	}
	return types.StringArray(visible), nil
}
