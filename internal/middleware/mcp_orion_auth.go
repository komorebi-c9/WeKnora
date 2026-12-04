package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/infrastructure/orion"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

const (
	// mcpOrionIdentityCacheTTL bounds how long a resolved NS-SK is trusted
	// before Orion is asked again. Revocation in Orion is therefore delayed
	// by at most this long.
	mcpOrionIdentityCacheTTL = 60 * time.Second
	// mcpOrionIdentityCacheMax bounds the cache so a stream of bad or unique
	// credentials cannot grow memory without limit.
	mcpOrionIdentityCacheMax = 2048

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
	cache := newMCPOrionIdentityCache()
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if users == nil || members == nil || tenants == nil || endpoints == nil || kbService == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "shared MCP authentication unavailable"})
			c.Abort()
			return
		}

		sk := orionSKFromRequest(c)
		if sk == "" {
			writeMCPOrionAuthError(c, service.ErrOrionCredentialInvalid)
			return
		}

		user, err := resolveOrionUserCached(ctx, users, cache, sk)
		if err != nil {
			writeMCPOrionAuthError(c, err)
			return
		}
		if user == nil || !user.IsActive {
			writeMCPOrionAuthError(c, service.ErrOrionCredentialInvalid)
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

// orionSKFromRequest extracts the user's Orion NS-SK. Explicit Orion headers
// are trusted as credentials; a plain Authorization bearer is forwarded only
// when it has the SK shape, so a WeKnora JWT or an endpoint token is never sent
// to Orion.
func orionSKFromRequest(c *gin.Context) string {
	for _, header := range []string{"NS-SK", "NS-APIKEY", "X-Orion-Api-Key"} {
		if value := strings.TrimSpace(c.GetHeader(header)); value != "" {
			return value
		}
	}
	auth := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		value := strings.TrimSpace(auth[7:])
		if orion.APIKeyShape(value) {
			return value
		}
	}
	return ""
}

// writeMCPOrionAuthError maps service sentinels onto the MCP surface's status
// codes. Credentials and upstream details are never echoed.
func writeMCPOrionAuthError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrOrionCredentialInvalid):
		c.Header("WWW-Authenticate", `Bearer realm="weknora-mcp"`)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: invalid Orion credential"})
	case errors.Is(err, service.ErrOrionAccountInactive):
		c.JSON(http.StatusForbidden, gin.H{"error": "Orion account is not active"})
	case errors.Is(err, service.ErrOrionDisabled):
		c.JSON(http.StatusForbidden, gin.H{"error": "shared MCP requires Orion SSO"})
	case errors.Is(err, service.ErrOrionUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Orion identity service unavailable"})
	default:
		logger.Warnf(c.Request.Context(), "[mcp-orion] authentication failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "authentication unavailable"})
	}
	c.Abort()
}

// mcpVisibleKnowledgeBaseIDs mirrors the HTTP knowledge-base list rule:
// administrators reach the whole workspace (or the endpoint's pinned cap),
// everyone else reaches knowledge bases they created themselves plus the
// explicit per-user grants, always narrowed by the endpoint's own cap.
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

// mcpOrionIdentityCache remembers which local user an NS-SK resolved to, so a
// burst of tool calls does not hit Orion once per request. Only the hashed
// credential and the user id are kept; the SK itself is never stored.
type mcpOrionIdentityCache struct {
	mu      sync.Mutex
	entries map[string]mcpOrionIdentityEntry
}

type mcpOrionIdentityEntry struct {
	userID    string
	expiresAt time.Time
}

func newMCPOrionIdentityCache() *mcpOrionIdentityCache {
	return &mcpOrionIdentityCache{entries: make(map[string]mcpOrionIdentityEntry)}
}

func (c *mcpOrionIdentityCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if time.Now().After(entry.expiresAt) {
		delete(c.entries, key)
		return "", false
	}
	return entry.userID, true
}

func (c *mcpOrionIdentityCache) put(key, userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= mcpOrionIdentityCacheMax {
		now := time.Now()
		for k, entry := range c.entries {
			if now.After(entry.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= mcpOrionIdentityCacheMax {
			// Still full: drop an arbitrary entry rather than growing.
			for k := range c.entries {
				delete(c.entries, k)
				break
			}
		}
	}
	c.entries[key] = mcpOrionIdentityEntry{userID: userID, expiresAt: time.Now().Add(mcpOrionIdentityCacheTTL)}
}

func (c *mcpOrionIdentityCache) delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

// resolveOrionUserCached resolves an NS-SK to a local user, reusing the cache
// for the Orion round trip. A cached user that no longer exists locally falls
// back to a fresh Orion lookup, which also re-provisions the account.
func resolveOrionUserCached(
	ctx context.Context,
	users interfaces.UserService,
	cache *mcpOrionIdentityCache,
	sk string,
) (*types.User, error) {
	key := mcpOrionSKCacheKey(sk)
	if userID, ok := cache.get(key); ok {
		user, err := users.GetUserByID(ctx, userID)
		if err == nil && user != nil {
			return user, nil
		}
		cache.delete(key)
	}
	user, err := users.ResolveOrionUser(ctx, sk)
	if err != nil {
		return nil, err
	}
	if user != nil && user.ID != "" {
		cache.put(key, user.ID)
	}
	return user, nil
}

func mcpOrionSKCacheKey(sk string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(sk)))
	return hex.EncodeToString(sum[:])
}
