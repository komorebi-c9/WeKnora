package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

func (r *stubMCPEndpointRepo) ListByTenant(_ context.Context, tenantID uint64) ([]*types.MCPEndpoint, error) {
	out := make([]*types.MCPEndpoint, 0, len(r.rows))
	for _, ep := range r.rows {
		if ep.TenantID == tenantID {
			cp := *ep
			out = append(out, &cp)
		}
	}
	return out, nil
}

func orionEnabledConfig() *config.Config {
	return &config.Config{OrionAuth: &config.OrionAuthConfig{Enable: true}}
}

func TestMCPEndpointSharedRequiresOrionSSO(t *testing.T) {
	cases := []struct {
		name string
		cfg  *config.Config
	}{
		{"missing config", nil},
		{"orion disabled", &config.Config{OrionAuth: &config.OrionAuthConfig{Enable: false}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &mcpEndpointService{repo: newStubMCPEndpointRepo(), cfg: tc.cfg}
			_, _, err := svc.Create(context.Background(), 7, &types.MCPEndpoint{
				Name: "team", Tools: types.StringArray{types.MCPEndpointToolAsk}, Shared: true,
			})
			if !isMCPEndpointBadRequest(err) {
				t.Fatalf("shared creation must require Orion SSO, got %v", err)
			}
		})
	}
}

func TestMCPEndpointSharedHasNoTokenAndIsUniquePerTenant(t *testing.T) {
	repo := newStubMCPEndpointRepo()
	svc := &mcpEndpointService{repo: repo, cfg: orionEnabledConfig()}

	shared, token, err := svc.Create(context.Background(), 7, &types.MCPEndpoint{
		Name: "team", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolAsk}, Shared: true,
	})
	if err != nil {
		t.Fatalf("create shared: %v", err)
	}
	if !shared.Shared {
		t.Fatal("row must be marked shared")
	}
	if token != "" || shared.TokenHash != "" || shared.TokenHint != "" {
		t.Fatalf("shared endpoint must not issue a token: token=%q hash=%q hint=%q",
			token, shared.TokenHash, shared.TokenHint)
	}

	_, _, err = svc.Create(context.Background(), 7, &types.MCPEndpoint{
		Name: "team-2", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolAsk}, Shared: true,
	})
	if appErr, ok := apperrors.IsAppError(err); !ok || appErr.Code != apperrors.ErrConflict {
		t.Fatalf("a second shared endpoint must conflict, got %v", err)
	}

	plain, plainToken, err := svc.Create(context.Background(), 7, &types.MCPEndpoint{
		Name: "personal", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolAsk},
	})
	if err != nil {
		t.Fatalf("create plain: %v", err)
	}
	if plain.Shared || plainToken == "" || plain.TokenHash == "" {
		t.Fatalf("plain endpoint must still get a token: %+v token=%q", plain, plainToken)
	}

	// Another tenant has its own single shared slot.
	if _, _, err := svc.Create(context.Background(), 8, &types.MCPEndpoint{
		Name: "team", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolAsk}, Shared: true,
	}); err != nil {
		t.Fatalf("another tenant must be allowed its own shared endpoint: %v", err)
	}
}

func TestMCPEndpointSharedRejectsTokenAuthAndRotation(t *testing.T) {
	repo := newStubMCPEndpointRepo()
	svc := &mcpEndpointService{repo: repo, cfg: orionEnabledConfig()}

	shared, _, err := svc.Create(context.Background(), 7, &types.MCPEndpoint{
		Name: "team", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolAsk}, Shared: true,
	})
	if err != nil {
		t.Fatalf("create shared: %v", err)
	}

	// Simulate a row that somehow carries a token hash: the token path must
	// still refuse it rather than become a per-user authorization bypass.
	const bypass = "mcp_should_never_work"
	repo.rows[shared.ID].TokenHash = HashMCPEndpointToken(bypass)
	if _, err := svc.Authenticate(context.Background(), shared.ID, bypass); !errors.Is(err, ErrMCPEndpointTokenInvalid) {
		t.Fatalf("shared endpoint must reject token auth, got %v", err)
	}

	if _, _, err := svc.RotateToken(context.Background(), 7, shared.ID); !isMCPEndpointBadRequest(err) {
		t.Fatalf("shared endpoint has no token to rotate, got %v", err)
	}
}

func TestMCPEndpointGetSharedProvisionsAndHonoursTheKillSwitch(t *testing.T) {
	repo := newStubMCPEndpointRepo()
	svc := &mcpEndpointService{repo: repo, cfg: orionEnabledConfig()}

	// The row is provisioned on first use instead of requiring a manual create.
	got, err := svc.GetShared(context.Background(), 7)
	if err != nil {
		t.Fatalf("GetShared must provision the row: %v", err)
	}
	if !got.Shared || !got.Enabled || got.TokenHash != "" || got.TokenHint != "" {
		t.Fatalf("provisioned row is not a usable shared row: %+v", got)
	}
	if got.Name != defaultSharedMCPEndpointName || len(got.Tools) == 0 {
		t.Fatalf("provisioned row lacks the default name/tools: %+v", got)
	}

	// Idempotent: a second call returns the same row and does not add another.
	again, err := svc.GetShared(context.Background(), 7)
	if err != nil || again.ID != got.ID {
		t.Fatalf("GetShared must be idempotent: id=%v err=%v", again, err)
	}
	rows, err := repo.ListByTenant(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("tenant must have exactly one provisioned row, got %d", len(rows))
	}

	// Disabling is the administrator's kill switch: the surface is gone and
	// the row is not re-created behind their back.
	disabled := false
	if _, err := svc.Update(context.Background(), 7, got.ID, interfaces.MCPEndpointUpdate{Enabled: &disabled}); err != nil {
		t.Fatalf("disable shared: %v", err)
	}
	if _, err := svc.GetShared(context.Background(), 7); !errors.Is(err, ErrMCPEndpointNotFound) {
		t.Fatalf("a disabled shared endpoint must not serve the surface, got %v", err)
	}
	if _, err := svc.EnsureShared(context.Background(), 7); err != nil {
		t.Fatalf("EnsureShared must not fail on a disabled row: %v", err)
	}
	rows, err = repo.ListByTenant(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Enabled {
		t.Fatalf("a disabled row must be kept as is, got %+v", rows)
	}
}

func TestMCPEndpointEnsureSharedIsSkippedWithoutOrion(t *testing.T) {
	cases := []struct {
		name string
		cfg  *config.Config
	}{
		{"missing config", nil},
		{"orion disabled", &config.Config{OrionAuth: &config.OrionAuthConfig{Enable: false}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newStubMCPEndpointRepo()
			svc := &mcpEndpointService{repo: repo, cfg: tc.cfg}
			ep, err := svc.EnsureShared(context.Background(), 7)
			if err != nil || ep != nil {
				t.Fatalf("EnsureShared() = %v, %v; want nil, nil", ep, err)
			}
			if rows, _ := repo.ListByTenant(context.Background(), 7); len(rows) != 0 {
				t.Fatalf("nothing may be provisioned without Orion, got %d row(s)", len(rows))
			}
			if _, err := svc.GetShared(context.Background(), 7); !errors.Is(err, ErrMCPEndpointNotFound) {
				t.Fatalf("GetShared without Orion = %v, want not found", err)
			}
		})
	}
}

func TestMCPEndpointListBackfillsTheSharedRowOnce(t *testing.T) {
	repo := newStubMCPEndpointRepo()
	svc := &mcpEndpointService{repo: repo, cfg: orionEnabledConfig()}

	if _, _, err := svc.Create(context.Background(), 7, &types.MCPEndpoint{
		Name: "personal", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolSearchKnowledge},
	}); err != nil {
		t.Fatalf("create plain: %v", err)
	}
	rows, err := svc.List(context.Background(), 7)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("list must include the provisioned row, got %d", len(rows))
	}
	if !rows[0].Shared {
		t.Fatal("the provisioned row must be listed first")
	}
	rows, err = svc.List(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	shared := 0
	for _, ep := range rows {
		if ep.Shared {
			shared++
		}
	}
	if shared != 1 {
		t.Fatalf("listing must not provision a second shared row, got %d", shared)
	}
}

func TestMCPEndpointSharedCannotBeDeleted(t *testing.T) {
	repo := newStubMCPEndpointRepo()
	svc := &mcpEndpointService{repo: repo, cfg: orionEnabledConfig()}

	shared, err := svc.EnsureShared(context.Background(), 7)
	if err != nil || shared == nil {
		t.Fatalf("ensure shared: %v, %v", shared, err)
	}
	if err := svc.Delete(context.Background(), 7, shared.ID); !isMCPEndpointBadRequest(err) {
		t.Fatalf("deleting the shared endpoint must be rejected, got %v", err)
	}
	if _, err := svc.Get(context.Background(), 7, shared.ID); err != nil {
		t.Fatalf("the shared row must survive a rejected delete: %v", err)
	}
}

func TestDefaultSharedMCPEndpointToolsExcludeAsk(t *testing.T) {
	tools := defaultSharedMCPEndpointTools()
	if len(tools) == 0 {
		t.Fatal("the shared endpoint must ship with tools")
	}
	for _, name := range tools {
		if name == types.MCPEndpointToolAsk {
			t.Fatal("ask is not published by this deployment and must be dropped from the default set")
		}
	}
}

func TestMCPEndpointSharedUniquenessAlsoAppliesToUpdates(t *testing.T) {
	repo := newStubMCPEndpointRepo()
	svc := &mcpEndpointService{repo: repo, cfg: orionEnabledConfig()}

	plain, _, err := svc.Create(context.Background(), 7, &types.MCPEndpoint{
		Name: "personal", Enabled: true, Tools: types.StringArray{types.MCPEndpointToolAsk},
	})
	if err != nil {
		t.Fatalf("create plain: %v", err)
	}
	shared, err := svc.EnsureShared(context.Background(), 7)
	if err != nil || shared == nil {
		t.Fatalf("ensure shared: %v, %v", shared, err)
	}

	// The shared surface is provisioned by the system, so no update may turn
	// another endpoint into it or turn it back into a normal endpoint.
	on := true
	_, err = svc.Update(context.Background(), 7, plain.ID, interfaces.MCPEndpointUpdate{Shared: &on})
	if !isMCPEndpointBadRequest(err) {
		t.Fatalf("promoting an endpoint to shared must be rejected, got %v", err)
	}

	off := false
	_, err = svc.Update(context.Background(), 7, shared.ID, interfaces.MCPEndpointUpdate{Shared: &off})
	if !isMCPEndpointBadRequest(err) {
		t.Fatalf("demoting the shared endpoint must be rejected, got %v", err)
	}
}
