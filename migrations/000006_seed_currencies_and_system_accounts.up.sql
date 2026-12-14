-- At most one system account per currency, so a deposit always knows
-- which account the money comes from.
CREATE UNIQUE INDEX one_system_account_per_currency
    ON accounts (currency)
    WHERE acc_type = 'system';

INSERT INTO currencies (currency, minor_units) VALUES
    ('INR', 100),
    ('USD', 100);

-- The "outside world" for each currency: deposits are posted against it.
INSERT INTO accounts (user_id, acc_type, currency, balance) VALUES
    (NULL, 'system', 'INR', 0),
    (NULL, 'system', 'USD', 0);
