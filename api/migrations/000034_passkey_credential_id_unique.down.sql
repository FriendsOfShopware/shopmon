DROP INDEX IF EXISTS idx_passkey_credential_id;
CREATE INDEX IF NOT EXISTS idx_passkey_credential_id ON passkey(credential_id);
