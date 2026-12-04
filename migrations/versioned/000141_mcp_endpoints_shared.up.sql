-- Migration: 000141_mcp_endpoints_shared
-- Adds the tenant-wide shared MCP surface flag. The shared row is provisioned
-- automatically per workspace, so the column must exist for deployments that
-- already ran 000102 (which only created the table).
DO $$ BEGIN RAISE NOTICE '[Migration 000141] Adding mcp_endpoints.shared'; END $$;

ALTER TABLE mcp_endpoints ADD COLUMN IF NOT EXISTS shared BOOLEAN NOT NULL DEFAULT false;

CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_endpoints_shared_tenant
    ON mcp_endpoints (tenant_id)
    WHERE shared AND deleted_at IS NULL;

COMMENT ON COLUMN mcp_endpoints.shared IS 'True for the tenant-wide /mcp surface provisioned by the system; such rows have no bearer token';

DO $$ BEGIN RAISE NOTICE '[Migration 000141] Done'; END $$;
