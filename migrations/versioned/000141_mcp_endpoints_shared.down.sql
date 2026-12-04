-- Down migration for 000141_mcp_endpoints_shared.

DROP INDEX IF EXISTS idx_mcp_endpoints_shared_tenant;
ALTER TABLE mcp_endpoints DROP COLUMN IF EXISTS shared;
