ALTER TABLE tenants
    ADD COLUMN IF NOT EXISTS paystack_subaccount_code TEXT,
    ADD COLUMN IF NOT EXISTS paystack_bank_code TEXT,
    ADD COLUMN IF NOT EXISTS paystack_bank_name TEXT,
    ADD COLUMN IF NOT EXISTS paystack_account_number VARCHAR(10),
    ADD COLUMN IF NOT EXISTS paystack_account_name TEXT;
