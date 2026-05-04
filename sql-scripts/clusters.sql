CREATE TABLE clusters (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name TEXT NOT NULL UNIQUE,
    cloud_account_id UUID NOT NULL,
    region TEXT,
    environment TEXT,
    last_seen TIMESTAMPTZ,
    status TEXT,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_cluster_account
        FOREIGN KEY (cloud_account_id)
        REFERENCES cloud_accounts(id)
        ON DELETE CASCADE
);
-- INSERT INTO clusters (name, cloud, region, environment, last_seen, status)
-- VALUES ($1, $2, $3, $4, NOW(), $5)
-- ON CONFLICT (name)
-- DO UPDATE SET
--     last_seen = NOW(),
--     status = EXCLUDED.status
-- RETURNING id;
-- ALTER TABLE clusters
-- ADD COLUMN cloud_account_id UUID;

-- ALTER TABLE clusters
-- ADD CONSTRAINT fk_cluster_account
-- FOREIGN KEY (cloud_account_id)
-- REFERENCES cloud_accounts(id)
-- ON DELETE SET NULL;