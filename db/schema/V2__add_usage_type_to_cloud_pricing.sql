-- Add usage_type to cloud_pricing to distinguish EKS billing tiers:
--   'NA'                  — all non-EKS resources (EC2, EBS, LB, NAT, network)
--   'perCluster'          — standard EKS cluster management fee ($0.10/hr)
--   'extendedSupport'     — cluster running a k8s version past standard EOL ($0.50/hr)
--   'XL-ProvisionedTier'  — EKS Zonal Shift / Provisioned Tier sizes ($1.65–$13.90/hr)
--   '2XL-ProvisionedTier'
--   '4XL-ProvisionedTier'
--   '8XL-ProvisionedTier'
--
-- usage_type joins the PRIMARY KEY so multiple EKS tiers can coexist for the
-- same (provider, region, instance_type='eks.cluster', os='NA', price_type='ondemand').

ALTER TABLE cloud_pricing
    ADD COLUMN usage_type TEXT NOT NULL DEFAULT 'NA';

-- Rebuild the primary key to include usage_type.
ALTER TABLE cloud_pricing DROP CONSTRAINT cloud_pricing_pkey;

ALTER TABLE cloud_pricing
    ADD PRIMARY KEY (provider, region, instance_type, os, price_type, usage_type);
