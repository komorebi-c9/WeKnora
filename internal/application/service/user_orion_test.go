package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ---- fakes -----------------------------------------------------------------

type orionUserRepo struct {
	interfaces.UserRepository
	byID    map[string]*types.User
	byName  map[string]*types.User
	byEmail map[string]*types.User
}

func newOrionUserRepo() *orionUserRepo {
	return &orionUserRepo{
		byID:    map[string]*types.User{},
		byName:  map[string]*types.User{},
		byEmail: map[string]*types.User{},
	}
}

func (r *orionUserRepo) GetUserByID(_ context.Context, id string) (*types.User, error) {
	return r.byID[id], nil
}

func (r *orionUserRepo) GetUserByUsername(_ context.Context, name string) (*types.User, error) {
	return r.byName[name], nil
}

func (r *orionUserRepo) GetUserByEmail(_ context.Context, email string) (*types.User, error) {
	return r.byEmail[email], nil
}

func (r *orionUserRepo) CreateUser(_ context.Context, user *types.User) error {
	if _, exists := r.byID[user.ID]; exists {
		return fmt.Errorf("duplicate user %s", user.ID)
	}
	r.byID[user.ID] = user
	r.byName[user.Username] = user
	r.byEmail[user.Email] = user
	return nil
}

func (r *orionUserRepo) DeleteUser(_ context.Context, id string) error {
	user, ok := r.byID[id]
	if !ok {
		return nil
	}
	delete(r.byID, id)
	delete(r.byName, user.Username)
	delete(r.byEmail, user.Email)
	return nil
}

func (r *orionUserRepo) UpdateUser(_ context.Context, user *types.User) error {
	if _, exists := r.byID[user.ID]; !exists {
		return fmt.Errorf("user %s not found", user.ID)
	}
	delete(r.byName, r.byID[user.ID].Username)
	delete(r.byEmail, r.byID[user.ID].Email)
	r.byID[user.ID] = user
	r.byName[user.Username] = user
	r.byEmail[user.Email] = user
	return nil
}

// orionTenantService mirrors the production contract: a caller-supplied id is
// persisted as-is (Orion org id), otherwise the tenants sequence starting at
// 10000 assigns one.
type orionTenantService struct {
	interfaces.TenantService
	tenants map[uint64]*types.Tenant
	nextID  uint64
	created int
	deleted []uint64
}

func newOrionTenantService() *orionTenantService {
	return &orionTenantService{tenants: map[uint64]*types.Tenant{}, nextID: 10000}
}

func (s *orionTenantService) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if tenant, ok := s.tenants[id]; ok {
		return tenant, nil
	}
	return nil, apprepo.ErrTenantNotFound
}

func (s *orionTenantService) GetTenantsByIDs(_ context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	out := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		if tenant, ok := s.tenants[id]; ok {
			out[id] = tenant
		}
	}
	return out, nil
}

func (s *orionTenantService) CreateTenant(_ context.Context, tenant *types.Tenant) (*types.Tenant, error) {
	id := tenant.ID
	if id == 0 {
		id = s.nextID
		s.nextID++
	} else if _, exists := s.tenants[id]; exists {
		return nil, fmt.Errorf("duplicate tenant %d", id)
	}
	tenant.ID = id
	s.tenants[id] = tenant
	s.created++
	return tenant, nil
}

func (s *orionTenantService) DeleteTenant(_ context.Context, id uint64) error {
	s.deleted = append(s.deleted, id)
	delete(s.tenants, id)
	return nil
}

type orionMemberService struct {
	interfaces.TenantMemberService
	members   []*types.TenantMember
	ownerFail error
}

func (s *orionMemberService) GetMembership(
	_ context.Context, userID string, tenantID uint64,
) (*types.TenantMember, error) {
	for _, m := range s.members {
		if m.UserID == userID && m.TenantID == tenantID {
			return m, nil
		}
	}
	return nil, nil
}

// AddMember mirrors the production contract: a new active row, or a conflict
// if the (user, tenant) pair already has one.
func (s *orionMemberService) AddMember(
	_ context.Context, userID string, tenantID uint64, role types.TenantRole, _ *string,
) (*types.TenantMember, error) {
	if s.ownerFail != nil {
		return nil, s.ownerFail
	}
	if existing, _ := s.GetMembership(context.Background(), userID, tenantID); existing != nil {
		return nil, ErrMembershipAlreadyExists
	}
	member := &types.TenantMember{UserID: userID, TenantID: tenantID, Role: role, Status: "active"}
	s.members = append(s.members, member)
	return member, nil
}

func (s *orionMemberService) HasAnyMembers(_ context.Context, tenantID uint64) (bool, error) {
	for _, m := range s.members {
		if m.TenantID == tenantID {
			return true, nil
		}
	}
	return false, nil
}

// EnsureOwner mirrors the production contract: idempotent, and an existing row
// keeps its role.
func (s *orionMemberService) EnsureOwner(
	_ context.Context, userID string, tenantID uint64,
) (*types.TenantMember, error) {
	if s.ownerFail != nil {
		return nil, s.ownerFail
	}
	if existing, _ := s.GetMembership(context.Background(), userID, tenantID); existing != nil {
		return existing, nil
	}
	member := &types.TenantMember{UserID: userID, TenantID: tenantID, Role: types.TenantRoleOwner, Status: "active"}
	s.members = append(s.members, member)
	return member, nil
}

func (s *orionMemberService) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	out := make([]*types.TenantMember, 0, len(s.members))
	for _, m := range s.members {
		if m.UserID == userID {
			out = append(out, m)
		}
	}
	return out, nil
}

type orionTokenRepo struct {
	interfaces.AuthTokenRepository
	created int
}

func (r *orionTokenRepo) CreateToken(_ context.Context, _ *types.AuthToken) error {
	r.created++
	return nil
}

// ---- helpers ---------------------------------------------------------------

type orionFixture struct {
	svc     *userService
	users   *orionUserRepo
	tenants *orionTenantService
	members *orionMemberService
	tokens  *orionTokenRepo
}

func newOrionFixture(t *testing.T, handler http.HandlerFunc) *orionFixture {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	f := &orionFixture{
		users:   newOrionUserRepo(),
		tenants: newOrionTenantService(),
		members: &orionMemberService{},
		tokens:  &orionTokenRepo{},
	}
	f.svc = &userService{
		userRepo:      f.users,
		tenantService: f.tenants,
		memberService: f.members,
		tokenRepo:     f.tokens,
		config: &config.Config{OrionAuth: &config.OrionAuthConfig{
			Enable:         true,
			BaseURL:        srv.URL,
			MePath:         "/orion/v1/iam/me",
			TimeoutSeconds: 2,
		}},
	}
	return f
}

// orionIdentityHandler returns the shape Orion actually serves. orgId is
// consumed as the workspace id; isAdmin is mirrored as a WeKnora system
// administrator. id is marshalled so it can be either the legacy numeric id or
// a current string/UUID id.
func orionIdentityHandler(id any, orgID int64, username, email string, status int, isAdmin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		idJSON, err := json.Marshal(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		emailJSON := "null"
		if email != "" {
			emailJSON = `"` + email + `"`
		}
		fmt.Fprintf(w, `{"code":200,"message":"ok","data":{
			"id":%s,"orgId":%d,"orgName":"默认机构","name":"管理员",
			"username":"%s","email":%s,"avatar":null,"status":%d,"isAdmin":%t}}`,
			idJSON, orgID, username, emailJSON, status, isAdmin)
	}
}

// ---- tests -----------------------------------------------------------------

func TestLoginWithOrionProvisionsOrgWorkspace(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(100000001, 1, "admin", "", 1, true))

	resp, err := f.svc.LoginWithOrion(context.Background(), "assertion")
	if err != nil {
		t.Fatalf("LoginWithOrion() error = %v", err)
	}

	if resp.Token == "" || resp.RefreshToken == "" {
		t.Fatal("expected a token pair")
	}
	if resp.ActiveTenant == nil {
		t.Fatal("expected an active workspace")
	}
	if resp.ActiveTenant.ID != 1 {
		t.Fatalf("active tenant id = %d, want the Orion org id 1", resp.ActiveTenant.ID)
	}
	if resp.ActiveTenant.Name != "lolr-1" {
		t.Fatalf("workspace name = %q, want lolr-1", resp.ActiveTenant.Name)
	}
	if resp.ActiveTenant.Description != "Default workspace" {
		t.Fatalf("workspace description = %q, want Default workspace", resp.ActiveTenant.Description)
	}

	user := f.users.byID["100000001"]
	if user == nil {
		t.Fatal("user was not provisioned with the Orion id")
	}
	if user.TenantID != resp.ActiveTenant.ID {
		t.Fatalf("user tenant = %d, want %d", user.TenantID, resp.ActiveTenant.ID)
	}
	if user.Username != "admin" {
		t.Fatalf("username = %q, want admin", user.Username)
	}
	if user.Email != "orion-100000001@orion.invalid" {
		t.Fatalf("email = %q, want the reserved placeholder", user.Email)
	}
	if !user.IsSystemAdmin {
		t.Fatal("an Orion org admin must be mirrored as a WeKnora system administrator")
	}
	if !strings.HasPrefix(user.PasswordHash, orionPasswordPrefix) {
		t.Fatalf("password hash = %q, want the unusable placeholder", user.PasswordHash)
	}

	if len(f.members.members) != 1 {
		t.Fatalf("members = %d, want exactly one", len(f.members.members))
	}
	if f.members.members[0].Role != types.TenantRoleOwner {
		t.Fatalf("role = %s, want owner", f.members.members[0].Role)
	}
	if len(resp.Memberships) != 1 || resp.Memberships[0].Role != types.TenantRoleOwner {
		t.Fatalf("response memberships = %+v, want one owner", resp.Memberships)
	}
}

func TestLoginWithOrionAcceptsUUIDUserID(t *testing.T) {
	const userID = "971e91c084214d12929b44ca0bb9c5f9"
	f := newOrionFixture(t, orionIdentityHandler(userID, 5, "uuid-user", "", 1, false))

	if _, err := f.svc.LoginWithOrion(context.Background(), "a"); err != nil {
		t.Fatalf("LoginWithOrion() error = %v", err)
	}

	user := f.users.byID[userID]
	if user == nil {
		t.Fatalf("user was not provisioned under the UUID id: %+v", f.users.byID)
	}
	if user.TenantID != 5 {
		t.Fatalf("user tenant = %d, want the org id 5", user.TenantID)
	}
	if user.Email != "orion-"+userID+"@orion.invalid" {
		t.Fatalf("email = %q, want the UUID-based placeholder", user.Email)
	}
}

func TestLoginWithOrionIsIdempotent(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(7, 3, "bob", "bob@example.com", 1, false))
	ctx := context.Background()

	first, err := f.svc.LoginWithOrion(ctx, "a")
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	second, err := f.svc.LoginWithOrion(ctx, "a")
	if err != nil {
		t.Fatalf("second login: %v", err)
	}

	if len(f.users.byID) != 1 || len(f.tenants.tenants) != 1 || len(f.members.members) != 1 {
		t.Fatalf("rows grew on re-login: users=%d tenants=%d members=%d",
			len(f.users.byID), len(f.tenants.tenants), len(f.members.members))
	}
	if f.tenants.created != 1 {
		t.Fatalf("workspaces created = %d, want 1", f.tenants.created)
	}
	if first.ActiveTenant.ID != second.ActiveTenant.ID || first.ActiveTenant.ID != 3 {
		t.Fatalf("workspace changed between logins: %d -> %d, want the org id 3",
			first.ActiveTenant.ID, second.ActiveTenant.ID)
	}
}

func TestLoginWithOrionReusesExistingAccount(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(7, 3, "bob", "bob@example.com", 1, false))

	// A user provisioned before the org mapping existed keeps the old
	// membership but must now be attached to the org workspace as its home.
	oldHome := uint64(42)
	f.tenants.tenants[oldHome] = &types.Tenant{ID: oldHome, Name: "bob's Workspace", Status: "active"}
	f.users.byID["7"] = &types.User{
		ID: "7", Username: "bob", Email: "bob@example.com", TenantID: oldHome,
		Preferences: types.UserPreferences{LastActiveTenantID: &oldHome},
	}
	f.users.byName["bob"] = f.users.byID["7"]
	f.users.byEmail["bob@example.com"] = f.users.byID["7"]
	f.members.members = append(f.members.members,
		&types.TenantMember{UserID: "7", TenantID: oldHome, Role: types.TenantRoleContributor, Status: "active"})

	resp, err := f.svc.LoginWithOrion(context.Background(), "a")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if resp.ActiveTenant.ID != 3 {
		t.Fatalf("active tenant = %d, want the org workspace 3", resp.ActiveTenant.ID)
	}
	if f.tenants.created != 1 || f.tenants.tenants[3] == nil {
		t.Fatalf("org workspace was not created: created=%d tenants=%v", f.tenants.created, f.tenants.tenants)
	}
	if f.users.byID["7"].TenantID != 3 {
		t.Fatalf("user home = %d, want 3", f.users.byID["7"].TenantID)
	}
	if pref := f.users.byID["7"].Preferences.LastActiveTenantID; pref != nil {
		t.Fatalf("stale last-active preference = %d, want nil", *pref)
	}
	if len(f.members.members) != 2 {
		t.Fatalf("members = %+v, want the old row plus the org row", f.members.members)
	}
	var orgRole types.TenantRole
	for _, m := range f.members.members {
		if m.TenantID == 3 {
			orgRole = m.Role
		}
	}
	if orgRole != types.TenantRoleOwner {
		t.Fatalf("org workspace role = %s, want owner", orgRole)
	}
	if f.users.byID["7"].IsSystemAdmin {
		t.Fatal("a plain Orion member must not be promoted to system admin")
	}
}

// TestLoginWithOrionGrantsSystemAdminToExistingAccount proves a later login of
// an Orion org admin upgrades the existing account while moving it into the
// org workspace, leaving the existing owner's role untouched.
func TestLoginWithOrionGrantsSystemAdminToExistingAccount(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(7, 3, "bob", "bob@example.com", 1, true))

	f.tenants.tenants[3] = &types.Tenant{ID: 3, Name: "lolr-3", Status: "active"}
	f.members.members = append(f.members.members,
		&types.TenantMember{UserID: "8", TenantID: 3, Role: types.TenantRoleOwner, Status: "active"})
	f.users.byID["7"] = &types.User{ID: "7", Username: "bob", Email: "bob@example.com", TenantID: 42}
	f.users.byName["bob"] = f.users.byID["7"]
	f.users.byEmail["bob@example.com"] = f.users.byID["7"]

	resp, err := f.svc.LoginWithOrion(context.Background(), "a")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if !resp.User.IsSystemAdmin || !f.users.byID["7"].IsSystemAdmin {
		t.Fatal("an Orion org admin must be granted WeKnora system admin")
	}
	if f.users.byID["7"].TenantID != 3 {
		t.Fatalf("user home = %d, want the org workspace 3", f.users.byID["7"].TenantID)
	}
	if f.tenants.created != 0 {
		t.Fatalf("workspaces created = %d, an existing org workspace must be reused", f.tenants.created)
	}
	if f.members.members[1].Role != types.TenantRoleContributor || f.members.members[0].Role != types.TenantRoleOwner {
		t.Fatalf("members = %+v, want the existing owner plus a new contributor", f.members.members)
	}
}

// TestLoginWithOrionPromotesAdminAlreadyAtHome covers the case where no home
// change is needed, so the admin promotion must still be persisted on its own.
func TestLoginWithOrionPromotesAdminAlreadyAtHome(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(7, 3, "bob", "bob@example.com", 1, true))

	f.tenants.tenants[3] = &types.Tenant{ID: 3, Name: "lolr-3", Status: "active"}
	f.users.byID["7"] = &types.User{ID: "7", Username: "bob", Email: "bob@example.com", TenantID: 3}
	f.users.byName["bob"] = f.users.byID["7"]
	f.users.byEmail["bob@example.com"] = f.users.byID["7"]
	f.members.members = append(f.members.members,
		&types.TenantMember{UserID: "7", TenantID: 3, Role: types.TenantRoleContributor, Status: "active"})

	if _, err := f.svc.LoginWithOrion(context.Background(), "a"); err != nil {
		t.Fatalf("login: %v", err)
	}
	if !f.users.byID["7"].IsSystemAdmin {
		t.Fatal("the admin upgrade was not persisted")
	}
	if len(f.members.members) != 1 {
		t.Fatalf("members = %+v, want the existing row untouched", f.members.members)
	}
}

func TestLoginWithOrionRollsBackUserButKeepsOrgWorkspace(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(7, 3, "bob", "", 1, false))
	f.members.ownerFail = errors.New("boom")

	if _, err := f.svc.LoginWithOrion(context.Background(), "a"); err == nil {
		t.Fatal("expected an error when membership cannot be established")
	}
	if len(f.users.byID) != 0 {
		t.Fatalf("user was not rolled back: %+v", f.users.byID)
	}
	// The workspace is shared with every user of the org: deleting it here
	// could destroy another user's data on a concurrent first login.
	if len(f.tenants.tenants) != 1 || f.tenants.tenants[3] == nil || len(f.tenants.deleted) != 0 {
		t.Fatalf("org workspace must survive a failed login: alive=%v deleted=%v",
			f.tenants.tenants, f.tenants.deleted)
	}
}

func TestLoginWithOrionSharesOrgWorkspaceBetweenUsers(t *testing.T) {
	first := orionIdentityHandler(7, 3, "alice", "alice@example.com", 1, false)
	second := orionIdentityHandler(8, 3, "bob", "bob@example.com", 1, false)
	f := newOrionFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("NS-TOKEN") == "b" {
			second(w, r)
			return
		}
		first(w, r)
	})
	ctx := context.Background()

	alice, err := f.svc.LoginWithOrion(ctx, "a")
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	bob, err := f.svc.LoginWithOrion(ctx, "b")
	if err != nil {
		t.Fatalf("second login: %v", err)
	}

	if f.tenants.created != 1 || len(f.tenants.tenants) != 1 || f.tenants.tenants[3] == nil {
		t.Fatalf("org workspace count = %d (%v), want one workspace with id 3",
			f.tenants.created, f.tenants.tenants)
	}
	if alice.ActiveTenant.ID != 3 || bob.ActiveTenant.ID != 3 {
		t.Fatalf("active tenants = %d/%d, want both on the org workspace 3",
			alice.ActiveTenant.ID, bob.ActiveTenant.ID)
	}
	if f.users.byID["7"].TenantID != 3 || f.users.byID["8"].TenantID != 3 {
		t.Fatalf("user homes = %d/%d, want both 3",
			f.users.byID["7"].TenantID, f.users.byID["8"].TenantID)
	}
	if len(f.members.members) != 2 {
		t.Fatalf("members = %+v, want one row per user", f.members.members)
	}
	roles := map[string]types.TenantRole{}
	for _, m := range f.members.members {
		roles[m.UserID] = m.Role
	}
	if roles["7"] != types.TenantRoleOwner || roles["8"] != types.TenantRoleContributor {
		t.Fatalf("roles = %v, want first user owner and second contributor", roles)
	}
}

func TestLoginWithOrionDisambiguatesUsername(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(9, 4, "taken", "", 1, false))
	other := &types.User{ID: "someone-else", Username: "taken", Email: "other@example.com"}
	f.users.byID[other.ID] = other
	f.users.byName[other.Username] = other

	resp, err := f.svc.LoginWithOrion(context.Background(), "a")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if resp.User.Username != "taken@orion" {
		t.Fatalf("username = %q, want the disambiguated form", resp.User.Username)
	}
}

func TestLoginWithOrionRejectsInactiveAccount(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(9, 4, "bob", "", 3, false))

	_, err := f.svc.LoginWithOrion(context.Background(), "a")
	if !errors.Is(err, ErrOrionAccountInactive) {
		t.Fatalf("err = %v, want ErrOrionAccountInactive", err)
	}
}

func TestLoginWithOrionMapsUpstreamErrors(t *testing.T) {
	t.Run("rejected credential", func(t *testing.T) {
		f := newOrionFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
		if _, err := f.svc.LoginWithOrion(context.Background(), "a"); !errors.Is(err, ErrOrionCredentialInvalid) {
			t.Fatalf("err = %v, want ErrOrionCredentialInvalid", err)
		}
	})

	t.Run("unreachable upstream", func(t *testing.T) {
		f := newOrionFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		})
		if _, err := f.svc.LoginWithOrion(context.Background(), "a"); !errors.Is(err, ErrOrionUnavailable) {
			t.Fatalf("err = %v, want ErrOrionUnavailable", err)
		}
	})
}

func TestLoginWithOrionRequiresEnabledConfig(t *testing.T) {
	svc := &userService{config: &config.Config{}}
	if _, err := svc.LoginWithOrion(context.Background(), "a"); !errors.Is(err, ErrOrionDisabled) {
		t.Fatalf("err = %v, want ErrOrionDisabled", err)
	}
}

func TestResolveOrionUserProvisionsWithoutIssuingTokens(t *testing.T) {
	f := newOrionFixture(t, orionIdentityHandler(7, 3, "bob", "bob@example.com", 1, false))

	user, err := f.svc.ResolveOrionUser(context.Background(), "sk-licence")
	if err != nil {
		t.Fatalf("ResolveOrionUser() error = %v", err)
	}
	if user == nil || user.ID != "7" {
		t.Fatalf("user = %+v, want the Orion id 7", user)
	}
	if user.TenantID != 3 {
		t.Fatalf("tenant = %d, want the Orion org id 3", user.TenantID)
	}
	if f.users.byID["7"] == nil {
		t.Fatal("user was not provisioned")
	}
	if f.tokens.created != 0 {
		t.Fatalf("ResolveOrionUser must not mint a session, got %d tokens", f.tokens.created)
	}

	// The same credential resolves idempotently, still without tokens.
	if _, err := f.svc.ResolveOrionUser(context.Background(), "sk-licence"); err != nil {
		t.Fatalf("second ResolveOrionUser() error = %v", err)
	}
	if f.tokens.created != 0 {
		t.Fatalf("resolving twice minted %d tokens", f.tokens.created)
	}
}

func TestResolveOrionUserMapsErrors(t *testing.T) {
	t.Run("inactive account", func(t *testing.T) {
		f := newOrionFixture(t, orionIdentityHandler(9, 4, "bob", "", 3, false))
		if _, err := f.svc.ResolveOrionUser(context.Background(), "a"); !errors.Is(err, ErrOrionAccountInactive) {
			t.Fatalf("err = %v, want ErrOrionAccountInactive", err)
		}
	})

	t.Run("orion disabled", func(t *testing.T) {
		f := newOrionFixture(t, orionIdentityHandler(9, 4, "bob", "", 1, false))
		f.svc.config.OrionAuth.Enable = false
		if _, err := f.svc.ResolveOrionUser(context.Background(), "a"); !errors.Is(err, ErrOrionDisabled) {
			t.Fatalf("err = %v, want ErrOrionDisabled", err)
		}
	})

	t.Run("rejected credential", func(t *testing.T) {
		f := newOrionFixture(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
		if _, err := f.svc.ResolveOrionUser(context.Background(), "a"); !errors.Is(err, ErrOrionCredentialInvalid) {
			t.Fatalf("err = %v, want ErrOrionCredentialInvalid", err)
		}
	})
}

func TestWithEmailTag(t *testing.T) {
	cases := map[string]string{
		"bob@example.com": "bob+7@example.com",
		"bob":             "bob+7",
		"a@b@example.com": "a@b+7@example.com",
	}
	for input, want := range cases {
		if got := withEmailTag(input, "7"); got != want {
			t.Fatalf("withEmailTag(%q) = %q, want %q", input, got, want)
		}
	}
}
