-- Without the column a grant for one workload would work for anyone with its
-- secret, so those end here.
UPDATE agent_grants SET revoked_at = NOW() WHERE workload <> '' AND revoked_at IS NULL;
ALTER TABLE agent_grants DROP COLUMN workload;
