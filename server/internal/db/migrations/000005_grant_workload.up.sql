-- The SPIFFE ID of the one workload that may use the grant; '' for whoever has
-- its secret.
ALTER TABLE agent_grants ADD COLUMN workload TEXT NOT NULL DEFAULT '';
