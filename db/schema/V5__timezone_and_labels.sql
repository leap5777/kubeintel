-- Two concerns addressed here:
--
-- 1. Timezone-aware day windows
--    Prometheus stores everything in UTC. Cost days must align with the
--    cluster's local calendar day, not UTC. e.g. ap-south-1 (IST = UTC+5:30):
--      "2026-05-24" = 2026-05-23 18:30:00 UTC → 2026-05-24 18:30:00 UTC
--    timezone is stored per prometheus_source so it can be overridden
--    independently of the region (e.g. on-prem clusters).
--
-- 2. Resource type and labels
--    kube_pod_owner tells us whether a pod belongs to a Deployment,
--    DaemonSet, StatefulSet, Job, or CronJob. kube_pod_labels and
--    kube_namespace_labels carry team/department attribution tags.
--    These are added to the cost tables so reports can slice by workload
--    kind and by label without re-querying Prometheus.

-- ── prometheus_sources: add timezone ─────────────────────────────────────────
-- IANA timezone name — used to derive the UTC start/end of each local day
-- before issuing Prometheus range queries.
-- Defaults to 'UTC' so existing rows keep their current behaviour.

ALTER TABLE prometheus_sources
    ADD COLUMN IF NOT EXISTS timezone TEXT NOT NULL DEFAULT 'UTC';


-- ── workload_daily_costs: resource type + owner + labels ─────────────────────
-- resource_type  — the Kubernetes workload kind that owns this pod:
--                  Deployment | DaemonSet | StatefulSet | Job | CronJob | Pod
-- owner_name     — name of the owning workload (Deployment name, etc.)
--                  NULL for standalone pods with no controller.
-- labels         — subset of pod labels useful for cost attribution,
--                  e.g. {"team": "platform", "env": "prod", "app": "api-server"}
--                  Populated from kube_pod_labels at scrape time.

ALTER TABLE workload_daily_costs
    ADD COLUMN IF NOT EXISTS resource_type TEXT,
    ADD COLUMN IF NOT EXISTS owner_name    TEXT,
    ADD COLUMN IF NOT EXISTS labels        JSONB;

CREATE INDEX IF NOT EXISTS idx_workload_daily_costs_resource_type
    ON workload_daily_costs (resource_type);

-- Partial index: find all pods for a given team label without a full table scan.
CREATE INDEX IF NOT EXISTS idx_workload_daily_costs_labels
    ON workload_daily_costs USING GIN (labels);


-- ── namespace_daily_costs: labels ────────────────────────────────────────────
-- labels — namespace labels for team/department grouping,
--          e.g. {"team": "platform", "department": "engineering"}
--          Populated from kube_namespace_labels at scrape time.

ALTER TABLE namespace_daily_costs
    ADD COLUMN IF NOT EXISTS labels JSONB;

CREATE INDEX IF NOT EXISTS idx_namespace_daily_costs_labels
    ON namespace_daily_costs USING GIN (labels);


-- ── node_daily_costs: AZ and capacity type ───────────────────────────────────
-- az            — availability zone (e.g. ap-south-1c)
--                 Sourced from label_topology_kubernetes_io_zone in kube_node_labels.
-- capacity_type — ON_DEMAND | SPOT
--                 Sourced from label_eks_amazonaws_com_capacity_type.
-- nodegroup     — EKS node group name, useful for grouping spot/on-demand pools.

ALTER TABLE node_daily_costs
    ADD COLUMN IF NOT EXISTS az            TEXT,
    ADD COLUMN IF NOT EXISTS capacity_type TEXT,
    ADD COLUMN IF NOT EXISTS nodegroup     TEXT;

CREATE INDEX IF NOT EXISTS idx_node_daily_costs_az
    ON node_daily_costs (az);

CREATE INDEX IF NOT EXISTS idx_node_daily_costs_capacity_type
    ON node_daily_costs (capacity_type);
