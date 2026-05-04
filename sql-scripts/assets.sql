CREATE TABLE assets (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    cloud_account_id UUID NOT NULL,
    cluster_id UUID,
    type TEXT NOT NULL,
    name TEXT NOT NULL,
    external_id TEXT,
    metadata JSONB,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_asset_account
        FOREIGN KEY(cloud_account_id)
        REFERENCES cloud_accounts(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_asset_cluster
        FOREIGN KEY(cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);