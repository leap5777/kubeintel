-- Tag-based cost allocations: daily costs rolled up by Kubernetes label key+value.
-- One row per (cluster, date, label_key, label_value) — populated by the cost engine
-- by joining workload_daily_costs with pod_labels.

CREATE TABLE IF NOT EXISTS tag_daily_costs (
    cluster_id    UUID          NOT NULL,
    date          DATE          NOT NULL,
    label_key     TEXT          NOT NULL,
    label_value   TEXT          NOT NULL,

    compute_cost  NUMERIC(12,8) NOT NULL DEFAULT 0,
    network_cost  NUMERIC(12,8) NOT NULL DEFAULT 0,
    total_cost    NUMERIC(12,8) NOT NULL DEFAULT 0,
    workload_count INTEGER       NOT NULL DEFAULT 0,

    updated_at    TIMESTAMPTZ   NOT NULL DEFAULT NOW(),

    PRIMARY KEY (cluster_id, date, label_key, label_value),

    CONSTRAINT fk_tag_daily_costs_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_tag_daily_costs_date  ON tag_daily_costs (date);
CREATE INDEX IF NOT EXISTS idx_tag_daily_costs_label ON tag_daily_costs (label_key, label_value);

-- Add network_cost to cluster_daily_costs (was missing from initial schema).
ALTER TABLE cluster_daily_costs
    ADD COLUMN IF NOT EXISTS network_cost NUMERIC(12,8) NOT NULL DEFAULT 0;

-- Add tx/rx totals to namespace_daily_costs (already in schema but ensure present).
ALTER TABLE namespace_daily_costs
    ADD COLUMN IF NOT EXISTS network_tx_gb NUMERIC(12,6),
    ADD COLUMN IF NOT EXISTS network_rx_gb NUMERIC(12,6);
