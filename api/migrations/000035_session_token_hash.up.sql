-- Store only the SHA-256 hash (hex) of each session bearer token. Clients keep
-- their plaintext token, so existing sessions stay signed in.
UPDATE session SET token = encode(sha256(convert_to(token, 'UTF8')), 'hex');
