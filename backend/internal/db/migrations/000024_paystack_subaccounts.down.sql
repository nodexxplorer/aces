ALTER TABLE tenants
    DROP COLUMN IF EXISTS paystack_subaccount_code,
    DROP COLUMN IF EXISTS paystack_bank_code,
    DROP COLUMN IF EXISTS paystack_bank_name,
    DROP COLUMN IF EXISTS paystack_account_number,
    DROP COLUMN IF EXISTS paystack_account_name;
