-- Recoverable API tokens: store the sealed plaintext so the owner can reveal
-- or re-copy a token from the UI. Rows created before this migration stay NULL
-- and must be rotated to become recoverable.
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS token_ciphertext BYTEA;
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS token_nonce BYTEA;
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS token_key_version INTEGER;