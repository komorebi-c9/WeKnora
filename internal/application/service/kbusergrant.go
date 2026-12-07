package service

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

var (
	ErrKBUserGrantNotFound       = errors.New("knowledge base user grant not found")
	ErrKBUserGrantAlreadyExists  = errors.New("knowledge base already granted to this user")
	ErrKBUserGrantInvalidRole    = errors.New("invalid knowledge base user grant role")
	ErrKBUserGrantNotOwner       = errors.New("only the knowledge base owner can manage user grants")
	ErrKBUserGrantTenantMismatch = errors.New("knowledge base does not belong to this tenant")
	ErrKBUserGrantTargetInvalid  = errors.New("target user is not an active member of this tenant")
	ErrKBUserGrantLastOwner      = errors.New("cannot remove the last owner of a knowledge base")
)

// kbUserGrantService implements intra-tenant, per-user KB ACL rules. It never
// touches organization shares; those remain an independent cross-tenant path.
type kbUserGrantService struct {
	grantRepo       interfaces.KBUserGrantRepository
	kbRepo          interfaces.KnowledgeBaseRepository
	memberRepo      interfaces.TenantMemberRepository
	userRepo        interfaces.UserRepository
	audit           interfaces.AuditLogService
	publicByDefault bool
}

func NewKBUserGrantService(
	grantRepo interfaces.KBUserGrantRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	memberRepo interfaces.TenantMemberRepository,
	userRepo interfaces.UserRepository,
	audit interfaces.AuditLogService,
	cfg *config.Config,
) interfaces.KBUserGrantService {
	return &kbUserGrantService{
		grantRepo:       grantRepo,
		kbRepo:          kbRepo,
		memberRepo:      memberRepo,
		userRepo:        userRepo,
		audit:           audit,
		publicByDefault: cfg != nil && cfg.Tenant.IsKBPublicByDefault(),
	}
}

// publicKBRoles returns viewer roles for tenant KBs that have no user grant
// rows when the deployment opted into the public-by-default policy. Callers
// are responsible for checking active membership first.
func (s *kbUserGrantService) publicKBRoles(
	ctx context.Context, tenantID uint64, kbs []*types.KnowledgeBase,
) (map[string]types.KBUserRole, error) {
	result := make(map[string]types.KBUserRole)
	if !s.publicByDefault || len(kbs) == 0 {
		return result, nil
	}
	ids := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		if kb != nil && kb.TenantID == tenantID && kb.ID != "" {
			ids = append(ids, kb.ID)
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	counts, err := s.grantRepo.CountByKnowledgeBaseIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if counts[id] == 0 {
			result[id] = types.KBUserRoleViewer
		}
	}
	return result, nil
}

func kbUserGrantPrivileged(ctx context.Context) bool {
	if types.TenantRoleFromContext(ctx).HasPermission(types.TenantRoleAdmin) {
		return true
	}
	scope, ok := types.TenantAPIKeyScopeFromContext(ctx)
	return ok && scope.FullAccess
}

func (s *kbUserGrantService) activeMember(ctx context.Context, userID string, tenantID uint64) bool {
	if userID == "" || tenantID == 0 {
		return false
	}
	member, err := s.memberRepo.Get(ctx, userID, tenantID)
	if err != nil || member == nil || member.Status != types.TenantMemberStatusActive {
		return false
	}
	user, err := s.userRepo.GetUserByID(ctx, userID)
	return err == nil && user != nil && user.IsActive && user.DeletedAt.Valid == false
}

func (s *kbUserGrantService) ownedKB(ctx context.Context, kbID string, tenantID uint64) (*types.KnowledgeBase, error) {
	kb, err := s.kbRepo.GetKnowledgeBaseByID(ctx, kbID)
	if err != nil {
		return nil, ErrKBNotFound
	}
	if kb == nil || kb.TenantID != tenantID {
		return nil, ErrKBUserGrantTenantMismatch
	}
	return kb, nil
}

func (s *kbUserGrantService) canManage(ctx context.Context, kb *types.KnowledgeBase, actorUserID string) bool {
	if kb == nil || kbUserGrantPrivileged(ctx) {
		return kb != nil
	}
	if actorUserID == "" {
		actorUserID = types.CallerFromContext(ctx).UserID
	}
	if actorUserID == "" {
		return false
	}
	if kb.CreatorID != "" && kb.CreatorID == actorUserID &&
		types.TenantRoleFromContext(ctx).HasPermission(types.TenantRoleContributor) {
		return true
	}
	role, ok, err := s.CheckPermission(ctx, kb.ID, actorUserID, kb.TenantID)
	return err == nil && ok && role == types.KBUserRoleOwner
}

func (s *kbUserGrantService) ensureOwnerRemains(
	ctx context.Context, kb *types.KnowledgeBase, grant *types.KBUserGrant, next types.KBUserRole,
) error {
	if grant == nil || grant.Role != types.KBUserRoleOwner || next == types.KBUserRoleOwner {
		return nil
	}
	if s.activeMember(ctx, kb.CreatorID, kb.TenantID) {
		return nil
	}
	count, err := s.grantRepo.CountOwnersByKnowledgeBase(ctx, kb.ID, grant.ID)
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrKBUserGrantLastOwner
	}
	return nil
}

func (s *kbUserGrantService) Grant(
	ctx context.Context, kbID, targetUserID string, role types.KBUserRole, actorUserID string, tenantID uint64,
) (*types.KBUserGrant, error) {
	if !role.IsValid() {
		return nil, ErrKBUserGrantInvalidRole
	}
	kb, err := s.ownedKB(ctx, kbID, tenantID)
	if err != nil {
		return nil, err
	}
	if !s.canManage(ctx, kb, actorUserID) {
		return nil, ErrKBUserGrantNotOwner
	}
	if !s.activeMember(ctx, targetUserID, tenantID) {
		return nil, ErrKBUserGrantTargetInvalid
	}

	existing, err := s.grantRepo.GetByKBAndUser(ctx, kbID, targetUserID)
	switch {
	case err == nil:
		if err := s.ensureOwnerRemains(ctx, kb, existing, role); err != nil {
			return nil, err
		}
		existing.Role = role
		existing.GrantedByUserID = actorUserID
		existing.UpdatedAt = time.Now()
		if err := s.grantRepo.Update(ctx, existing); err != nil {
			return nil, err
		}
		recordKBActivity(ctx, s.audit, tenantID, kbID, types.AuditActionKBUserGrantChanged,
			"knowledge_base_user_grant", existing.ID, types.AuditOutcomeSuccess,
			map[string]any{"user_id": targetUserID, "role": role})
		return existing, nil
	case errors.Is(err, repository.ErrKBUserGrantNotFound):
		// create below
	default:
		return nil, err
	}

	grant := &types.KBUserGrant{
		ID:              uuid.New().String(),
		KnowledgeBaseID: kbID,
		TenantID:        tenantID,
		UserID:          targetUserID,
		Role:            role,
		GrantedByUserID: actorUserID,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	if err := s.grantRepo.Create(ctx, grant); err != nil {
		return nil, err
	}
	recordKBActivity(ctx, s.audit, tenantID, kbID, types.AuditActionKBUserGrantAdded,
		"knowledge_base_user_grant", grant.ID, types.AuditOutcomeSuccess,
		map[string]any{"user_id": targetUserID, "role": role})
	return grant, nil
}

func (s *kbUserGrantService) UpdatePermission(
	ctx context.Context, grantID string, role types.KBUserRole, actorUserID string, tenantID uint64,
) error {
	if !role.IsValid() {
		return ErrKBUserGrantInvalidRole
	}
	grant, err := s.grantRepo.GetByID(ctx, grantID)
	if err != nil {
		if errors.Is(err, repository.ErrKBUserGrantNotFound) {
			return ErrKBUserGrantNotFound
		}
		return err
	}
	kb, err := s.ownedKB(ctx, grant.KnowledgeBaseID, tenantID)
	if err != nil {
		return err
	}
	if !s.canManage(ctx, kb, actorUserID) {
		return ErrKBUserGrantNotOwner
	}
	if err := s.ensureOwnerRemains(ctx, kb, grant, role); err != nil {
		return err
	}
	grant.Role = role
	grant.UpdatedAt = time.Now()
	if err := s.grantRepo.Update(ctx, grant); err != nil {
		return err
	}
	recordKBActivity(ctx, s.audit, tenantID, kb.ID, types.AuditActionKBUserGrantChanged,
		"knowledge_base_user_grant", grant.ID, types.AuditOutcomeSuccess,
		map[string]any{"user_id": grant.UserID, "role": role})
	return nil
}

func (s *kbUserGrantService) Revoke(ctx context.Context, grantID string, actorUserID string, tenantID uint64) error {
	grant, err := s.grantRepo.GetByID(ctx, grantID)
	if err != nil {
		if errors.Is(err, repository.ErrKBUserGrantNotFound) {
			return ErrKBUserGrantNotFound
		}
		return err
	}
	kb, err := s.ownedKB(ctx, grant.KnowledgeBaseID, tenantID)
	if err != nil {
		return err
	}
	if !s.canManage(ctx, kb, actorUserID) {
		return ErrKBUserGrantNotOwner
	}
	if err := s.ensureOwnerRemains(ctx, kb, grant, ""); err != nil {
		return err
	}
	if err := s.grantRepo.Delete(ctx, grantID); err != nil {
		return err
	}
	recordKBActivity(ctx, s.audit, tenantID, kb.ID, types.AuditActionKBUserGrantRemoved,
		"knowledge_base_user_grant", grant.ID, types.AuditOutcomeSuccess,
		map[string]any{"user_id": grant.UserID, "role": grant.Role})
	return nil
}

func (s *kbUserGrantService) ListByKnowledgeBase(
	ctx context.Context, kbID string, actorUserID string, tenantID uint64,
) ([]*types.KBUserGrantResponse, error) {
	kb, err := s.ownedKB(ctx, kbID, tenantID)
	if err != nil {
		return nil, err
	}
	if !s.canManage(ctx, kb, actorUserID) {
		return nil, ErrKBUserGrantNotOwner
	}
	grants, err := s.grantRepo.ListByKnowledgeBase(ctx, kbID)
	if err != nil {
		return nil, err
	}
	userIDs := make([]string, 0, len(grants)*2)
	for _, grant := range grants {
		userIDs = append(userIDs, grant.UserID)
		if grant.GrantedByUserID != "" {
			userIDs = append(userIDs, grant.GrantedByUserID)
		}
	}
	users, err := s.userRepo.GetUsersByIDs(ctx, userIDs)
	if err != nil {
		logger.Warnf(ctx, "failed to resolve KB grant users: %v", err)
		users = make(map[string]*types.User)
	}
	result := make([]*types.KBUserGrantResponse, 0, len(grants))
	for _, grant := range grants {
		item := &types.KBUserGrantResponse{
			ID:              grant.ID,
			KnowledgeBaseID: grant.KnowledgeBaseID,
			UserID:          grant.UserID,
			Role:            grant.Role,
			GrantedByUserID: grant.GrantedByUserID,
			CreatedAt:       grant.CreatedAt,
		}
		if user := users[grant.UserID]; user != nil {
			item.Username = user.Username
			item.Email = user.Email
			item.Avatar = user.Avatar
		}
		if user := users[grant.GrantedByUserID]; user != nil {
			item.GrantedByUsername = user.Username
		}
		result = append(result, item)
	}
	return result, nil
}

func (s *kbUserGrantService) CheckPermission(
	ctx context.Context, kbID, userID string, tenantID uint64,
) (types.KBUserRole, bool, error) {
	if kbID == "" || userID == "" || tenantID == 0 || !s.activeMember(ctx, userID, tenantID) {
		return "", false, nil
	}
	grant, err := s.grantRepo.GetByKBAndUser(ctx, kbID, userID)
	switch {
	case err == nil:
		return grant.Role, true, nil
	case !errors.Is(err, repository.ErrKBUserGrantNotFound):
		return "", false, err
	}
	kb, err := s.kbRepo.GetKnowledgeBaseByID(ctx, kbID)
	if err != nil || kb == nil || kb.TenantID != tenantID {
		return "", false, nil
	}
	if kb.CreatorID != "" && kb.CreatorID == userID {
		return types.KBUserRoleOwner, true, nil
	}
	if s.publicByDefault {
		roles, err := s.publicKBRoles(ctx, tenantID, []*types.KnowledgeBase{kb})
		if err != nil {
			return "", false, err
		}
		if role, ok := roles[kbID]; ok {
			return role, true, nil
		}
	}
	return "", false, nil
}

func (s *kbUserGrantService) PermissionsByKnowledgeBaseIDs(
	ctx context.Context, userID string, tenantID uint64, kbIDs []string,
) (map[string]types.KBUserRole, error) {
	result := make(map[string]types.KBUserRole)
	if len(kbIDs) == 0 || userID == "" || tenantID == 0 {
		return result, nil
	}
	grants, err := s.grantRepo.ListByUserAndTenant(ctx, userID, tenantID)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(kbIDs))
	for _, id := range kbIDs {
		wanted[id] = struct{}{}
	}
	for _, grant := range grants {
		if _, ok := wanted[grant.KnowledgeBaseID]; ok {
			result[grant.KnowledgeBaseID] = grant.Role
		}
	}
	if !s.activeMember(ctx, userID, tenantID) {
		return make(map[string]types.KBUserRole), nil
	}
	// Creators are implicit owners even on KBs predating the grant backfill.
	kbs, err := s.kbRepo.GetKnowledgeBaseByIDs(ctx, kbIDs)
	if err != nil {
		logger.Warnf(ctx, "failed to resolve KB creators for user grants: %v", err)
		return result, nil
	}
	for _, kb := range kbs {
		if kb != nil && kb.CreatorID == userID && kb.TenantID == tenantID {
			result[kb.ID] = types.KBUserRoleOwner
		}
	}
	if s.publicByDefault {
		public, err := s.publicKBRoles(ctx, tenantID, kbs)
		if err != nil {
			logger.Warnf(ctx, "failed to resolve public KBs for user grants: %v", err)
			return result, nil
		}
		for id, role := range public {
			if _, ok := result[id]; !ok {
				result[id] = role
			}
		}
	}
	return result, nil
}

func (s *kbUserGrantService) VisibleKnowledgeBaseIDs(
	ctx context.Context, userID string, tenantID uint64,
) (map[string]types.KBUserRole, error) {
	grants, err := s.grantRepo.ListByUserAndTenant(ctx, userID, tenantID)
	if err != nil {
		return nil, err
	}
	result := make(map[string]types.KBUserRole, len(grants))
	if !s.activeMember(ctx, userID, tenantID) {
		return result, nil
	}
	for _, grant := range grants {
		result[grant.KnowledgeBaseID] = grant.Role
	}
	if s.publicByDefault {
		kbs, err := s.kbRepo.ListKnowledgeBasesByTenantID(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		public, err := s.publicKBRoles(ctx, tenantID, kbs)
		if err != nil {
			return nil, err
		}
		for id, role := range public {
			if _, ok := result[id]; !ok {
				result[id] = role
			}
		}
	}
	return result, nil
}

// PublicKnowledgeBaseIDs reports which of the supplied KBs are publicly
// readable under the current policy. It returns no IDs in strict mode.
func (s *kbUserGrantService) PublicKnowledgeBaseIDs(
	ctx context.Context, userID string, tenantID uint64, kbIDs []string,
) (map[string]bool, error) {
	result := make(map[string]bool)
	if !s.publicByDefault || userID == "" || tenantID == 0 || len(kbIDs) == 0 ||
		!s.activeMember(ctx, userID, tenantID) {
		return result, nil
	}
	kbs, err := s.kbRepo.GetKnowledgeBaseByIDs(ctx, kbIDs)
	if err != nil {
		return nil, err
	}
	roles, err := s.publicKBRoles(ctx, tenantID, kbs)
	if err != nil {
		return nil, err
	}
	for id := range roles {
		result[id] = true
	}
	return result, nil
}

func (s *kbUserGrantService) CountByKnowledgeBaseIDs(ctx context.Context, kbIDs []string) (map[string]int64, error) {
	return s.grantRepo.CountByKnowledgeBaseIDs(ctx, kbIDs)
}

func (s *kbUserGrantService) DeleteByKnowledgeBaseID(ctx context.Context, kbID string) error {
	return s.grantRepo.DeleteByKnowledgeBaseID(ctx, kbID)
}

func (s *kbUserGrantService) DeleteByUserAndTenant(ctx context.Context, userID string, tenantID uint64) error {
	return s.grantRepo.DeleteByUserAndTenant(ctx, userID, tenantID)
}
