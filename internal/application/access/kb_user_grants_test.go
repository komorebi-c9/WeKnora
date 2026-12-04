package access

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type stubKBUserGrantLookup struct {
	role types.KBUserRole
	ok   bool
}

func (s stubKBUserGrantLookup) CheckPermission(context.Context, string, string, uint64) (types.KBUserRole, bool, error) {
	return s.role, s.ok, nil
}

func TestResolveKBUsesIntraTenantUserGrant(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb", TenantID: 7, CreatorID: "creator"}
	caller := types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleViewer}
	request := KBRequest{Caller: caller}

	viewerCtx := WithKBUserGrantLookup(context.Background(), stubKBUserGrantLookup{role: types.KBUserRoleViewer, ok: true})
	grant, err := ResolveKB(viewerCtx, request, kb, types.OrgRoleViewer, nil, nil)
	require.NoError(t, err)
	require.Equal(t, types.OrgRoleViewer, grant.Permission)

	_, err = ResolveKB(viewerCtx, request, kb, types.OrgRoleEditor, nil, nil)
	require.ErrorIs(t, err, ErrForbidden)

	editorCtx := WithKBUserGrantLookup(context.Background(), stubKBUserGrantLookup{role: types.KBUserRoleEditor, ok: true})
	grant, err = ResolveKB(editorCtx, request, kb, types.OrgRoleEditor, nil, nil)
	require.NoError(t, err)
	require.Equal(t, types.OrgRoleEditor, grant.Permission)

	ownerCtx := WithKBUserGrantLookup(context.Background(), stubKBUserGrantLookup{role: types.KBUserRoleOwner, ok: true})
	grant, err = ResolveKB(ownerCtx, request, kb, types.OrgRoleAdmin, nil, nil)
	require.NoError(t, err)
	require.Equal(t, types.OrgRoleAdmin, grant.Permission)

	noGrantCtx := WithKBUserGrantLookup(context.Background(), stubKBUserGrantLookup{})
	_, err = ResolveKB(noGrantCtx, request, kb, types.OrgRoleViewer, nil, nil)
	require.ErrorIs(t, err, ErrForbidden)
}

func TestResolveKBLegacyContextWithoutGrantLookup(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb", TenantID: 7, CreatorID: "creator"}
	caller := types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleViewer}
	grant, err := ResolveKB(context.Background(), KBRequest{Caller: caller}, kb, types.OrgRoleAdmin, nil, nil)
	require.NoError(t, err)
	require.Equal(t, types.OrgRoleAdmin, grant.Permission)
}

// TestLocalKBPermissionMatrix pins the same-tenant permission sources that
// feed ResolveKB, KBPermissions.Check and the service read/write checks:
// tenant Admin, full-access API key, KB creator, owner/editor/viewer grants,
// and a member with no grant at all.
func TestLocalKBPermissionMatrix(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb", TenantID: 7, CreatorID: "creator"}
	apiKeyCtx := types.WithTenantAPIKeyScope(
		types.WithCaller(context.Background(), types.Caller{TenantID: 7, UserID: "api-key", Role: types.TenantRoleViewer}),
		types.TenantAPIKeyScope{FullAccess: true},
	)

	cases := []struct {
		name   string
		ctx    context.Context
		caller types.Caller
		grant  stubKBUserGrantLookup
		want   types.OrgMemberRole
	}{
		{
			name:   "tenant admin",
			caller: types.Caller{TenantID: 7, UserID: "admin", Role: types.TenantRoleAdmin},
			want:   types.OrgRoleAdmin,
		},
		{
			name: "full-access api key",
			ctx:  apiKeyCtx,
			want: types.OrgRoleAdmin,
		},
		{
			name:   "contributor creator",
			caller: types.Caller{TenantID: 7, UserID: "creator", Role: types.TenantRoleContributor},
			want:   types.OrgRoleAdmin,
		},
		{
			name:   "owner grant",
			caller: types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleViewer},
			grant:  stubKBUserGrantLookup{role: types.KBUserRoleOwner, ok: true},
			want:   types.OrgRoleAdmin,
		},
		{
			name:   "editor grant",
			caller: types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleViewer},
			grant:  stubKBUserGrantLookup{role: types.KBUserRoleEditor, ok: true},
			want:   types.OrgRoleEditor,
		},
		{
			name:   "viewer grant",
			caller: types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleViewer},
			grant:  stubKBUserGrantLookup{role: types.KBUserRoleViewer, ok: true},
			want:   types.OrgRoleViewer,
		},
		{
			name:   "member without grant",
			caller: types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleContributor},
			grant:  stubKBUserGrantLookup{},
			want:   "",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
				if tt.caller.TenantID != 0 || tt.caller.UserID != "" {
					ctx = types.WithCaller(ctx, tt.caller)
				}
				ctx = WithKBUserGrantLookup(ctx, tt.grant)
			}
			caller := types.CallerFromContext(ctx)
			if caller.UserID == "" {
				caller = tt.caller
			}
			require.Equal(t, tt.want, localKBPermission(ctx, caller, kb))
		})
	}
}

// A same-tenant member without a grant keeps the shared-agent read-only
// fallback: ResolveKB may still authorize Viewer, but never Editor.
func TestResolveKBSharedAgentFallbackSurvivesUserGrants(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb", TenantID: 7, CreatorID: "creator"}
	caller := types.Caller{TenantID: 7, UserID: "member", Role: types.TenantRoleViewer}
	ctx := WithKBUserGrantLookup(context.Background(), stubKBUserGrantLookup{})
	agents := &agentLookup{any: true}

	grant, err := ResolveKB(ctx, KBRequest{Caller: caller}, kb, types.OrgRoleViewer, nil, agents)
	require.NoError(t, err)
	require.Equal(t, types.OrgRoleViewer, grant.Permission)

	_, err = ResolveKB(ctx, KBRequest{Caller: caller}, kb, types.OrgRoleEditor, nil, agents)
	require.ErrorIs(t, err, ErrForbidden)
}
