-- name: ListSSOProviders :many
SELECT id, issuer, oidc_config, provider_id, organization_id, domain, domain_verification_token, domain_verified_at
FROM sso_provider WHERE organization_id = $1;

-- name: UpdateSSOProvider :exec
-- Changing the domain drops its verification and issues a new token, so a
-- verified provider cannot be moved onto a domain nobody proved.
UPDATE sso_provider SET
  issuer = sqlc.arg(issuer),
  oidc_config = sqlc.arg(oidc_config),
  domain_verified_at = CASE WHEN domain = sqlc.arg(domain) THEN domain_verified_at ELSE NULL END,
  domain_verification_token = CASE WHEN domain = sqlc.arg(domain) THEN domain_verification_token ELSE sqlc.arg(new_verification_token) END,
  domain = sqlc.arg(domain)
WHERE provider_id = sqlc.arg(provider_id) AND organization_id = sqlc.arg(organization_id);

-- name: MarkSSOProviderDomainVerified :execrows
UPDATE sso_provider SET domain_verified_at = NOW()
WHERE provider_id = $1 AND organization_id = $2 AND domain = $3;

-- name: HasVerifiedSSOProviderForDomain :one
SELECT EXISTS (
  SELECT 1 FROM sso_provider
  WHERE domain = $1 AND domain_verified_at IS NOT NULL AND provider_id <> $2
) AS taken;

-- name: DeleteSSOProvider :exec
DELETE FROM sso_provider WHERE provider_id = $1 AND organization_id = $2;
