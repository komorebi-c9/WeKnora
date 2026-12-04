-- Down migration for 000140_kb_user_grants.
-- Removes the intra-tenant per-user KB ACL. Organization sharing is untouched.

DROP TABLE IF EXISTS kb_user_grants;
