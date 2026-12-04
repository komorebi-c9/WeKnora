package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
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
