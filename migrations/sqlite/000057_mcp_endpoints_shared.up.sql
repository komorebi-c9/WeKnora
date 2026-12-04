-- Migration: 000057_mcp_endpoints_shared (SQLite)
-- Mirror of migrations/versioned/000141_mcp_endpoints_shared.up.sql.

ALTER TABLE mcp_endpoints ADD COLUMN shared INTEGER NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_endpoints_shared_tenant
    ON mcp_endpoints (tenant_id)
    WHERE shared = 1 AND deleted_at IS NULL;
