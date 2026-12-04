package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// stubKBGrantService implements only the lookup the guard needs; the rest of
// the interface stays nil because RequireKBOwnerOrRole never calls it.
type stubKBGrantService struct {
	interfaces.KBUserGrantService
	role  types.KBUserRole
	ok    bool
	calls int
}

func (s *stubKBGrantService) CheckPermission(
	context.Context, string, string, uint64,
) (types.KBUserRole, bool, error) {
	s.calls++
	return s.role, s.ok, nil
}

func kbGrantHarness(ctx context.Context, cfg *config.Config, grants *stubKBGrantService) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	var service interfaces.KBUserGrantService
	if grants != nil {
		service = grants
	}
	r.GET("/kb/:id", RequireKBOwnerOrRole(
		KBIDFromParam("id"),
		func(*gin.Context) (string, error) { return "creator-other", nil },
		cfg,
		service,
	), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/kb/kb-1", nil)
	r.ServeHTTP(w, req)
	return w
}

func viewerCallerCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: 7,
		UserID:   "viewer",
		Role:     types.TenantRoleViewer,
	})
}

// An owner grant lets a tenant Viewer manage the KB without elevating any
// other right; editor/viewer grants and no grant stay below the guard.
func TestRequireKBOwnerOrRoleHonoursOwnerGrant(t *testing.T) {
	enforced := cfgRBAC(true)

	if w := kbGrantHarness(viewerCallerCtx(), enforced,
		&stubKBGrantService{role: types.KBUserRoleOwner, ok: true}); w.Code != http.StatusOK {
		t.Fatalf("owner grant should pass, got %d body=%s", w.Code, w.Body.String())
	}

	for _, role := range []types.KBUserRole{types.KBUserRoleEditor, types.KBUserRoleViewer} {
		if w := kbGrantHarness(viewerCallerCtx(), enforced,
			&stubKBGrantService{role: role, ok: true}); w.Code != http.StatusForbidden {
			t.Fatalf("%s grant must not manage the KB, got %d", role, w.Code)
		}
	}

	if w := kbGrantHarness(viewerCallerCtx(), enforced, &stubKBGrantService{}); w.Code != http.StatusForbidden {
		t.Fatalf("viewer without a grant must be rejected, got %d", w.Code)
	}
}

// Existing paths keep working: tenant Admin clears the guard through the
// fallback, and API-key principals skip the human ownership gate.
func TestRequireKBOwnerOrRoleKeepsAdminAndAPIKeyPaths(t *testing.T) {
	enforced := cfgRBAC(true)
	adminCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 7, UserID: "admin", Role: types.TenantRoleAdmin,
	})
	if w := kbGrantHarness(adminCtx, enforced, &stubKBGrantService{role: types.KBUserRoleOwner, ok: true}); w.Code != http.StatusOK {
		t.Fatalf("admin should pass, got %d", w.Code)
	}

	apiKeyCtx := types.WithTenantAPIKeyScope(viewerCallerCtx(), types.TenantAPIKeyScope{
		Capabilities: types.StringArray{string(types.APIKeyCapabilityManageKnowledgeBases)},
	})
	if w := kbGrantHarness(apiKeyCtx, enforced, &stubKBGrantService{role: types.KBUserRoleOwner, ok: true}); w.Code != http.StatusOK {
		t.Fatalf("API-key principal should pass, got %d", w.Code)
	}
}

// With the RBAC rollout switch off the guard must not touch grants at all;
// the fallback already lets the request through and the hot path stays
// lookup-free.
func TestRequireKBOwnerOrRoleSkipsLookupWhenEnforcementOff(t *testing.T) {
	grants := &stubKBGrantService{}
	if w := kbGrantHarness(viewerCallerCtx(), cfgRBAC(false), grants); w.Code != http.StatusOK {
		t.Fatalf("enforcement off should allow, got %d", w.Code)
	}
	if grants.calls != 0 {
		t.Fatalf("grant lookup must be skipped when RBAC is not enforced, got %d calls", grants.calls)
	}
}
