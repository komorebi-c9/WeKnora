package access

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// KBUserGrantLookup resolves a caller's explicit KB-level grant inside the
// KB's own tenant. Organization sharing is deliberately not part of it.
type KBUserGrantLookup interface {
	CheckPermission(ctx context.Context, kbID, userID string, tenantID uint64) (types.KBUserRole, bool, error)
}

type kbUserGrantLookupContextKey struct{}

// WithKBUserGrantLookup attaches the request-local grant lookup so service
// layers using KBPermissions see the same decision as HTTP guards.
func WithKBUserGrantLookup(ctx context.Context, lookup KBUserGrantLookup) context.Context {
	return context.WithValue(ctx, kbUserGrantLookupContextKey{}, lookup)
}

// HasKBUserGrantLookup reports whether request-scoped user ACLs are active.
func HasKBUserGrantLookup(ctx context.Context) bool {
	return kbUserGrantLookup(ctx) != nil
}

func kbUserGrantLookup(ctx context.Context) KBUserGrantLookup {
	if ctx == nil {
		return nil
	}
	lookup, _ := ctx.Value(kbUserGrantLookupContextKey{}).(KBUserGrantLookup)
	return lookup
}

func kbUserRoleToOrgRole(role types.KBUserRole) types.OrgMemberRole {
	switch role {
	case types.KBUserRoleOwner:
		return types.OrgRoleAdmin
	case types.KBUserRoleEditor:
		return types.OrgRoleEditor
	case types.KBUserRoleViewer:
		return types.OrgRoleViewer
	default:
		return ""
	}
}

// localKBPermission resolves the caller's permission on a KB owned by the
// caller's tenant. Privileged tenant principals keep their existing reach;
// everyone else needs an explicit grant (or creator ownership).
func localKBPermission(ctx context.Context, caller types.Caller, kb *types.KnowledgeBase) types.OrgMemberRole {
	if kb == nil {
		return ""
	}
	if scope, ok := types.TenantAPIKeyScopeFromContext(ctx); ok && scope.FullAccess {
		return types.OrgRoleAdmin
	}
	if caller.Role.HasPermission(types.TenantRoleAdmin) {
		return types.OrgRoleAdmin
	}
	if caller.UserID != "" && kb.CreatorID != "" && kb.CreatorID == caller.UserID &&
		caller.Role.HasPermission(types.TenantRoleContributor) {
		return types.OrgRoleAdmin
	}
	lookup := kbUserGrantLookup(ctx)
	// A principal without user-level ACL context (background workers, MCP/IM
	// system callers, direct unit tests) keeps the legacy tenant-level reach.
	// HTTP API requests always carry the lookup via middleware.KBUserGrantProvider.
	if lookup == nil || caller.UserID == "" {
		return types.OrgRoleAdmin
	}
	role, ok, err := lookup.CheckPermission(ctx, kb.ID, caller.UserID, caller.TenantID)
	if err != nil || !ok {
		return ""
	}
	return kbUserRoleToOrgRole(role)
}
