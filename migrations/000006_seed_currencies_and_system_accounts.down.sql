DELETE FROM accounts WHERE acc_type = 'system' AND currency IN ('INR', 'USD');
DELETE FROM currencies WHERE currency IN ('INR', 'USD');
DROP INDEX IF EXISTS one_system_account_per_currency;
