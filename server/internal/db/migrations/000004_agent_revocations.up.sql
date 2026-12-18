-- Every agent token revocation: the durable record behind the revocation bus.
-- The bus keeps a revocation only while a token it could refuse may be alive;
-- after a restart the server publishes the recent ones again from here.
CREATE TABLE agent_revocations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('token', 'grant', 'agent', 'user')),
  -- the token's jti, the grant's id, the agent's id or the user's id
  target TEXT NOT NULL,
  -- a token: when it expires; the other kinds: tokens issued at or before this are refused
  cutoff TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX agent_revocations_created_at ON agent_revocations (created_at);
-- A token is revoked once, however often its holder asks.
CREATE UNIQUE INDEX agent_revocations_token ON agent_revocations (target) WHERE kind = 'token';
