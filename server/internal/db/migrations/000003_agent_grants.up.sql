-- A user's standing permission for one agent. The agent trades the secret for
-- 5-minute tokens covering a subset of these scopes and audiences.
CREATE TABLE agent_grants (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  agent_id TEXT NOT NULL,
  scopes TEXT[] NOT NULL CHECK (cardinality(scopes) > 0),
  audiences TEXT[] NOT NULL CHECK (cardinality(audiences) > 0),
  prefix TEXT NOT NULL,
  secret_hash BYTEA NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ
);

CREATE INDEX agent_grants_user_id ON agent_grants (user_id);
