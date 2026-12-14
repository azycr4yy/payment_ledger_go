
CREATE TABLE idempotency_keys(
    key TEXT PRIMARY KEY,
    -- the request the key was first used for; a reuse must match it
    entry_type TEXT NOT NULL,
    from_acc BIGINT NOT NULL,
    to_acc BIGINT NOT NULL,
    amount BIGINT NOT NULL,
    -- filled in just before commit
    journal_id BIGINT REFERENCES journal_entries(j_id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
