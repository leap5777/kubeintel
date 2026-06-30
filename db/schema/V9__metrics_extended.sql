-- Extend workload_metrics with pod→node mapping, active hours, and network I/O.
ALTER TABLE workload_metrics
    ADD COLUMN IF NOT EXISTS node_name    TEXT,
    ADD COLUMN IF NOT EXISTS active_hours NUMERIC(6,3),
    ADD COLUMN IF NOT EXISTS network_rx_gb NUMERIC(12,6),
    ADD COLUMN IF NOT EXISTS network_tx_gb NUMERIC(12,6);

-- Extend namespace_metrics with network I/O totals.
ALTER TABLE namespace_metrics
    ADD COLUMN IF NOT EXISTS network_rx_gb NUMERIC(12,6),
    ADD COLUMN IF NOT EXISTS network_tx_gb NUMERIC(12,6);

-- Node-level daily metrics: capacity and availability.
-- One row per node per calendar day — feeds node_daily_costs.
CREATE TABLE IF NOT EXISTS node_metrics (
    node_id      UUID        NOT NULL,
    date         DATE        NOT NULL,

    cpu_cores    NUMERIC(8,3),   -- allocatable vCPUs
    ram_gb       NUMERIC(10,3),  -- allocatable RAM in GB
    active_hours NUMERIC(6,3),   -- hours node was Ready

    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (node_id, date),

    CONSTRAINT fk_node_metrics_node
        FOREIGN KEY (node_id)
        REFERENCES nodes(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_node_metrics_date ON node_metrics (node_id, date);
