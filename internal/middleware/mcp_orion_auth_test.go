package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/cache"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type fakeOrionUserService struct {
	interfaces.UserService
	user         *types.User
	resolveErr   error
	getByIDErr   error
	resolveCalls int
	getByIDCalls int
}

func (f *fakeOrionUserService) ResolveOrionUser(_ context.Context, _ string) (*types.User, error) {
	f.resolveCalls++
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return f.user, nil
}

func (f *fakeOrionUserService) GetUserByID(_ context.Context, id string) (*types.User, error) {
	f.getByIDCalls++
	if f.getByIDErr != nil {
		return nil, f.getByIDErr
	}
	if f.user != nil && f.user.ID == id {
		return f.user, nil
	}
	return nil, errors.New("user not found")
}

type fakeSharedEndpointService struct {
	interfaces.MCPEndpointService
	ep  *types.MCPEndpoint
	err error
}

func (f *fakeSharedEndpointService) GetShared(_ context.Context, _ uint64) (*types.MCPEndpoint, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.ep == nil {
		return nil, service.ErrMCPEndpointNotFound
	}
	return f.ep, nil
}

type fakeMCPKnowledgeBaseService struct {
	interfaces.KnowledgeBaseService
	kbs []*types.KnowledgeBase
	err error
}

func (f *fakeMCPKnowledgeBaseService) ListKnowledgeBasesByTenantID(
	_ context.Context, _ uint64,
) ([]*types.KnowledgeBase, error) {
	return f.kbs, f.err
}

type fakeMCPGrantService struct {
	interfaces.KBUserGrantService
	granted map[string]types.KBUserRole
	err     error
}

func (f *fakeMCPGrantService) VisibleKnowledgeBaseIDs(
	_ context.Context, _ string, _ uint64,
) (map[string]types.KBUserRole, error) {
	return f.granted, f.err
}

type mcpOrionHarness struct {
	users     *fakeOrionUserService
	members   *fakeMemberService
	tenants   *fakeTenantService
	endpoints *fakeSharedEndpointService
	kbs       *fakeMCPKnowledgeBaseService
	grants    *fakeMCPGrantService
	cfg       *config.Config
}

func newMCPOrionHarness(user *types.User) *mcpOrionHarness {
	h := &mcpOrionHarness{
		users:     &fakeOrionUserService{user: user},
		members:   newFakeMemberService(),
		tenants:   &fakeTenantService{tenant: &types.Tenant{ID: user.TenantID, Status: "active"}},
		endpoints: &fakeSharedEndpointService{},
		kbs:       &fakeMCPKnowledgeBaseService{},
		grants:    &fakeMCPGrantService{},
		cfg:       cfgWithRBAC(true),
	}
	return h
}

func (h *mcpOrionHarness) engine(capture *map[string]any) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.ContextWithFallback = true
	r.POST("/mcp", MCPOrionAuth(
		h.users, h.members, h.tenants, h.endpoints, h.kbs, h.grants, h.cfg,
	), func(c *gin.Context) {
		ctx := c.Request.Context()
		ep, _ := MCPEndpointFromContext(ctx)
		tenantID, _ := types.TenantIDFromContext(ctx)
		principal, _ := types.PrincipalFromContext(ctx)
		*capture = map[string]any{
			"endpoint":  ep,
			"tenant":    tenantID,
			"principal": principal,
			"role":      types.TenantRoleFromContext(ctx),
			"grants":    access.HasKBUserGrantLookup(ctx),
			"auth":      types.PrincipalAuthSourceFromContext(ctx),
		}
		c.Status(http.StatusNoContent)
	})
	return r
}

func TestOrionSKFromRequest(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"NS-SK wins", map[string]string{"NS-SK": " sk-explicit ", "NS-APIKEY": "sk-other"}, "sk-explicit"},
		{"NS-APIKEY fallback", map[string]string{"NS-APIKEY": "sk-legacy"}, "sk-legacy"},
		{"X-Orion-Api-Key fallback", map[string]string{"X-Orion-Api-Key": "sk-orion"}, "sk-orion"},
		{"bearer with SK shape", map[string]string{"Authorization": "Bearer sk-bearer"}, "sk-bearer"},
		{"bearer with endpoint token", map[string]string{"Authorization": "Bearer mcp_token"}, ""},
		{"bearer with JWT", map[string]string{"Authorization": "Bearer eyJhbGciOi"}, ""},
		{"missing", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/mcp", nil)
			for k, v := range tc.headers {
				c.Request.Header.Set(k, v)
			}
			if got := orionSKFromRequest(c); got != tc.want {
				t.Fatalf("orionSKFromRequest() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMCPVisibleKnowledgeBaseIDs(t *testing.T) {
	ep := &types.MCPEndpoint{TenantID: 42}
	kbs := []*types.KnowledgeBase{
		{ID: "kb-granted", TenantID: 42, CreatorID: "someone-else"},
		{ID: "kb-own", TenantID: 42, CreatorID: "user-1"},
		{ID: "kb-hidden", TenantID: 42, CreatorID: "someone-else"},
	}
	user := &types.User{ID: "user-1", TenantID: 42, IsActive: true}
	kbSvc := &fakeMCPKnowledgeBaseService{kbs: kbs}

	t.Run("admin without a cap sees the whole workspace", func(t *testing.T) {
		got, err := mcpVisibleKnowledgeBaseIDs(
			context.Background(), kbSvc, nil, user, types.TenantRoleAdmin, ep,
		)
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Fatalf("admin without a cap must inherit the workspace, got %v", got)
		}
	})

	t.Run("admin is bounded by the endpoint cap", func(t *testing.T) {
		capped := &types.MCPEndpoint{TenantID: 42, KnowledgeBaseIDs: types.StringArray{"kb-own"}}
		got, err := mcpVisibleKnowledgeBaseIDs(
			context.Background(), kbSvc, nil, user, types.TenantRoleAdmin, capped,
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] != "kb-own" {
			t.Fatalf("admin must be bounded by the cap, got %v", got)
		}
	})

	t.Run("contributor sees grants plus own knowledge bases", func(t *testing.T) {
		grants := &fakeMCPGrantService{granted: map[string]types.KBUserRole{
			"kb-granted": types.KBUserRoleViewer,
		}}
		got, err := mcpVisibleKnowledgeBaseIDs(
			context.Background(), kbSvc, grants, user, types.TenantRoleContributor, ep,
		)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, id := range got {
			seen[id] = true
		}
		if !seen["kb-granted"] || !seen["kb-own"] || seen["kb-hidden"] {
			t.Fatalf("unexpected visible set %v", got)
		}
	})

	t.Run("public policy surfaces grantless knowledge bases", func(t *testing.T) {
		publicGrants := &fakeMCPGrantService{granted: map[string]types.KBUserRole{
			"kb-hidden": types.KBUserRoleViewer,
		}}
		got, err := mcpVisibleKnowledgeBaseIDs(
			context.Background(), kbSvc, publicGrants, user, types.TenantRoleContributor, ep,
		)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, id := range got {
			seen[id] = true
		}
		if !seen["kb-hidden"] || !seen["kb-own"] {
			t.Fatalf("public policy must keep grantless KBs visible, got %v", got)
		}
	})

	t.Run("contributor is narrowed by the endpoint cap", func(t *testing.T) {
		grants := &fakeMCPGrantService{granted: map[string]types.KBUserRole{
			"kb-granted": types.KBUserRoleViewer,
		}}
		capped := &types.MCPEndpoint{TenantID: 42, KnowledgeBaseIDs: types.StringArray{"kb-granted"}}
		got, err := mcpVisibleKnowledgeBaseIDs(
			context.Background(), kbSvc, grants, user, types.TenantRoleContributor, capped,
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] != "kb-granted" {
			t.Fatalf("cap must narrow the contributor set, got %v", got)
		}
	})

	t.Run("an empty result is replaced by the sentinel", func(t *testing.T) {
		noGrants := &fakeMCPGrantService{granted: map[string]types.KBUserRole{}}
		outsider := &types.User{ID: "user-2", TenantID: 42}
		got, err := mcpVisibleKnowledgeBaseIDs(
			context.Background(), kbSvc, noGrants, outsider, types.TenantRoleViewer, ep,
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] != mcpNoVisibleKnowledgeBaseID {
			t.Fatalf("empty visibility must be a sentinel, got %v", got)
		}
	})
}

func TestMCPOrionAuthAuthenticatesAsTheOrionUser(t *testing.T) {
	user := &types.User{ID: "user-1", TenantID: 42, IsActive: true}
	h := newMCPOrionHarness(user)
	h.members.seedActive("user-1", 42, types.TenantRoleContributor)
	h.endpoints.ep = &types.MCPEndpoint{
		ID: "ep-1", TenantID: 42, Enabled: true, Shared: true,
		KnowledgeBaseIDs: types.StringArray{"kb-granted", "kb-hidden"},
	}
	h.kbs.kbs = []*types.KnowledgeBase{
		{ID: "kb-granted", TenantID: 42, CreatorID: "someone-else"},
		{ID: "kb-hidden", TenantID: 42, CreatorID: "someone-else"},
		{ID: "kb-outside", TenantID: 42, CreatorID: "user-1"},
	}
	h.grants.granted = map[string]types.KBUserRole{"kb-granted": types.KBUserRoleViewer}

	var captured map[string]any
	r := h.engine(&captured)

	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("NS-SK", "sk-user-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	ep, ok := captured["endpoint"].(*types.MCPEndpoint)
	if !ok || ep == nil {
		t.Fatalf("endpoint missing from context: %v", captured["endpoint"])
	}
	if ep.CallerSubject != "ep-1:user-1" {
		t.Fatalf("caller subject = %q", ep.CallerSubject)
	}
	if len(ep.KnowledgeBaseIDs) != 1 || ep.KnowledgeBaseIDs[0] != "kb-granted" {
		t.Fatalf("visible knowledge bases = %v", ep.KnowledgeBaseIDs)
	}
	if got, _ := captured["tenant"].(uint64); got != 42 {
		t.Fatalf("tenant = %v", captured["tenant"])
	}
	if got, _ := captured["role"].(types.TenantRole); got != types.TenantRoleContributor {
		t.Fatalf("role = %v", captured["role"])
	}
	if got, _ := captured["auth"].(string); got != types.AuthSourceMCPEndpoint {
		t.Fatalf("auth source = %q", got)
	}
	if got, _ := captured["grants"].(bool); !got {
		t.Fatal("the grant lookup must be attached to the request context")
	}
	principal, _ := captured["principal"].(types.Principal)
	if principal.Type != types.PrincipalMCPEndpoint || principal.ID != "42:ep-1:user-1" {
		t.Fatalf("principal = %+v", principal)
	}
}

func TestMCPOrionAuthAcceptsBearerCredential(t *testing.T) {
	user := &types.User{ID: "user-1", TenantID: 42, IsActive: true}
	h := newMCPOrionHarness(user)
	h.members.seedActive("user-1", 42, types.TenantRoleContributor)
	h.endpoints.ep = &types.MCPEndpoint{ID: "ep-1", TenantID: 42, Enabled: true, Shared: true}

	var captured map[string]any
	r := h.engine(&captured)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	// The generated client snippets send the Orion key as a standard bearer
	// token, so that carrier must authenticate exactly like NS-SK.
	req.Header.Set("Authorization", "Bearer sk-user-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	ep, ok := captured["endpoint"].(*types.MCPEndpoint)
	if !ok || ep == nil || ep.CallerSubject != "ep-1:user-1" {
		t.Fatalf("bearer credential was not used as the caller: %v", captured["endpoint"])
	}
}

func TestMCPOrionAuthRejectsNonCredentialBearer(t *testing.T) {
	user := &types.User{ID: "user-1", TenantID: 42, IsActive: true}
	h := newMCPOrionHarness(user)
	h.members.seedActive("user-1", 42, types.TenantRoleContributor)
	h.endpoints.ep = &types.MCPEndpoint{ID: "ep-1", TenantID: 42, Enabled: true, Shared: true}

	var captured map[string]any
	r := h.engine(&captured)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	// A WeKnora endpoint token or a JWT must never be forwarded to Orion.
	req.Header.Set("Authorization", "Bearer mcp_endpoint_token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401 (body %s)", w.Code, w.Body.String())
	}
	if h.users.resolveCalls != 0 {
		t.Fatalf("a non-SK bearer reached Orion (%d resolve calls)", h.users.resolveCalls)
	}
}

func TestMCPOrionAuthRejectsInvalidCredentialsOrWorkspaces(t *testing.T) {
	base := &types.User{ID: "user-1", TenantID: 42, IsActive: true}

	cases := []struct {
		name   string
		header string
		mutate func(*mcpOrionHarness)
		want   int
	}{
		{
			name: "missing credential", header: "",
			mutate: func(*mcpOrionHarness) {}, want: http.StatusUnauthorized,
		},
		{
			name: "inactive local account", header: "sk-user",
			mutate: func(h *mcpOrionHarness) {
				inactive := *h.users.user
				inactive.IsActive = false
				h.users.user = &inactive
			}, want: http.StatusUnauthorized,
		},
		{
			name: "orion rejects the credential", header: "sk-user",
			mutate: func(h *mcpOrionHarness) {
				h.users.resolveErr = service.ErrOrionCredentialInvalid
			}, want: http.StatusUnauthorized,
		},
		{
			name: "orion disabled", header: "sk-user",
			mutate: func(h *mcpOrionHarness) {
				h.users.resolveErr = service.ErrOrionDisabled
			}, want: http.StatusForbidden,
		},
		{
			name: "credential carries no workspace", header: "sk-user",
			mutate: func(h *mcpOrionHarness) {
				h.users.user = &types.User{ID: "user-1", TenantID: 0, IsActive: true}
			}, want: http.StatusForbidden,
		},
		{
			name: "not a member and RBAC enforced", header: "sk-user",
			mutate: func(h *mcpOrionHarness) {
				h.members = newFakeMemberService()
				h.members.seedActive("someone-else", 42, types.TenantRoleOwner)
			}, want: http.StatusForbidden,
		},
		{
			name: "no shared endpoint", header: "sk-user",
			mutate: func(h *mcpOrionHarness) {
				h.endpoints.err = service.ErrMCPEndpointNotFound
			}, want: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newMCPOrionHarness(base)
			h.members.seedActive("user-1", 42, types.TenantRoleContributor)
			h.endpoints.ep = &types.MCPEndpoint{ID: "ep-1", TenantID: 42, Enabled: true, Shared: true}
			tc.mutate(h)

			var captured map[string]any
			r := h.engine(&captured)
			req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			if tc.header != "" {
				req.Header.Set("NS-SK", tc.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d (body %s)", w.Code, tc.want, w.Body.String())
			}
			if captured != nil {
				t.Fatalf("request must be aborted, handler ran with %v", captured)
			}
		})
	}
}

func TestMCPOrionAuthCachesResolvedIdentities(t *testing.T) {
	user := &types.User{ID: "user-1", TenantID: 42, IsActive: true}
	h := newMCPOrionHarness(user)
	h.members.seedActive("user-1", 42, types.TenantRoleContributor)
	h.endpoints.ep = &types.MCPEndpoint{ID: "ep-1", TenantID: 42, Enabled: true, Shared: true}
	h.kbs.kbs = []*types.KnowledgeBase{{ID: "kb-own", TenantID: 42, CreatorID: "user-1"}}

	var captured map[string]any
	r := h.engine(&captured)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		req.Header.Set("NS-SK", "sk-user-token")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("request %d: status %d body %s", i, w.Code, w.Body.String())
		}
	}
	if h.users.resolveCalls != 1 {
		t.Fatalf("Orion must be hit once per credential, got %d", h.users.resolveCalls)
	}
	if h.users.getByIDCalls != 1 {
		t.Fatalf("the cached user must be reloaded locally, got %d", h.users.getByIDCalls)
	}
}

func TestOrionIdentityCacheTTL(t *testing.T) {
	if orionIdentityCacheTTL != 30*time.Minute {
		t.Fatalf("Orion identity cache TTL = %v, want 30m", orionIdentityCacheTTL)
	}
}

func TestResolveOrionUserCachedRefreshesAfterTTL(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	users := &fakeOrionUserService{user: &types.User{ID: "user-1", TenantID: 42, IsActive: true}}
	identityCache := cache.NewTTL[string](
		orionIdentityCacheTTL,
		cache.WithMaxEntries(orionIdentityCacheMax),
		cache.WithClock(func() time.Time { return now }),
	)
	ctx := context.Background()

	if _, err := resolveOrionUserCached(ctx, users, identityCache, "sk-user-token"); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	now = now.Add(orionIdentityCacheTTL - time.Nanosecond)
	if _, err := resolveOrionUserCached(ctx, users, identityCache, "sk-user-token"); err != nil {
		t.Fatalf("cached resolve: %v", err)
	}
	if users.resolveCalls != 1 {
		t.Fatalf("Orion calls before TTL = %d, want 1", users.resolveCalls)
	}

	now = now.Add(time.Nanosecond)
	if _, err := resolveOrionUserCached(ctx, users, identityCache, "sk-user-token"); err != nil {
		t.Fatalf("resolve after TTL: %v", err)
	}
	if users.resolveCalls != 2 {
		t.Fatalf("Orion calls after TTL = %d, want 2", users.resolveCalls)
	}
}
