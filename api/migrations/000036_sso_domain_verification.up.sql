-- SSO providers must prove control of their email domain through a DNS TXT
-- record before they can be used to sign in. Existing providers start
-- unverified and stop working until an organization admin verifies them.
ALTER TABLE sso_provider
  ADD COLUMN domain_verification_token text NOT NULL DEFAULT replace(gen_random_uuid()::text, '-', ''),
  ADD COLUMN domain_verified_at timestamp;

UPDATE sso_provider SET domain = lower(trim(domain));

-- Only one organization can own a verified domain.
CREATE UNIQUE INDEX idx_sso_provider_verified_domain
  ON sso_provider (domain) WHERE domain_verified_at IS NOT NULL;
