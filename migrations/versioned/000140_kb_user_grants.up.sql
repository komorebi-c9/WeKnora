-- Migration: 000140_kb_user_grants
-- Description: Intra-tenant per-user knowledge base ACL.
--
-- This is additive to organization sharing: kb_shares and organizations are
-- untouched. A grant is scoped to one KB and one user inside the KB's tenant.
-- The KB creator is backfilled as an owner so existing creators keep their
-- current management rights; other tenant members are not auto-granted, so
-- the new default is "only what I created plus what was shared with me".

DO $$ BEGIN RAISE NOTICE '[Migration 000140] Creating kb_user_grants'; END $$;

CREATE TABLE IF NOT EXISTS kb_user_grants (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    knowledge_base_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    role VARCHAR(16) NOT NULL DEFAULT 'viewer' CHECK (role IN ('viewer', 'editor', 'owner')),
    granted_by_user_id VARCHAR(36) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMP WITH TIME ZONE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_user_grants_active_kb_user
    ON kb_user_grants(knowledge_base_id, user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_kb_user_grants_tenant_user ON kb_user_grants(tenant_id, user_id);
CREATE INDEX IF NOT EXISTS idx_kb_user_grants_kb_id ON kb_user_grants(knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_kb_user_grants_deleted_at ON kb_user_grants(deleted_at);

COMMENT ON TABLE kb_user_grants IS 'Per-user knowledge base grants inside the owning tenant';
COMMENT ON COLUMN kb_user_grants.role IS 'Grant level: viewer, editor or owner';

-- Backfill current KB creators as owners. A creator without an active
-- membership in the KB's tenant is skipped; those KBs remain manageable only
-- by tenant admins, matching the legacy tenant-owned KB behavior.
INSERT INTO kb_user_grants (
    id, knowledge_base_id, tenant_id, user_id, role, granted_by_user_id, created_at, updated_at
)
SELECT
    uuid_generate_v4(),
    kb.id,
    kb.tenant_id,
    kb.creator_id,
    'owner',
    kb.creator_id,
    CURRENT_TIMESTAMP,
    CURRENT_TIMESTAMP
FROM knowledge_bases kb
JOIN tenant_members tm
  ON tm.tenant_id = kb.tenant_id
 AND tm.user_id = kb.creator_id
 AND tm.status = 'active'
 AND tm.deleted_at IS NULL
WHERE kb.deleted_at IS NULL
  AND kb.creator_id IS NOT NULL
ON CONFLICT DO NOTHING;

DO $$ BEGIN RAISE NOTICE '[Migration 000140] Done'; END $$;
