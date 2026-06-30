-- Truncate all data tables in dependency order (children first).
-- prometheus_sources is intentionally excluded.

TRUNCATE TABLE
    -- label / metadata tables
    pod_labels,
    namespace_labels,
    node_labels,
    pv_labels,
    lb_labels,
    cluster_labels,

    -- metrics tables
    workload_metrics,
    namespace_metrics,
    node_metrics,

    -- cost tables
    workload_daily_costs,
    namespace_daily_costs,
    node_daily_costs,
    cluster_daily_costs,
    pv_daily_costs,
    lb_daily_costs,
    asset_daily_costs,

    -- pricing
    cloud_pricing,

    -- entity tables (leaf → root)
    assets,
    workloads,
    nodes,
    namespaces,
    clusters,
    cloud_accounts

CASCADE;
