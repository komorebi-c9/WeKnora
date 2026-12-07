package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// KBUserGrantRepository stores per-user knowledge base grants. Rows are soft
// deleted; list/check methods must only consider active rows.
type KBUserGrantRepository interface {
	Create(ctx context.Context, grant *types.KBUserGrant) error
	GetByID(ctx context.Context, id string) (*types.KBUserGrant, error)
	GetByKBAndUser(ctx context.Context, kbID, userID string) (*types.KBUserGrant, error)
	Update(ctx context.Context, grant *types.KBUserGrant) error
	Delete(ctx context.Context, id string) error
	DeleteByKnowledgeBaseID(ctx context.Context, kbID string) error
	DeleteByUserAndTenant(ctx context.Context, userID string, tenantID uint64) error

	ListByKnowledgeBase(ctx context.Context, kbID string) ([]*types.KBUserGrant, error)
	ListByUserAndTenant(ctx context.Context, userID string, tenantID uint64) ([]*types.KBUserGrant, error)
	CountOwnersByKnowledgeBase(ctx context.Context, kbID string, excludeGrantID string) (int64, error)
	CountByKnowledgeBaseIDs(ctx context.Context, kbIDs []string) (map[string]int64, error)
}

// KBUserGrantService owns authorization and lifecycle rules for KB user
// grants. Organization sharing remains a separate service.
type KBUserGrantService interface {
	Grant(ctx context.Context, kbID, targetUserID string, role types.KBUserRole, actorUserID string, tenantID uint64) (*types.KBUserGrant, error)
	UpdatePermission(ctx context.Context, grantID string, role types.KBUserRole, actorUserID string, tenantID uint64) error
	Revoke(ctx context.Context, grantID string, actorUserID string, tenantID uint64) error

	ListByKnowledgeBase(ctx context.Context, kbID string, actorUserID string, tenantID uint64) ([]*types.KBUserGrantResponse, error)
	CheckPermission(ctx context.Context, kbID, userID string, tenantID uint64) (types.KBUserRole, bool, error)
	PermissionsByKnowledgeBaseIDs(ctx context.Context, userID string, tenantID uint64, kbIDs []string) (map[string]types.KBUserRole, error)
	VisibleKnowledgeBaseIDs(ctx context.Context, userID string, tenantID uint64) (map[string]types.KBUserRole, error)
	PublicKnowledgeBaseIDs(ctx context.Context, userID string, tenantID uint64, kbIDs []string) (map[string]bool, error)
	CountByKnowledgeBaseIDs(ctx context.Context, kbIDs []string) (map[string]int64, error)
	DeleteByKnowledgeBaseID(ctx context.Context, kbID string) error
	DeleteByUserAndTenant(ctx context.Context, userID string, tenantID uint64) error
}
