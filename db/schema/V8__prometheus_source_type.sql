-- Distinguish single-cluster from federated Prometheus endpoints.
--
-- source_type = 'single'    (default)
--   Prometheus scrapes exactly one cluster. The `cluster` label may be absent
--   from metrics. All ingested data is associated with the cluster linked via
--   cluster_id. If cluster_id is not yet set it is auto-populated on first run.
--
-- source_type = 'federated'
--   Prometheus aggregates multiple clusters. The `cluster` label is present in
--   every metric and is used to route data to the correct cluster record.

ALTER TABLE prometheus_sources
    ADD COLUMN IF NOT EXISTS source_type TEXT NOT NULL DEFAULT 'single'
        CONSTRAINT chk_source_type CHECK (source_type IN ('single', 'federated'));
