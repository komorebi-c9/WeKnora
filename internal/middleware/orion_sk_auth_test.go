package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type orionSKAuthCapture struct {
	userID     string
	tenantID   uint64
	role       types.TenantRole
	authSource string
}

func newOrionSKAuthEngine(
	resolver *OrionIdentityResolver,
	members *fakeMemberService,
	tenants *fakeTenantService,
	cfg *config.Config,
	capture *orionSKAuthCapture,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.ContextWithFallback = true
	r.POST("/upload", OrionSKAuth(resolver, members, tenants, cfg), func(c *gin.Context) {
		ctx := c.Request.Context()
		userID, _ := types.UserIDFromContext(ctx)
		*capture = orionSKAuthCapture{
			userID:     userID,
			tenantID:   types.MustTenantIDFromContext(ctx),
			role:       types.TenantRoleFromContext(ctx),
			authSource: types.PrincipalAuthSourceFromContext(ctx),
		}
		c.Status(http.StatusNoContent)
	})
	return r
}

func orionSKAuthRequest(t *testing.T, engine *gin.Engine, sk string, wantStatus int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/upload", nil)
	if sk != "" {
		req.Header.Set("NS-SK", sk)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != wantStatus {
		t.Fatalf("status %d, want %d (body %s)", w.Code, wantStatus, w.Body.String())
	}
}

func TestOrionSKAuthSharesResolvedIdentity(t *testing.T) {
	users := &fakeOrionUserService{user: &types.User{ID: "user-1", TenantID: 42, IsActive: true}}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	members.seedActive("user-1", 42, types.TenantRoleContributor)
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}
	cfg := cfgWithRBAC(true)

	var capture orionSKAuthCapture
	// Two separately constructed engines: sharing comes from the resolver, not
	// from middleware state.
	for i := 0; i < 2; i++ {
		engine := newOrionSKAuthEngine(resolver, members, tenants, cfg, &capture)
		orionSKAuthRequest(t, engine, "sk-shared", http.StatusNoContent)
	}

	if users.resolveCalls != 1 {
		t.Fatalf("Orion calls = %d, want 1 across both surfaces", users.resolveCalls)
	}
	if capture.userID != "user-1" || capture.tenantID != 42 {
		t.Fatalf("captured identity = %s/%d, want user-1/42", capture.userID, capture.tenantID)
	}
	if capture.role != types.TenantRoleContributor {
		t.Fatalf("captured role = %s, want contributor", capture.role)
	}
	if capture.authSource != types.AuthSourceOrionSK {
		t.Fatalf("auth source = %s, want %s", capture.authSource, types.AuthSourceOrionSK)
	}
}

func TestOrionSKAuthRejectsMissingCredential(t *testing.T) {
	users := &fakeOrionUserService{user: &types.User{ID: "user-1", TenantID: 42, IsActive: true}}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}

	var capture orionSKAuthCapture
	engine := newOrionSKAuthEngine(resolver, members, tenants, cfgWithRBAC(true), &capture)
	orionSKAuthRequest(t, engine, "", http.StatusUnauthorized)
	if users.resolveCalls != 0 {
		t.Fatalf("Orion calls = %d, want 0", users.resolveCalls)
	}
}

func TestOrionSKAuthRejectsInactiveUser(t *testing.T) {
	users := &fakeOrionUserService{user: &types.User{ID: "user-1", TenantID: 42, IsActive: false}}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}

	var capture orionSKAuthCapture
	engine := newOrionSKAuthEngine(resolver, members, tenants, cfgWithRBAC(true), &capture)
	orionSKAuthRequest(t, engine, "sk-inactive", http.StatusUnauthorized)
}

// ---- global /api/v1 NS-SK channel -----------------------------------------

type authOrionUserService struct {
	interfaces.UserService
	orion         *fakeOrionUserService
	jwtUser       *types.User
	jwtTenantID   uint64
	jwtErr        error
	validateCalls int
}

func (s *authOrionUserService) ResolveOrionUser(ctx context.Context, credential string) (*types.User, error) {
	return s.orion.ResolveOrionUser(ctx, credential)
}

func (s *authOrionUserService) GetUserByID(ctx context.Context, id string) (*types.User, error) {
	return s.orion.GetUserByID(ctx, id)
}

func (s *authOrionUserService) ValidateToken(context.Context, string) (*types.User, uint64, error) {
	s.validateCalls++
	return s.jwtUser, s.jwtTenantID, s.jwtErr
}

type authOrionCapture struct {
	userID         string
	tenantID       uint64
	role           types.TenantRole
	authSource     string
	scope          *types.TenantAPIKeyScope
	routeAdmission *types.RouteAdmission
}

func newAuthOrionEngine(
	users interfaces.UserService,
	resolver *OrionIdentityResolver,
	members *fakeMemberService,
	tenants *fakeTenantService,
	cfg *config.Config,
	capture *authOrionCapture,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.ContextWithFallback = true

	gate := NewAPIKeyRouteAuthorizer()
	fullAccess := APIKeyRoutePolicy{RequireFullAccess: true}
	for _, path := range []string{
		"/api/v1/knowledge-bases",
		"/api/v1/admin-only",
		"/api/v1/system/admin/info",
	} {
		gate.Register(http.MethodGet, path, fullAccess)
	}

	r.Use(AuthWithOrion(tenants, users, members, nil, resolver, cfg))
	r.Use(gate.Middleware())
	record := func(c *gin.Context) {
		ctx := c.Request.Context()
		userID, _ := types.UserIDFromContext(ctx)
		scope, hasScope := types.TenantAPIKeyScopeFromContext(ctx)
		admission, hasAdmission := types.RouteAdmissionFromContext(ctx)
		*capture = authOrionCapture{
			userID:     userID,
			tenantID:   types.MustTenantIDFromContext(ctx),
			role:       types.TenantRoleFromContext(ctx),
			authSource: types.PrincipalAuthSourceFromContext(ctx),
		}
		if hasScope {
			capture.scope = &scope
		}
		if hasAdmission {
			capture.routeAdmission = &admission
		}
		c.Status(http.StatusNoContent)
	}
	r.GET("/api/v1/knowledge-bases", record)
	r.GET("/api/v1/admin-only", RequireRole(types.TenantRoleAdmin, cfg), record)
	r.GET("/api/v1/system/admin/info", RequireSystemAdmin(cfg), record)
	return r
}

func authOrionRequest(
	t *testing.T, engine *gin.Engine, path string, headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestAuthWithOrionSKHasFullAccessAPIKeyReach(t *testing.T) {
	orionUsers := &fakeOrionUserService{
		user: &types.User{ID: "user-1", TenantID: 42, IsActive: true},
	}
	users := &authOrionUserService{orion: orionUsers}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	members.seedActive("user-1", 42, types.TenantRoleContributor)
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}
	cfg := cfgWithRBAC(true)
	capture := &authOrionCapture{}
	engine := newAuthOrionEngine(users, resolver, members, tenants, cfg, capture)

	w := authOrionRequest(t, engine, "/api/v1/knowledge-bases", map[string]string{
		"NS-SK":       "sk-api",
		"X-Tenant-ID": "99",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", w.Code, w.Body.String())
	}
	if capture.userID != "user-1" || capture.tenantID != 42 {
		t.Fatalf("captured identity = %s/%d, want user-1/42", capture.userID, capture.tenantID)
	}
	if capture.role != types.TenantRoleContributor {
		t.Fatalf("captured role = %s, want contributor", capture.role)
	}
	if capture.authSource != types.AuthSourceOrionSK {
		t.Fatalf("auth source = %s, want %s", capture.authSource, types.AuthSourceOrionSK)
	}
	if capture.scope != nil {
		t.Fatalf("NS-SK must not carry a data TenantAPIKeyScope, got %+v", capture.scope)
	}
	if capture.routeAdmission == nil || !capture.routeAdmission.WorkspaceFullAccess {
		t.Fatalf("route admission = %+v, want workspace full-access route admission", capture.routeAdmission)
	}

	// The route-admission marker must short-circuit role guards just like a
	// workspace full-access API key.
	w = authOrionRequest(t, engine, "/api/v1/admin-only", map[string]string{"NS-SK": "sk-api"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("admin route status = %d, want 204 (body %s)", w.Code, w.Body.String())
	}

	// Platform-only authority is not granted by the workspace scope.
	w = authOrionRequest(t, engine, "/api/v1/system/admin/info", map[string]string{"NS-SK": "sk-api"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("system admin route status = %d, want 403", w.Code)
	}
}

func TestAuthWithOrionSKHeaderWinsOverJWT(t *testing.T) {
	orionUsers := &fakeOrionUserService{
		user: &types.User{ID: "user-1", TenantID: 42, IsActive: true},
	}
	users := &authOrionUserService{
		orion:       orionUsers,
		jwtUser:     &types.User{ID: "jwt-user", TenantID: 7, IsActive: true},
		jwtTenantID: 7,
	}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	members.seedActive("user-1", 42, types.TenantRoleContributor)
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}
	capture := &authOrionCapture{}
	engine := newAuthOrionEngine(users, resolver, members, tenants, cfgWithRBAC(true), capture)

	w := authOrionRequest(t, engine, "/api/v1/knowledge-bases", map[string]string{
		"NS-SK":         "sk-win",
		"Authorization": "Bearer jwt-valid",
		"X-Tenant-ID":   "99",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", w.Code, w.Body.String())
	}
	if capture.userID != "user-1" || capture.tenantID != 42 {
		t.Fatalf("captured identity = %s/%d, want NS-SK user-1/42", capture.userID, capture.tenantID)
	}
	if users.validateCalls != 0 {
		t.Fatalf("ValidateToken calls = %d, want 0 when an explicit NS-SK header is present", users.validateCalls)
	}
}

func TestAuthWithOrionBearerSKAfterJWTRejection(t *testing.T) {
	orionUsers := &fakeOrionUserService{
		user: &types.User{ID: "user-1", TenantID: 42, IsActive: true},
	}
	users := &authOrionUserService{orion: orionUsers, jwtErr: errors.New("invalid jwt")}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	members.seedActive("user-1", 42, types.TenantRoleContributor)
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}
	capture := &authOrionCapture{}
	engine := newAuthOrionEngine(users, resolver, members, tenants, cfgWithRBAC(true), capture)

	w := authOrionRequest(t, engine, "/api/v1/knowledge-bases", map[string]string{
		"Authorization": "Bearer sk-fallback",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", w.Code, w.Body.String())
	}
	if capture.userID != "user-1" {
		t.Fatalf("captured user = %s, want user-1", capture.userID)
	}
	if users.validateCalls != 1 || orionUsers.resolveCalls != 1 {
		t.Fatalf("ValidateToken/Orion calls = %d/%d, want 1/1", users.validateCalls, orionUsers.resolveCalls)
	}
}

func TestAuthWithOrionInvalidSKDoesNotFallBackToAPIKey(t *testing.T) {
	orionUsers := &fakeOrionUserService{resolveErr: service.ErrOrionCredentialInvalid}
	users := &authOrionUserService{orion: orionUsers}
	resolver := NewOrionIdentityResolver(users)
	members := newFakeMemberService()
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}
	capture := &authOrionCapture{}
	engine := newAuthOrionEngine(users, resolver, members, tenants, cfgWithRBAC(true), capture)

	w := authOrionRequest(t, engine, "/api/v1/knowledge-bases", map[string]string{
		"NS-SK":     "sk-bad",
		"X-API-Key": "sk-anything",
	})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if !strings.Contains(w.Body.String(), "invalid Orion credential") {
		t.Fatalf("body = %q, want the Orion credential error", w.Body.String())
	}
	if orionUsers.resolveCalls != 1 {
		t.Fatalf("Orion calls = %d, want 1", orionUsers.resolveCalls)
	}
}

func TestAuthWithOrionResolvesUserWhenLocalAccountIsGone(t *testing.T) {
	orionUsers := &fakeOrionUserService{
		user: &types.User{ID: "user-1", TenantID: 42, IsActive: true},
	}
	users := &authOrionUserService{orion: orionUsers}
	resolver := NewOrionIdentityResolver(users)
	resolver.cache.Set(orionSKCacheKey("sk-recreate"), "user-1")
	orionUsers.getByIDErr = errors.New("local account deleted")
	members := newFakeMemberService()
	members.seedActive("user-1", 42, types.TenantRoleContributor)
	tenants := &fakeTenantService{tenant: &types.Tenant{ID: 42, Status: "active"}}
	capture := &authOrionCapture{}
	engine := newAuthOrionEngine(users, resolver, members, tenants, cfgWithRBAC(true), capture)

	w := authOrionRequest(t, engine, "/api/v1/knowledge-bases", map[string]string{"NS-SK": "sk-recreate"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", w.Code, w.Body.String())
	}
	if orionUsers.resolveCalls != 1 {
		t.Fatalf("Orion calls = %d, want 1 after stale cache entry was dropped", orionUsers.resolveCalls)
	}

	// The re-provisioned user is cached again; the next request needs no Orion call.
	orionUsers.getByIDErr = nil
	w = authOrionRequest(t, engine, "/api/v1/knowledge-bases", map[string]string{"NS-SK": "sk-recreate"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("second status = %d, want 204 (body %s)", w.Code, w.Body.String())
	}
	if orionUsers.resolveCalls != 1 {
		t.Fatalf("Orion calls = %d, want 1 after re-resolution was cached", orionUsers.resolveCalls)
	}
}
