-- WebAuthn requires a credential ID to be registered at most once.
DROP INDEX IF EXISTS idx_passkey_credential_id;
CREATE UNIQUE INDEX IF NOT EXISTS idx_passkey_credential_id ON passkey(credential_id);
