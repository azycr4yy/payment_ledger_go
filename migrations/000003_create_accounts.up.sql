CREATE TABLE accounts(
    acc_no BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT REFERENCES users(user_id),
    acc_type TEXT CHECK(acc_type='system' OR acc_type='user') NOT NULL,
    currency TEXT REFERENCES currencies(currency) NOT NULL,
    balance BIGINT NOT NULL CHECK (
    (acc_type = 'user'   AND user_id IS NOT NULL AND balance >= 0)
    OR
    (acc_type = 'system' AND user_id IS NULL)
)
);