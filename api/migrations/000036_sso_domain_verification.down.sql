DROP INDEX IF EXISTS idx_sso_provider_verified_domain;
ALTER TABLE sso_provider
  DROP COLUMN IF EXISTS domain_verified_at,
  DROP COLUMN IF EXISTS domain_verification_token;
