ALTER TABLE api_tokens DROP COLUMN IF EXISTS token_key_version;
ALTER TABLE api_tokens DROP COLUMN IF EXISTS token_nonce;
ALTER TABLE api_tokens DROP COLUMN IF EXISTS token_ciphertext;