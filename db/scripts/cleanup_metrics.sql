-- Clears only the metric and label tables added in V9/V10.
-- Preserves: prometheus_sources, cloud_pricing, entity tables
-- (cloud_accounts, clusters, namespaces, workloads, nodes, assets).

TRUNCATE TABLE
    -- new label / metadata tables (V10)
    pv_labels,
    lb_labels,
    cluster_labels,

    -- new metrics table (V9)
    node_metrics,

    -- per-day cost rows that get re-populated on next run
    pv_daily_costs,
    lb_daily_costs,

    -- existing metrics (re-ingest to pick up new columns from V9)
    node_labels,
    namespace_labels,
    pod_labels,
    workload_metrics,
    namespace_metrics,
    node_daily_costs,
    workload_daily_costs,
    namespace_daily_costs,
    cluster_daily_costs,
    asset_daily_costs

CASCADE;
