-- Only a SHA-256 hash of each API key is stored, so a leaked database
-- does not reveal any usable key.
CREATE TABLE api_keys (
    key_hash   TEXT PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(user_id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Idempotency keys now belong to a user: two users choosing the same key
-- no longer collide.
ALTER TABLE idempotency_keys
    ADD COLUMN user_id BIGINT NOT NULL REFERENCES users(user_id);

ALTER TABLE idempotency_keys
    DROP CONSTRAINT idempotency_keys_pkey,
    ADD PRIMARY KEY (user_id, key);
