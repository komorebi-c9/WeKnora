DROP INDEX IF EXISTS idx_mcp_endpoints_shared_tenant;
ALTER TABLE mcp_endpoints DROP COLUMN shared;
