-- Migration: 000056_kb_user_grants (SQLite)
-- Mirror of migrations/versioned/000140_kb_user_grants.up.sql.

CREATE TABLE IF NOT EXISTS kb_user_grants (
    id VARCHAR(36) PRIMARY KEY,
    knowledge_base_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    tenant_id INTEGER NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    role VARCHAR(16) NOT NULL DEFAULT 'viewer' CHECK (role IN ('viewer', 'editor', 'owner')),
    granted_by_user_id VARCHAR(36) NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_user_grants_active_kb_user
    ON kb_user_grants(knowledge_base_id, user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_kb_user_grants_tenant_user ON kb_user_grants(tenant_id, user_id);
CREATE INDEX IF NOT EXISTS idx_kb_user_grants_kb_id ON kb_user_grants(knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_kb_user_grants_deleted_at ON kb_user_grants(deleted_at);

INSERT INTO kb_user_grants (
    id, knowledge_base_id, tenant_id, user_id, role, granted_by_user_id, created_at, updated_at
)
SELECT
    lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-' || hex(randomblob(2)) || '-' ||
          hex(randomblob(2)) || '-' || hex(randomblob(6))),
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
  AND NOT EXISTS (
      SELECT 1 FROM kb_user_grants g
      WHERE g.knowledge_base_id = kb.id AND g.user_id = kb.creator_id
  );
