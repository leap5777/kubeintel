-- Extend tag_daily_costs with storage and LB cost columns so PV and LB
-- costs can also be attributed by label.
ALTER TABLE tag_daily_costs
    ADD COLUMN IF NOT EXISTS storage_cost NUMERIC(12,8) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS lb_cost      NUMERIC(12,8) NOT NULL DEFAULT 0;
