package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/infrastructure/orion"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// Errors surfaced by LoginWithOrion. Handlers translate them into HTTP status
// codes; they are intentionally distinct so the SPA can tell "your Orion
// session expired" (re-open from Orion) apart from "Orion is down".
var (
	// ErrOrionDisabled is returned when orion_auth.enable is false.
	ErrOrionDisabled = errors.New("orion sso is not enabled")
	// ErrOrionCredentialInvalid means Orion rejected the assertion.
	ErrOrionCredentialInvalid = errors.New("orion credential is invalid")
	// ErrOrionUnavailable means Orion could not be reached or answered with
	// an error, so the login cannot be decided either way.
	ErrOrionUnavailable = errors.New("orion identity service unavailable")
	// ErrOrionAccountInactive means the Orion account is locked or cancelled.
	ErrOrionAccountInactive = errors.New("orion account is not active")
)

const (
	// orionPlaceholderEmailDomain uses the reserved .invalid TLD so the
	// synthetic address can never route anywhere.
	orionPlaceholderEmailDomain = "orion.invalid"
	// orionPasswordPrefix is never a valid bcrypt hash, so bcrypt comparison
	// always fails. Orion users cannot log in with a local password.
	orionPasswordPrefix = "!orion-sso:"
	orionUsernameMaxLen = 100
)

// LoginWithOrion validates an Orion credential and issues a WeKnora session
// for the identity Orion reports. Both credential shapes Orion accepts are
// supported: a session assertion (NS-TOKEN) and an Orion API Key (sk-...). The
// shape is detected from the value itself (see orion.NewCredential), so the
// caller does not have to say which one it is holding.
//
// The user id comes exclusively from the validated identity: the caller cannot
// supply it, otherwise anyone holding a public number could impersonate another
// account. Exactly one upstream call is made.
//
// Mirrored users share one workspace per Orion organisation: the workspace id
// is the org id reported by /iam/me and its name is lolr-{orgId}.
func (s *userService) LoginWithOrion(ctx context.Context, credential string) (*types.LoginResponse, error) {
	user, err := s.ResolveOrionUser(ctx, credential)
	if err != nil {
		return nil, err
	}

	accessToken, refreshToken, err := s.generateTokensForTenant(ctx, user, user.TenantID)
	if err != nil {
		logger.Errorf(ctx, "Failed to issue tokens for Orion user %s: %v", user.ID, err)
		return nil, err
	}

	logger.Infof(ctx, "Orion SSO login succeeded: user=%s tenant=%d", user.ID, user.TenantID)
	return s.loginResponseForToken(ctx, user, accessToken, refreshToken, user.TenantID,
		"Login successful"), nil
}

// ResolveOrionUser validates an Orion credential and returns the local account
// it identifies, provisioning the user, their organisation workspace and the
// membership on first sight. It issues no token, which is what lets the shared
// MCP surface reuse the very same "jump from Orion" synchronization without
// minting a browser session.
func (s *userService) ResolveOrionUser(ctx context.Context, credential string) (*types.User, error) {
	cfg := s.config
	if cfg == nil || !cfg.OrionAuth.IsEnabled() {
		return nil, ErrOrionDisabled
	}

	client := orion.NewClient(cfg.OrionAuth.BaseURL, cfg.OrionAuth.MePath, cfg.OrionAuth.Timeout())
	identity, err := client.Me(ctx, orion.NewCredential(credential))
	if err != nil {
		if errors.Is(err, orion.ErrUnauthorized) {
			logger.Warn(ctx, "Orion rejected the credential presented for SSO")
			return nil, ErrOrionCredentialInvalid
		}
		logger.Errorf(ctx, "Orion identity lookup failed: %v", err)
		return nil, ErrOrionUnavailable
	}
	// Status is optional: Orion builds that do not return it must not reject
	// every login, so an absent value is read as "normal".
	if identity.Status != nil && *identity.Status != 1 {
		logger.Warnf(ctx, "Orion user %s is not active (status=%d)", identity.ID, *identity.Status)
		return nil, ErrOrionAccountInactive
	}

	return s.ensureOrionAccount(ctx, identity)
}

// ensureOrionAccount returns the local account whose id equals the Orion user
// id, provisioning one on first sight. Every user is attached to the workspace
// of their Orion organisation, creating that workspace on first sight.
//
// Existing accounts keep their username, tenant roles and platform-admin flag
// unless Orion promotes them: an Orion admin (is_admin=true) is mirrored as a
// WeKnora system administrator. The flag is only ever granted, never revoked
// automatically, so demoting someone in Orion cannot silently strip a WeKnora
// platform administrator.
func (s *userService) ensureOrionAccount(
	ctx context.Context, identity *orion.Identity,
) (*types.User, error) {
	userID := identity.ID
	tenant, tenantCreated, err := s.ensureOrionTenant(ctx, identity)
	if err != nil {
		return nil, err
	}

	if existing, err := s.userRepo.GetUserByID(ctx, userID); err == nil && existing != nil {
		promoteAdmin := identity.IsAdmin != nil && *identity.IsAdmin && !existing.IsSystemAdmin
		if promoteAdmin {
			existing.IsSystemAdmin = true
			logger.Infof(ctx, "Orion user %s is an org admin; granted WeKnora system admin", userID)
		}
		persisted, err := s.attachOrionUserToTenant(ctx, existing, tenant.ID, tenantCreated)
		if err != nil {
			logger.Errorf(ctx, "Failed to attach Orion user %s to workspace %d: %v",
				userID, tenant.ID, err)
			return nil, err
		}
		// A user already at home in the org workspace did not go through the
		// UpdateUser inside attach, so persist the admin promotion separately.
		if promoteAdmin && !persisted {
			if err := s.userRepo.UpdateUser(ctx, existing); err != nil {
				logger.Errorf(ctx, "Failed to grant system admin to Orion user %s: %v", userID, err)
				return nil, err
			}
		}
		return existing, nil
	}

	username, err := s.orionAvailableUsername(ctx, identity, userID)
	if err != nil {
		return nil, err
	}
	email, err := s.orionAvailableEmail(ctx, identity)
	if err != nil {
		return nil, err
	}

	user := &types.User{
		ID:           userID,
		Username:     username,
		Email:        email,
		PasswordHash: orionPasswordPrefix + uuid.NewString(),
		TenantID:     tenant.ID,
		IsActive:     true,
		// An Orion org administrator is mirrored as a WeKnora system
		// administrator; a plain Orion member stays a plain member here.
		IsSystemAdmin: identity.IsAdmin != nil && *identity.IsAdmin,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if identity.Avatar != nil {
		user.Avatar = strings.TrimSpace(*identity.Avatar)
	}

	if createErr := s.userRepo.CreateUser(ctx, user); createErr != nil {
		// A concurrent first login may have inserted the same row between the
		// read and the insert: keep that account and attach it to the shared
		// org workspace instead of deleting a workspace other users may use.
		if existing, getErr := s.userRepo.GetUserByID(ctx, userID); getErr == nil && existing != nil {
			promoteAdmin := identity.IsAdmin != nil && *identity.IsAdmin && !existing.IsSystemAdmin
			if promoteAdmin {
				existing.IsSystemAdmin = true
			}
			persisted, err := s.attachOrionUserToTenant(ctx, existing, tenant.ID, tenantCreated)
			if err != nil {
				return nil, err
			}
			if promoteAdmin && !persisted {
				if err := s.userRepo.UpdateUser(ctx, existing); err != nil {
					return nil, err
				}
			}
			return existing, nil
		}
		logger.Errorf(ctx, "Failed to create user %s from Orion identity: %v", userID, createErr)
		return nil, createErr
	}

	if _, err := s.attachOrionUserToTenant(ctx, user, tenant.ID, tenantCreated); err != nil {
		logger.Errorf(ctx, "Failed to attach Orion user %s to workspace %d: %v",
			userID, tenant.ID, err)
		_ = s.userRepo.DeleteUser(ctx, user.ID)
		return nil, err
	}

	logger.Infof(ctx, "Provisioned Orion user %s in org workspace %d", userID, tenant.ID)
	return user, nil
}

// ensureOrionTenant resolves the org workspace by its Orion org id. A missing
// workspace is created with that exact id and a lolr-{orgId} name; a concurrent
// creator's row is reused instead of failing the login. Only the creator kicks
// off the model reconciliation, using the shared global Orion api key.
func (s *userService) ensureOrionTenant(
	ctx context.Context, identity *orion.Identity,
) (*types.Tenant, bool, error) {
	orgID := uint64(identity.OrgID)
	tenant, err := s.tenantService.GetTenantByID(ctx, orgID)
	if err == nil && tenant != nil {
		return tenant, false, nil
	}
	if err != nil && !errors.Is(err, apprepo.ErrTenantNotFound) {
		logger.Errorf(ctx, "Failed to look up workspace for Orion org %d: %v", orgID, err)
		return nil, false, err
	}

	created, err := s.tenantService.CreateTenant(ctx, &types.Tenant{
		ID:          orgID,
		Name:        fmt.Sprintf("lolr-%d", orgID),
		Description: "Default workspace",
		Status:      "active",
	})
	if err != nil {
		if existing, getErr := s.tenantService.GetTenantByID(ctx, orgID); getErr == nil && existing != nil {
			return existing, false, nil
		}
		logger.Errorf(ctx, "Failed to create workspace for Orion org %d: %v", orgID, err)
		return nil, false, err
	}
	if created == nil {
		return nil, false, errors.New("tenant service returned no workspace")
	}

	logger.Infof(ctx, "Provisioned Orion org workspace %d (%s)", created.ID, created.Name)
	// The workspace carries its member-shared MCP endpoint from the start, so
	// nobody has to create it after the first Orion sync.
	s.provisionSharedMCPEndpoint(ctx, created)
	s.modelSync.SyncTenantBackground(created.ID)
	return created, true, nil
}

// attachOrionUserToTenant makes an active membership in the org workspace and
// sets it as the account's home workspace. The first user of a freshly created
// workspace becomes its Owner; later users join as Contributors, and an
// existing membership is left untouched. Never delete a shared org workspace
// when a later step fails: another user may already depend on it.
func (s *userService) attachOrionUserToTenant(
	ctx context.Context, user *types.User, tenantID uint64, tenantCreated bool,
) (bool, error) {
	if s.memberService == nil {
		return false, errors.New("tenant member service unavailable")
	}

	membership, err := s.memberService.GetMembership(ctx, user.ID, tenantID)
	if err != nil {
		return false, err
	}
	if membership == nil {
		role := types.TenantRoleContributor
		if tenantCreated {
			role = types.TenantRoleOwner
		} else {
			hasMembers, err := s.memberService.HasAnyMembers(ctx, tenantID)
			if err != nil {
				return false, err
			}
			if !hasMembers {
				role = types.TenantRoleOwner
			}
		}
		if _, err := s.memberService.AddMember(ctx, user.ID, tenantID, role, nil); err != nil {
			// A concurrent login may have inserted the same membership.
			if winner, getErr := s.memberService.GetMembership(ctx, user.ID, tenantID); getErr != nil || winner == nil {
				return false, err
			}
		}
	}

	if user.TenantID == tenantID {
		return false, nil
	}
	oldHome := user.TenantID
	user.TenantID = tenantID
	if user.Preferences.LastActiveTenantID != nil && *user.Preferences.LastActiveTenantID == oldHome {
		user.Preferences.LastActiveTenantID = nil
	}
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		user.TenantID = oldHome
		return false, err
	}
	return true, nil
}

// orionAvailableUsername returns the Orion username, disambiguated if the
// same string already belongs to a different local account.
func (s *userService) orionAvailableUsername(
	ctx context.Context, identity *orion.Identity, userID string,
) (string, error) {
	base := strings.TrimSpace(identity.Username)
	if base == "" {
		base = "orion-" + userID
	}

	candidates := []string{base, base + "@orion", base + "@orion" + userID}
	for _, candidate := range candidates {
		candidate = orionTruncateRunes(candidate, orionUsernameMaxLen)
		existing, err := s.userRepo.GetUserByUsername(ctx, candidate)
		if err != nil || existing == nil {
			return candidate, nil
		}
		if existing.ID == userID {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cannot resolve a unique username for Orion user %s", userID)
}

// orionAvailableEmail returns the Orion email, falling back to a reserved
// placeholder when Orion has none (users.email is NOT NULL UNIQUE) and
// disambiguating when the address already belongs to another account.
func (s *userService) orionAvailableEmail(ctx context.Context, identity *orion.Identity) (string, error) {
	raw := ""
	if identity.Email != nil {
		raw = strings.TrimSpace(*identity.Email)
	}
	if raw == "" {
		return fmt.Sprintf("orion-%s@%s", identity.ID, orionPlaceholderEmailDomain), nil
	}

	candidates := []string{raw, withEmailTag(raw, identity.ID)}
	for _, candidate := range candidates {
		existing, err := s.userRepo.GetUserByEmail(ctx, candidate)
		if err != nil || existing == nil {
			return candidate, nil
		}
		if existing.ID == identity.ID {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cannot resolve a unique email for Orion user %s", identity.ID)
}

// withEmailTag inserts "+<tag>" into the local part of an address.
func withEmailTag(email, tag string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return email + "+" + tag
	}
	return email[:at] + "+" + tag + email[at:]
}

func orionTruncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}
