-- Label tables: store Kubernetes labels scraped from Prometheus.
-- One row per entity per scrape date. Labels are stored as JSONB so
-- any label key/value pair can be queried without schema changes.
--
-- kube_pod_labels      → pod_labels       (includes owner from kube_pod_owner)
-- kube_namespace_labels→ namespace_labels
-- kube_node_labels     → node_labels
-- (cluster labels derived from kube_node_labels topology labels)

-- ── pod_labels ────────────────────────────────────────────────────────────────
-- One row per pod per date.
-- owner_kind: Deployment | DaemonSet | StatefulSet | Job | CronJob | Pod
-- owner_name: name of the controlling workload

CREATE TABLE pod_labels (
    workload_id  UUID        NOT NULL,
    date         DATE        NOT NULL,
    owner_kind   TEXT,
    owner_name   TEXT,
    labels       JSONB       NOT NULL DEFAULT '{}',
    scraped_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (workload_id, date),

    CONSTRAINT fk_pod_labels_workload
        FOREIGN KEY (workload_id)
        REFERENCES workloads(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_pod_labels_labels ON pod_labels USING GIN (labels);


-- ── namespace_labels ──────────────────────────────────────────────────────────

CREATE TABLE namespace_labels (
    namespace_id UUID        NOT NULL,
    date         DATE        NOT NULL,
    labels       JSONB       NOT NULL DEFAULT '{}',
    scraped_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (namespace_id, date),

    CONSTRAINT fk_namespace_labels_namespace
        FOREIGN KEY (namespace_id)
        REFERENCES namespaces(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_namespace_labels_labels ON namespace_labels USING GIN (labels);


-- ── node_labels ───────────────────────────────────────────────────────────────
-- Includes topology/capacity labels useful for grouping:
--   az            ← label_topology_kubernetes_io_zone
--   region        ← label_topology_kubernetes_io_region
--   instance_type ← label_node_kubernetes_io_instance_type
--   capacity_type ← label_eks_amazonaws_com_capacity_type (ON_DEMAND | SPOT)
--   nodegroup     ← label_eks_amazonaws_com_nodegroup

CREATE TABLE node_labels (
    node_id       UUID        NOT NULL,
    date          DATE        NOT NULL,
    az            TEXT,
    region        TEXT,
    instance_type TEXT,
    capacity_type TEXT,
    nodegroup     TEXT,
    labels        JSONB       NOT NULL DEFAULT '{}',
    scraped_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (node_id, date),

    CONSTRAINT fk_node_labels_node
        FOREIGN KEY (node_id)
        REFERENCES nodes(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_node_labels_az            ON node_labels (az);
CREATE INDEX idx_node_labels_capacity_type ON node_labels (capacity_type);
CREATE INDEX idx_node_labels_labels        ON node_labels USING GIN (labels);
