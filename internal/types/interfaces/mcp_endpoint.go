package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// MCPEndpointRepository persists workspace MCP endpoints.
type MCPEndpointRepository interface {
	Create(ctx context.Context, ep *types.MCPEndpoint) error
	GetByID(ctx context.Context, id string) (*types.MCPEndpoint, error)
	GetByTokenHash(ctx context.Context, tokenHash string) (*types.MCPEndpoint, error)
	ListByTenant(ctx context.Context, tenantID uint64) ([]*types.MCPEndpoint, error)
	Update(ctx context.Context, ep *types.MCPEndpoint) error
	Delete(ctx context.Context, tenantID uint64, id string) error
	TouchLastUsed(ctx context.Context, id string) error
}

// MCPEndpointUpdate carries the optional fields of an endpoint update. Nil
// means "leave unchanged" so a partial PUT does not reset a field.
type MCPEndpointUpdate struct {
	Name               *string
	Description        *string
	Enabled            *bool
	KnowledgeBaseIDs   *[]string
	Tools              *[]string
	DefaultAgentID     *string
	RateLimitPerMinute *int
	// Shared toggles the tenant-wide /mcp surface. Enabling it
	// requires Orion SSO and at most one shared endpoint per tenant.
	Shared *bool
}

// MCPEndpointService manages the lifecycle of workspace MCP endpoints and
// resolves bearer tokens for the MCP server surface.
type MCPEndpointService interface {
	// Create stores a new endpoint and returns it together with the one-time
	// plaintext token.
	Create(ctx context.Context, tenantID uint64, ep *types.MCPEndpoint) (*types.MCPEndpoint, string, error)
	Get(ctx context.Context, tenantID uint64, id string) (*types.MCPEndpoint, error)
	List(ctx context.Context, tenantID uint64) ([]*types.MCPEndpoint, error)
	Update(ctx context.Context, tenantID uint64, id string, upd MCPEndpointUpdate) (*types.MCPEndpoint, error)
	Delete(ctx context.Context, tenantID uint64, id string) error
	// RotateToken replaces the bearer token and returns the new plaintext.
	RotateToken(ctx context.Context, tenantID uint64, id string) (*types.MCPEndpoint, string, error)
	// Authenticate resolves a bearer token presented on the MCP surface to an
	// enabled endpoint whose ID matches. It returns ErrMCPEndpointNotFound or
	// ErrMCPEndpointDisabled style sentinels on failure.
	Authenticate(ctx context.Context, endpointID, token string) (*types.MCPEndpoint, error)
	// GetShared returns the tenant's enabled shared endpoint, i.e. the
	// configuration behind /mcp. It returns ErrMCPEndpointNotFound
	// when the workspace has not published one.
	GetShared(ctx context.Context, tenantID uint64) (*types.MCPEndpoint, error)
	// EnsureShared makes sure the tenant has its system-provisioned shared
	// endpoint, creating the default one when it is missing. It is idempotent,
	// leaves an existing row untouched, and is a no-op when Orion SSO is
	// disabled (the shared surface cannot authenticate without it).
	EnsureShared(ctx context.Context, tenantID uint64) (*types.MCPEndpoint, error)
}
