-- Cost tables — daily aggregates per entity with metrics alongside costs.
-- Each table is keyed on (entity_id, date) so one row = one billing day.
-- Raw time-series metrics stay in namespace_metrics / workload_metrics;
-- these tables store the daily rollup used for cost reports and trending.

-- ── Convenience: generated date column on existing metric tables ──────────────
-- Avoids DATE(timestamp AT TIME ZONE 'UTC') in every query.

ALTER TABLE namespace_metrics
    ADD COLUMN IF NOT EXISTS date DATE
        GENERATED ALWAYS AS (CAST(timestamp AT TIME ZONE 'UTC' AS DATE)) STORED;

ALTER TABLE workload_metrics
    ADD COLUMN IF NOT EXISTS date DATE
        GENERATED ALWAYS AS (CAST(timestamp AT TIME ZONE 'UTC' AS DATE)) STORED;

CREATE INDEX IF NOT EXISTS idx_namespace_metrics_date ON namespace_metrics (namespace_id, date);
CREATE INDEX IF NOT EXISTS idx_workload_metrics_date  ON workload_metrics  (workload_id,  date);


-- ── Cluster-level daily costs ─────────────────────────────────────────────────
-- One row per cluster per calendar day.
-- Aggregates every cost dimension so a single query gives the full cluster bill.

CREATE TABLE cluster_daily_costs (
    cluster_id      UUID        NOT NULL,
    date            DATE        NOT NULL,

    -- EKS control-plane management fee
    eks_fee         NUMERIC(12,8) NOT NULL DEFAULT 0,
    -- Which pricing tier was active: perCluster | extendedSupport | *-ProvisionedTier
    eks_usage_type  TEXT        NOT NULL DEFAULT 'perCluster',

    -- Compute: sum of all node costs for the day
    compute_cost    NUMERIC(12,8) NOT NULL DEFAULT 0,
    -- Storage: sum of all PV costs for the day
    storage_cost    NUMERIC(12,8) NOT NULL DEFAULT 0,
    -- Network: sum of all LB base fees
    lb_cost         NUMERIC(12,8) NOT NULL DEFAULT 0,
    -- Network: estimated egress cost
    network_cost    NUMERIC(12,8) NOT NULL DEFAULT 0,

    total_cost      NUMERIC(12,8) NOT NULL DEFAULT 0,

    -- Snapshot of cluster-wide resource utilisation for the day
    node_count      SMALLINT,
    total_cpu_cores NUMERIC(8,2),
    total_ram_gb    NUMERIC(10,3),

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (cluster_id, date),

    CONSTRAINT fk_cluster_daily_costs_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_cluster_daily_costs_date ON cluster_daily_costs (date);


-- ── Node-level daily costs ────────────────────────────────────────────────────
-- One row per node per calendar day.
-- CPU and RAM costs split 50/50 of the node hourly rate by default.

CREATE TABLE node_daily_costs (
    node_id         UUID        NOT NULL,
    date            DATE        NOT NULL,

    -- Pricing metadata (snapshot from cloud_pricing at calculation time)
    instance_type   TEXT,
    purchase_type   TEXT,           -- ON_DEMAND | SPOT
    usd_per_hour    NUMERIC(12,8),

    -- How many hours the node was Ready in this 24-h window
    active_hours    NUMERIC(6,3)  NOT NULL DEFAULT 0,

    -- Cost split
    cpu_cost        NUMERIC(12,8) NOT NULL DEFAULT 0,
    ram_cost        NUMERIC(12,8) NOT NULL DEFAULT 0,
    total_cost      NUMERIC(12,8) NOT NULL DEFAULT 0,

    -- Capacity metrics (allocatable, not capacity — used as cost denominator)
    cpu_cores       NUMERIC(8,3),
    ram_gb          NUMERIC(10,3),

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (node_id, date),

    CONSTRAINT fk_node_daily_costs_node
        FOREIGN KEY (node_id)
        REFERENCES nodes(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_node_daily_costs_date ON node_daily_costs (date);


-- ── Namespace-level daily costs ───────────────────────────────────────────────
-- One row per namespace per calendar day.
-- Compute cost = sum of workload costs inside the namespace.
-- Storage and LB are attributed directly from PV / service ownership.

CREATE TABLE namespace_daily_costs (
    namespace_id         UUID        NOT NULL,
    date                 DATE        NOT NULL,

    -- Cost breakdown
    compute_cost         NUMERIC(12,8) NOT NULL DEFAULT 0,
    storage_cost         NUMERIC(12,8) NOT NULL DEFAULT 0,
    lb_cost              NUMERIC(12,8) NOT NULL DEFAULT 0,
    network_cost         NUMERIC(12,8) NOT NULL DEFAULT 0,
    total_cost           NUMERIC(12,8) NOT NULL DEFAULT 0,

    -- Average metrics across the day (from namespace_metrics rollup)
    avg_cpu_used_cores      NUMERIC(10,6),
    avg_cpu_requested_cores NUMERIC(10,6),
    avg_memory_used_gb      NUMERIC(10,4),
    avg_memory_requested_gb NUMERIC(10,4),

    -- Network I/O totals for the day
    network_rx_gb        NUMERIC(12,6),
    network_tx_gb        NUMERIC(12,6),

    -- Workload count for context
    workload_count       INTEGER,

    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (namespace_id, date),

    CONSTRAINT fk_namespace_daily_costs_namespace
        FOREIGN KEY (namespace_id)
        REFERENCES namespaces(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_namespace_daily_costs_date ON namespace_daily_costs (date);


-- ── Workload-level daily costs ────────────────────────────────────────────────
-- One row per pod/workload per calendar day.
-- Stores both the dollar cost and the metrics used to derive it so the
-- numbers are always reproducible without re-querying Prometheus.

CREATE TABLE workload_daily_costs (
    workload_id          UUID        NOT NULL,
    date                 DATE        NOT NULL,

    -- Cost breakdown
    cpu_cost             NUMERIC(12,8) NOT NULL DEFAULT 0,
    ram_cost             NUMERIC(12,8) NOT NULL DEFAULT 0,
    total_cost           NUMERIC(12,8) NOT NULL DEFAULT 0,

    -- Metrics that drove the cost (averages over active window)
    avg_cpu_used_cores      NUMERIC(10,6),
    avg_cpu_requested_cores NUMERIC(10,6),
    avg_memory_used_gb      NUMERIC(10,4),
    avg_memory_requested_gb NUMERIC(10,4),

    -- How many hours the pod was running
    active_hours         NUMERIC(6,3) NOT NULL DEFAULT 0,

    -- Network I/O totals for the day
    network_rx_gb        NUMERIC(12,6),
    network_tx_gb        NUMERIC(12,6),
    network_cost         NUMERIC(12,8) NOT NULL DEFAULT 0,

    -- Node the pod ran on (for auditability; node may be gone by query time)
    node_name            TEXT,

    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (workload_id, date),

    CONSTRAINT fk_workload_daily_costs_workload
        FOREIGN KEY (workload_id)
        REFERENCES workloads(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_workload_daily_costs_date ON workload_daily_costs (date);


-- ── PV (storage asset) daily costs ───────────────────────────────────────────
-- One row per PV per calendar day.
-- namespace_id is nullable — orphaned PVs (Bound to no claim, or claim in
-- a deleted namespace) still need a cost record.

CREATE TABLE pv_daily_costs (
    id              UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id      UUID        NOT NULL,
    namespace_id    UUID,               -- NULL if orphaned
    date            DATE        NOT NULL,

    -- Identity (PV name is stable; use it as a natural key within cluster+date)
    pv_name         TEXT        NOT NULL,

    -- Pricing metadata
    storageclass    TEXT,               -- gp2 | gp3 | io1 | io2 | st1 | sc1
    size_gb         NUMERIC(10,3),
    active_hours    NUMERIC(6,3) NOT NULL DEFAULT 0,
    usd_per_gb_hr   NUMERIC(14,10),

    cost            NUMERIC(12,8) NOT NULL DEFAULT 0,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (cluster_id, pv_name, date),

    CONSTRAINT fk_pv_daily_costs_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_pv_daily_costs_namespace
        FOREIGN KEY (namespace_id)
        REFERENCES namespaces(id)
        ON DELETE SET NULL
);

CREATE INDEX idx_pv_daily_costs_date        ON pv_daily_costs (date);
CREATE INDEX idx_pv_daily_costs_cluster     ON pv_daily_costs (cluster_id, date);
CREATE INDEX idx_pv_daily_costs_namespace   ON pv_daily_costs (namespace_id, date);


-- ── LB (network asset) daily costs ───────────────────────────────────────────
-- One row per Kubernetes Service of type LoadBalancer per calendar day.
-- namespace_id nullable for the same orphan reason as PVs.

CREATE TABLE lb_daily_costs (
    id              UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id      UUID        NOT NULL,
    namespace_id    UUID,
    date            DATE        NOT NULL,

    -- Identity
    service_name    TEXT        NOT NULL,

    -- Pricing metadata
    lb_type         TEXT,               -- alb | nlb | elb
    hostname        TEXT,               -- DNS name used for type detection
    active_hours    NUMERIC(6,3) NOT NULL DEFAULT 0,
    usd_per_hour    NUMERIC(12,8),

    cost            NUMERIC(12,8) NOT NULL DEFAULT 0,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (cluster_id, service_name, date),

    CONSTRAINT fk_lb_daily_costs_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_lb_daily_costs_namespace
        FOREIGN KEY (namespace_id)
        REFERENCES namespaces(id)
        ON DELETE SET NULL
);

CREATE INDEX idx_lb_daily_costs_date        ON lb_daily_costs (date);
CREATE INDEX idx_lb_daily_costs_cluster     ON lb_daily_costs (cluster_id, date);
CREATE INDEX idx_lb_daily_costs_namespace   ON lb_daily_costs (namespace_id, date);


-- ── Asset-level daily costs ───────────────────────────────────────────────────
-- One row per physical infrastructure asset per calendar day.
-- This is the backing table for the "Assets" section in cost reports —
-- it shows every billable asset as its own line item.
--
-- asset_type covers four kinds:
--   'eks_cluster' — EKS control-plane management fee (one per cluster)
--   'node'        — EC2 compute node
--   'pv'          — EBS-backed PersistentVolume
--   'lb'          — Kubernetes Service of type LoadBalancer
--
-- asset_name is the human-readable identifier:
--   eks_cluster → cluster name
--   node        → node hostname (e.g. ip-172-31-30-198.ap-south-1.compute.internal)
--   pv          → PV name (e.g. pvc-abc123)
--   lb          → Kubernetes service name (e.g. kube-prometheus-kube-prome-prometheus)
--
-- metadata holds asset-type-specific fields as JSONB to avoid sparse columns:
--   eks_cluster → { "usage_type": "perCluster", "region": "ap-south-1" }
--   node        → { "instance_type": "t3.medium", "purchase_type": "ON_DEMAND",
--                   "cpu_cores": 2, "ram_gb": 4.0, "az": "ap-south-1c" }
--   pv          → { "storageclass": "gp2", "size_gb": 20.0, "namespace": "monitoring" }
--   lb          → { "lb_type": "alb", "hostname": "a48b...elb.amazonaws.com",
--                   "namespace": "monitoring" }

CREATE TABLE asset_daily_costs (
    id              UUID          PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id      UUID          NOT NULL,
    date            DATE          NOT NULL,

    -- What kind of asset this row represents
    asset_type      TEXT          NOT NULL,
    -- Stable identifier for the asset within the cluster
    asset_name      TEXT          NOT NULL,

    -- Pricing snapshot (stored here so cost is reproducible without re-joining cloud_pricing)
    usd_per_hour    NUMERIC(12,8),
    active_hours    NUMERIC(6,3)  NOT NULL DEFAULT 0,
    cost            NUMERIC(12,8) NOT NULL DEFAULT 0,

    -- Asset-type-specific detail (see column comment above for per-type keys)
    metadata        JSONB,

    created_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),

    -- One row per (cluster, asset type, asset name, day)
    CONSTRAINT uq_asset_daily_costs
        UNIQUE (cluster_id, asset_type, asset_name, date),

    CONSTRAINT chk_asset_type
        CHECK (asset_type IN ('eks_cluster', 'node', 'pv', 'lb')),

    CONSTRAINT fk_asset_daily_costs_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);

-- Fetch all assets for a cluster on a given date (the "Assets" report query)
CREATE INDEX idx_asset_daily_costs_cluster_date
    ON asset_daily_costs (cluster_id, date);

-- Fetch all assets of a given type across clusters on a date (cross-cluster view)
CREATE INDEX idx_asset_daily_costs_type_date
    ON asset_daily_costs (asset_type, date);
