package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

var (
	ErrKBUserGrantNotFound      = errors.New("knowledge base user grant not found")
	ErrKBUserGrantAlreadyExists = errors.New("knowledge base already granted to this user")
)

type kbUserGrantRepository struct {
	db *gorm.DB
}

// NewKBUserGrantRepository constructs the GORM-backed KB user grant repository.
func NewKBUserGrantRepository(db *gorm.DB) interfaces.KBUserGrantRepository {
	return &kbUserGrantRepository{db: db}
}

func (r *kbUserGrantRepository) Create(ctx context.Context, grant *types.KBUserGrant) error {
	return r.db.WithContext(ctx).Create(grant).Error
}

func (r *kbUserGrantRepository) GetByID(ctx context.Context, id string) (*types.KBUserGrant, error) {
	var grant types.KBUserGrant
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&grant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrKBUserGrantNotFound
		}
		return nil, err
	}
	return &grant, nil
}

func (r *kbUserGrantRepository) GetByKBAndUser(ctx context.Context, kbID, userID string) (*types.KBUserGrant, error) {
	var grant types.KBUserGrant
	if err := r.db.WithContext(ctx).
		Where("knowledge_base_id = ? AND user_id = ?", kbID, userID).
		First(&grant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrKBUserGrantNotFound
		}
		return nil, err
	}
	return &grant, nil
}

func (r *kbUserGrantRepository) Update(ctx context.Context, grant *types.KBUserGrant) error {
	return r.db.WithContext(ctx).Model(&types.KBUserGrant{}).
		Where("id = ?", grant.ID).
		Updates(grant).Error
}

func (r *kbUserGrantRepository) Delete(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Where("id = ?", id).Delete(&types.KBUserGrant{}).Error
}

func (r *kbUserGrantRepository) DeleteByKnowledgeBaseID(ctx context.Context, kbID string) error {
	return r.db.WithContext(ctx).
		Where("knowledge_base_id = ?", kbID).
		Delete(&types.KBUserGrant{}).Error
}

func (r *kbUserGrantRepository) DeleteByUserAndTenant(ctx context.Context, userID string, tenantID uint64) error {
	return r.db.WithContext(ctx).
		Where("user_id = ? AND tenant_id = ?", userID, tenantID).
		Delete(&types.KBUserGrant{}).Error
}

func (r *kbUserGrantRepository) ListByKnowledgeBase(ctx context.Context, kbID string) ([]*types.KBUserGrant, error) {
	var grants []*types.KBUserGrant
	err := r.db.WithContext(ctx).
		Where("knowledge_base_id = ?", kbID).
		Order("created_at DESC").
		Find(&grants).Error
	return grants, err
}

func (r *kbUserGrantRepository) ListByUserAndTenant(ctx context.Context, userID string, tenantID uint64) ([]*types.KBUserGrant, error) {
	var grants []*types.KBUserGrant
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND tenant_id = ?", userID, tenantID).
		Find(&grants).Error
	return grants, err
}

func (r *kbUserGrantRepository) CountOwnersByKnowledgeBase(ctx context.Context, kbID string, excludeGrantID string) (int64, error) {
	query := r.db.WithContext(ctx).Model(&types.KBUserGrant{}).
		Where("knowledge_base_id = ? AND role = ?", kbID, types.KBUserRoleOwner)
	if excludeGrantID != "" {
		query = query.Where("id <> ?", excludeGrantID)
	}
	var count int64
	err := query.Count(&count).Error
	return count, err
}

func (r *kbUserGrantRepository) CountByKnowledgeBaseIDs(ctx context.Context, kbIDs []string) (map[string]int64, error) {
	result := make(map[string]int64, len(kbIDs))
	if len(kbIDs) == 0 {
		return result, nil
	}
	type row struct {
		KnowledgeBaseID string `gorm:"column:knowledge_base_id"`
		Count           int64  `gorm:"column:count"`
	}
	var rows []row
	if err := r.db.WithContext(ctx).Model(&types.KBUserGrant{}).
		Select("knowledge_base_id, COUNT(*) as count").
		Where("knowledge_base_id IN ?", kbIDs).
		Group("knowledge_base_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		result[item.KnowledgeBaseID] = item.Count
	}
	return result, nil
}
