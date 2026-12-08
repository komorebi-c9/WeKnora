package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/cache"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/infrastructure/orion"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

const (
	// orionIdentityCacheTTL bounds how long a resolved NS-SK is trusted before
	// Orion is asked again. Revocation in Orion is delayed by at most this long.
	orionIdentityCacheTTL = 30 * time.Minute
	// orionIdentityCacheMax bounds the cache so a stream of bad or unique
	// credentials cannot grow memory without limit.
	orionIdentityCacheMax = 2048
)

// OrionIdentityResolver resolves an Orion NS-SK to a local WeKnora user and
// caches the result. One instance is shared by every NS-SK-authenticated API
// surface so a credential resolved by one endpoint is immediately reusable by
// the next one.
type OrionIdentityResolver struct {
	users interfaces.UserService
	cache *cache.TTL[string]
}

// NewOrionIdentityResolver builds the shared NS-SK identity resolver.
func NewOrionIdentityResolver(users interfaces.UserService) *OrionIdentityResolver {
	return &OrionIdentityResolver{
		users: users,
		cache: cache.NewTTL[string](
			orionIdentityCacheTTL,
			cache.WithMaxEntries(orionIdentityCacheMax),
		),
	}
}

// Resolve validates sk through Orion on a cache miss. A cached resolution is
// trusted without another Orion round trip; only the user id is reloaded from
// the local database so a deleted local account forces a fresh resolution.
func (r *OrionIdentityResolver) Resolve(ctx context.Context, sk string) (*types.User, error) {
	if r == nil || r.users == nil {
		return nil, service.ErrOrionDisabled
	}
	if r.cache == nil {
		return resolveOrionUserCached(ctx, r.users, cache.NewTTL[string](orionIdentityCacheTTL), sk)
	}
	return resolveOrionUserCached(ctx, r.users, r.cache, sk)
}

// resolveOrionUserCached is kept separate from the resolver so tests can use
// a deterministic clock without sharing state with the production resolver.
func resolveOrionUserCached(
	ctx context.Context,
	users interfaces.UserService,
	identityCache *cache.TTL[string],
	sk string,
) (*types.User, error) {
	key := orionSKCacheKey(sk)
	if userID, ok := identityCache.Get(key); ok {
		user, err := users.GetUserByID(ctx, userID)
		if err == nil && user != nil {
			return user, nil
		}
		identityCache.Delete(key)
	}
	user, err := users.ResolveOrionUser(ctx, sk)
	if err != nil {
		return nil, err
	}
	if user != nil && user.ID != "" {
		identityCache.Set(key, user.ID)
	}
	return user, nil
}

func orionSKCacheKey(sk string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(sk)))
	return hex.EncodeToString(sum[:])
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

// writeOrionAuthError maps service sentinels onto HTTP status codes shared by
// every NS-SK surface. Credentials and upstream details are never echoed.
func writeOrionAuthError(c *gin.Context, err error, realm string) {
	switch {
	case errors.Is(err, service.ErrOrionCredentialInvalid):
		c.Header("WWW-Authenticate", `Bearer realm="`+realm+`"`)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: invalid Orion credential"})
	case errors.Is(err, service.ErrOrionAccountInactive):
		c.JSON(http.StatusForbidden, gin.H{"error": "Orion account is not active"})
	case errors.Is(err, service.ErrOrionDisabled):
		c.JSON(http.StatusForbidden, gin.H{"error": "Orion SSO is required"})
	case errors.Is(err, service.ErrOrionUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Orion identity service unavailable"})
	default:
		logger.Warnf(c.Request.Context(), "[orion-auth] authentication failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "authentication unavailable"})
	}
	c.Abort()
}

// orionIdentity holds the post-validation Orion identity: the workspace and
// role are derived from the validated Orion user, never from a request header.
type orionIdentity struct {
	User     *types.User
	Tenant   *types.Tenant
	TenantID uint64
	Role     types.TenantRole
}

// authorizeOrionIdentity validates a resolved Orion user and writes the
// matching error response on failure. Both the dedicated NS-SK routes and the
// global /api/v1 NS-SK channel use it so tenant status and role checks cannot
// drift between surfaces.
func authorizeOrionIdentity(
	c *gin.Context,
	realm string,
	user *types.User,
	members interfaces.TenantMemberService,
	tenants interfaces.TenantService,
	cfg *config.Config,
) (orionIdentity, bool) {
	ctx := c.Request.Context()
	if user == nil || !user.IsActive {
		writeOrionAuthError(c, service.ErrOrionCredentialInvalid, realm)
		return orionIdentity{}, false
	}

	tenantID := user.TenantID
	if tenantID == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "workspace unavailable"})
		c.Abort()
		return orionIdentity{}, false
	}
	tenant, err := tenants.GetTenantByID(ctx, tenantID)
	if err != nil || tenant == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "workspace unavailable"})
		c.Abort()
		return orionIdentity{}, false
	}
	if strings.EqualFold(tenant.Status, "inactive") || strings.EqualFold(tenant.Status, "disabled") {
		c.JSON(http.StatusForbidden, gin.H{"error": "workspace inactive"})
		c.Abort()
		return orionIdentity{}, false
	}
	role, ok := resolveTenantRole(ctx, members, user, tenantID, false, cfg)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden: not a member of this workspace"})
		c.Abort()
		return orionIdentity{}, false
	}
	return orionIdentity{User: user, Tenant: tenant, TenantID: tenantID, Role: role}, true
}

// OrionSKAuth authenticates an HTTP API with the caller's Orion NS-SK. The
// resolved identity is attached through applyAuthSession so the regular KB
// guards and handlers see a normal user.
func OrionSKAuth(
	resolver *OrionIdentityResolver,
	members interfaces.TenantMemberService,
	tenants interfaces.TenantService,
	cfg *config.Config,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if resolver == nil || members == nil || tenants == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Orion SK authentication unavailable"})
			c.Abort()
			return
		}

		sk := orionSKFromRequest(c)
		if sk == "" {
			writeOrionAuthError(c, service.ErrOrionCredentialInvalid, "weknora-orion")
			return
		}
		user, err := resolver.Resolve(ctx, sk)
		if err != nil {
			writeOrionAuthError(c, err, "weknora-orion")
			return
		}
		identity, ok := authorizeOrionIdentity(c, "weknora-orion", user, members, tenants, cfg)
		if !ok {
			return
		}

		applyAuthSession(c, authSession{
			User:        identity.User,
			Principal:   types.Principal{Type: types.PrincipalWebUser, ID: identity.User.ID},
			TenantID:    identity.TenantID,
			Tenant:      identity.Tenant,
			Role:        identity.Role,
			SystemAdmin: identity.User.IsSystemAdmin,
			AuthSource:  types.AuthSourceOrionSK,
		})
		c.Next()
	}
}
