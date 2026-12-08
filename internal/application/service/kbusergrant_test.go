package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type kbGrantFixture struct {
	db  *gorm.DB
	svc interface {
		Grant(context.Context, string, string, types.KBUserRole, string, uint64) (*types.KBUserGrant, error)
		UpdatePermission(context.Context, string, types.KBUserRole, string, uint64) error
		Revoke(context.Context, string, string, uint64) error
		CheckPermission(context.Context, string, string, uint64) (types.KBUserRole, bool, error)
		PermissionsByKnowledgeBaseIDs(context.Context, string, uint64, []string) (map[string]types.KBUserRole, error)
		VisibleKnowledgeBaseIDs(context.Context, string, uint64) (map[string]types.KBUserRole, error)
		PublicKnowledgeBaseIDs(context.Context, string, uint64, []string) (map[string]bool, error)
		ListByKnowledgeBase(context.Context, string, string, uint64) ([]*types.KBUserGrantResponse, error)
		DeleteByKnowledgeBaseID(context.Context, string) error
	}
}

func newKBGrantFixture(t *testing.T, cfg *config.Config) *kbGrantFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.KnowledgeBase{}, &types.KBUserGrant{}, &types.User{}, &types.TenantMember{},
	))

	kbRepo := repository.NewKnowledgeBaseRepository(db)
	svc := NewKBUserGrantService(
		repository.NewKBUserGrantRepository(db),
		kbRepo,
		repository.NewTenantMemberRepository(db),
		repository.NewUserRepository(db),
		nil,
		cfg,
	)
	return &kbGrantFixture{db: db, svc: svc}
}

func (f *kbGrantFixture) seed(t *testing.T, creatorID string) {
	t.Helper()
	for _, userID := range []string{"owner", "target"} {
		require.NoError(t, f.db.Create(&types.User{
			ID:           userID,
			Username:     userID,
			Email:        userID + "@example.com",
			PasswordHash: "hash",
			TenantID:     7,
			IsActive:     true,
		}).Error)
		require.NoError(t, f.db.Create(&types.TenantMember{
			UserID:   userID,
			TenantID: 7,
			Role:     types.TenantRoleContributor,
			Status:   types.TenantMemberStatusActive,
		}).Error)
	}
	require.NoError(t, f.db.Create(&types.KnowledgeBase{
		ID:                    "kb",
		Name:                  "KB",
		TenantID:              7,
		CreatorID:             creatorID,
		EmbeddingModelID:      "embed",
		SummaryModelID:        "summary",
		ChunkingConfig:        types.ChunkingConfig{ChunkSize: 512},
		ImageProcessingConfig: types.ImageProcessingConfig{},
	}).Error)
}

func grantContext() context.Context {
	ctx := context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleContributor)
	return types.WithCaller(ctx, types.Caller{TenantID: 7, UserID: "owner", Role: types.TenantRoleContributor})
}

func TestKBUserGrantLifecycle(t *testing.T) {
	f := newKBGrantFixture(t, strictGrantConfig())
	f.seed(t, "owner")
	ctx := grantContext()

	grant, err := f.svc.Grant(ctx, "kb", "target", types.KBUserRoleViewer, "owner", 7)
	require.NoError(t, err)
	role, ok, err := f.svc.CheckPermission(ctx, "kb", "target", 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, types.KBUserRoleViewer, role)

	require.NoError(t, f.svc.UpdatePermission(ctx, grant.ID, types.KBUserRoleEditor, "owner", 7))
	role, _, err = f.svc.CheckPermission(ctx, "kb", "target", 7)
	require.NoError(t, err)
	require.Equal(t, types.KBUserRoleEditor, role)

	require.NoError(t, f.svc.UpdatePermission(ctx, grant.ID, types.KBUserRoleOwner, "owner", 7))
	role, _, err = f.svc.CheckPermission(ctx, "kb", "target", 7)
	require.NoError(t, err)
	require.Equal(t, types.KBUserRoleOwner, role)

	require.NoError(t, f.svc.Revoke(ctx, grant.ID, "owner", 7))
	_, ok, err = f.svc.CheckPermission(ctx, "kb", "target", 7)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestKBUserGrantRejectsNonMemberAndProtectsLastOwner(t *testing.T) {
	f := newKBGrantFixture(t, strictGrantConfig())
	f.seed(t, "owner")
	ctx := grantContext()

	_, err := f.svc.Grant(ctx, "kb", "stranger", types.KBUserRoleViewer, "owner", 7)
	require.ErrorIs(t, err, ErrKBUserGrantTargetInvalid)

	require.NoError(t, f.db.Model(&types.KnowledgeBase{}).Where("id = ?", "kb").Update("creator_id", "").Error)
	adminCtx := context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleAdmin)
	adminCtx = types.WithCaller(adminCtx, types.Caller{TenantID: 7, UserID: "owner", Role: types.TenantRoleAdmin})
	grant, err := f.svc.Grant(adminCtx, "kb", "target", types.KBUserRoleOwner, "owner", 7)
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.Revoke(adminCtx, grant.ID, "owner", 7), ErrKBUserGrantLastOwner)
}

// A tenant Viewer granted "owner" manages this KB (including granting
// others) exactly like its creator, without gaining tenant-level rights.
func TestKBUserGrantViewerOwnerCanManage(t *testing.T) {
	f := newKBGrantFixture(t, strictGrantConfig())
	f.seed(t, "owner")

	adminCtx := types.WithCaller(
		context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleAdmin),
		types.Caller{TenantID: 7, UserID: "owner", Role: types.TenantRoleAdmin},
	)
	_, err := f.svc.Grant(adminCtx, "kb", "target", types.KBUserRoleOwner, "owner", 7)
	require.NoError(t, err)

	viewerCtx := types.WithCaller(
		context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleViewer),
		types.Caller{TenantID: 7, UserID: "target", Role: types.TenantRoleViewer},
	)
	role, ok, err := f.svc.CheckPermission(viewerCtx, "kb", "target", 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, types.KBUserRoleOwner, role)

	_, err = f.svc.Grant(viewerCtx, "kb", "viewer-owner", types.KBUserRoleViewer, "target", 7)
	require.ErrorIs(t, err, ErrKBUserGrantTargetInvalid)

	require.NoError(t, f.db.Create(&types.User{
		ID: "viewer-owner", Username: "viewer-owner", Email: "viewer-owner@example.com",
		PasswordHash: "hash", TenantID: 7, IsActive: true,
	}).Error)
	require.NoError(t, f.db.Create(&types.TenantMember{
		UserID: "viewer-owner", TenantID: 7,
		Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive,
	}).Error)
	_, err = f.svc.Grant(viewerCtx, "kb", "viewer-owner", types.KBUserRoleViewer, "target", 7)
	require.NoError(t, err)

	grants, err := f.svc.ListByKnowledgeBase(adminCtx, "kb", "owner", 7)
	require.NoError(t, err)
	require.Len(t, grants, 2)

	require.NoError(t, f.svc.DeleteByKnowledgeBaseID(adminCtx, "kb"))
	grants, err = f.svc.ListByKnowledgeBase(adminCtx, "kb", "owner", 7)
	require.NoError(t, err)
	require.Empty(t, grants, "deleting a KB must cascade its user grants")
}

func strictGrantConfig() *config.Config {
	return &config.Config{Tenant: &config.TenantConfig{KBGrantPolicy: config.KBGrantPolicyStrict}}
}

func publicGrantConfig() *config.Config {
	return &config.Config{Tenant: &config.TenantConfig{KBGrantPolicy: config.KBGrantPolicyPublic}}
}

func grantMemberContext(userID string) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleContributor)
	return types.WithCaller(ctx, types.Caller{TenantID: 7, UserID: userID, Role: types.TenantRoleContributor})
}

func (f *kbGrantFixture) addMember(t *testing.T, userID string) {
	t.Helper()
	require.NoError(t, f.db.Create(&types.User{
		ID: userID, Username: userID, Email: userID + "@example.com",
		PasswordHash: "hash", TenantID: 7, IsActive: true,
	}).Error)
	require.NoError(t, f.db.Create(&types.TenantMember{
		UserID: userID, TenantID: 7,
		Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}).Error)
}

func TestKBGrantPolicyStrictKeepsNoGrantHidden(t *testing.T) {
	f := newKBGrantFixture(t, strictGrantConfig())
	f.seed(t, "owner")

	_, ok, err := f.svc.CheckPermission(grantMemberContext("target"), "kb", "target", 7)
	require.NoError(t, err)
	require.False(t, ok, "strict policy must keep the original explicit-grant rule")
}

func TestKBGrantPolicyPublicMakesGrantlessKBVisible(t *testing.T) {
	f := newKBGrantFixture(t, publicGrantConfig())
	f.seed(t, "owner")
	ctx := grantMemberContext("target")

	role, ok, err := f.svc.CheckPermission(ctx, "kb", "target", 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, types.KBUserRoleViewer, role)

	role, ok, err = f.svc.CheckPermission(ctx, "kb", "owner", 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, types.KBUserRoleOwner, role, "creator stays owner under public policy")

	_, ok, err = f.svc.CheckPermission(ctx, "kb", "stranger", 7)
	require.NoError(t, err)
	require.False(t, ok, "inactive/non-member users must not gain public visibility")

	roles, err := f.svc.PermissionsByKnowledgeBaseIDs(ctx, "target", 7, []string{"kb"})
	require.NoError(t, err)
	require.Equal(t, map[string]types.KBUserRole{"kb": types.KBUserRoleViewer}, roles)

	visible, err := f.svc.VisibleKnowledgeBaseIDs(ctx, "target", 7)
	require.NoError(t, err)
	require.Equal(t, types.KBUserRoleViewer, visible["kb"])

	publicIDs, err := f.svc.PublicKnowledgeBaseIDs(ctx, "target", 7, []string{"kb"})
	require.NoError(t, err)
	require.True(t, publicIDs["kb"])
}

func TestKBGrantPolicyPublicRestrictsAfterFirstGrant(t *testing.T) {
	f := newKBGrantFixture(t, publicGrantConfig())
	f.seed(t, "owner")
	f.addMember(t, "other")

	adminCtx := types.WithCaller(
		context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleAdmin),
		types.Caller{TenantID: 7, UserID: "owner", Role: types.TenantRoleAdmin},
	)
	_, err := f.svc.Grant(adminCtx, "kb", "target", types.KBUserRoleEditor, "owner", 7)
	require.NoError(t, err)

	role, ok, err := f.svc.CheckPermission(grantMemberContext("target"), "kb", "target", 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, types.KBUserRoleEditor, role, "explicit editor grant wins over public viewer")

	_, ok, err = f.svc.CheckPermission(grantMemberContext("other"), "kb", "other", 7)
	require.NoError(t, err)
	require.False(t, ok, "any grant row makes the KB restricted to creator and grantees")

	publicIDs, err := f.svc.PublicKnowledgeBaseIDs(grantMemberContext("other"), "other", 7, []string{"kb"})
	require.NoError(t, err)
	require.False(t, publicIDs["kb"])
}

func TestKBGrantPolicyPublicCreatorCanGrantSelfOwner(t *testing.T) {
	f := newKBGrantFixture(t, publicGrantConfig())
	f.seed(t, "owner")
	f.addMember(t, "other")

	grant, err := f.svc.Grant(grantContext(), "kb", "owner", types.KBUserRoleOwner, "owner", 7)
	require.NoError(t, err)
	require.Equal(t, "owner", grant.UserID)
	require.Equal(t, types.KBUserRoleOwner, grant.Role)

	role, ok, err := f.svc.CheckPermission(grantContext(), "kb", "owner", 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, types.KBUserRoleOwner, role)

	_, ok, err = f.svc.CheckPermission(grantMemberContext("other"), "kb", "other", 7)
	require.NoError(t, err)
	require.False(t, ok, "a self-owner grant makes the KB private to its creator")
}
