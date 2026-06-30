-- Metadata/label tables for PVs, LBs, and clusters.
-- No cost columns — these are reference data read by the cost engine.

-- ── PV labels ─────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS pv_labels (
    cluster_id    UUID   NOT NULL,
    pv_name       TEXT   NOT NULL,
    date          DATE   NOT NULL,

    storageclass  TEXT,
    ebs_volume_id TEXT,
    pvc_name      TEXT,
    namespace     TEXT,
    phase         TEXT,

    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (cluster_id, pv_name, date),

    CONSTRAINT fk_pv_labels_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_pv_labels_date ON pv_labels (cluster_id, date);

-- ── LB labels ─────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS lb_labels (
    cluster_id    UUID   NOT NULL,
    service_name  TEXT   NOT NULL,
    date          DATE   NOT NULL,

    namespace     TEXT,
    hostname      TEXT,
    lb_type       TEXT,   -- alb | nlb | elb

    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (cluster_id, service_name, date),

    CONSTRAINT fk_lb_labels_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_lb_labels_date ON lb_labels (cluster_id, date);

-- ── Cluster labels ────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS cluster_labels (
    cluster_id     UUID   NOT NULL,
    date           DATE   NOT NULL,

    region         TEXT,
    cloud_provider TEXT,
    node_count     SMALLINT,

    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (cluster_id, date),

    CONSTRAINT fk_cluster_labels_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_cluster_labels_date ON cluster_labels (date);
