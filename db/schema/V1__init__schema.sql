CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TABLE cloud_accounts (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    provider TEXT NOT NULL,
    account_id TEXT NOT NULL,
    name TEXT,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT unique_account UNIQUE(provider, account_id)
);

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

CREATE TABLE namespaces (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id UUID NOT NULL,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_namespace_cluster
        FOREIGN KEY(cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_namespace_per_cluster
        UNIQUE(cluster_id, name)
);

CREATE TABLE nodes (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id UUID NOT NULL,
    name TEXT NOT NULL,
    instance_type TEXT,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_node_cluster
        FOREIGN KEY(cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_node_per_cluster
        UNIQUE(cluster_id, name)
);

CREATE TABLE workloads (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    namespace_id UUID NOT NULL,
    name TEXT NOT NULL,
    type TEXT DEFAULT 'pod',
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_workload_namespace
        FOREIGN KEY(namespace_id)
        REFERENCES namespaces(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_workload_per_namespace
        UNIQUE(namespace_id, name)
);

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

CREATE TABLE namespace_metrics (
    namespace_id UUID NOT NULL,
    timestamp TIMESTAMPTZ NOT NULL,

    cpu_used_cores NUMERIC,
    cpu_requested_cores NUMERIC,
    memory_used_gb NUMERIC,
    memory_requested_gb NUMERIC,
    storage_gb NUMERIC,
    gpu_requested NUMERIC,

    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_namespace_metrics_namespace
        FOREIGN KEY(namespace_id)
        REFERENCES namespaces(id)
        ON DELETE CASCADE,

    CONSTRAINT namespace_metrics_pk
        PRIMARY KEY(namespace_id, timestamp)
);

CREATE TABLE workload_metrics (
    workload_id UUID NOT NULL,
    timestamp TIMESTAMPTZ NOT NULL,

    cpu_used_cores NUMERIC,
    cpu_requested_cores NUMERIC,
    memory_used_gb NUMERIC,
    memory_requested_gb NUMERIC,

    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_workload_metrics_workload
        FOREIGN KEY(workload_id)
        REFERENCES workloads(id)
        ON DELETE CASCADE,

    CONSTRAINT workload_metrics_pk
        PRIMARY KEY(workload_id, timestamp)
);

CREATE TABLE cloud_pricing (
      -- identity
      provider        TEXT        NOT NULL,  -- 'aws','gcp','azure','digitalocean'
      region          TEXT        NOT NULL,
      instance_type   TEXT        NOT NULL,
      os              TEXT        NOT NULL,  -- 'linux','windows','NA' for non-compute
      price_type      TEXT        NOT NULL,  -- 'ondemand','spot','reserved','preemptible'

      -- always queried / filtered on
      usd_per_hour    NUMERIC(12,8) NOT NULL,
      vcpu            NUMERIC(6,2),
      memory_gb       NUMERIC(10,3),
      gpu_count       SMALLINT,
      gpu_type        TEXT,

      -- provider-specific but commonly used
      sku             TEXT,          -- AWS SKU, GCP SKU ID, Azure meter ID
      instance_family TEXT,          -- m5, n2, Dsv3 etc.
      storage_type    TEXT,          -- 'SSD','HDD','NVMe','NA'

      -- freshness
      fetched_at      TIMESTAMPTZ NOT NULL,
      source_url      TEXT,

      PRIMARY KEY (provider, region, instance_type, os, price_type)
);

