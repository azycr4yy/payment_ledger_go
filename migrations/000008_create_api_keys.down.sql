ALTER TABLE idempotency_keys
    DROP CONSTRAINT idempotency_keys_pkey,
    ADD PRIMARY KEY (key);

ALTER TABLE idempotency_keys DROP COLUMN user_id;

DROP TABLE api_keys;
