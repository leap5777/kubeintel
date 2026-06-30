-- Add disk capacity to node_metrics so the cost engine can price node EBS volumes.
-- disk_gb is the ephemeral-storage capacity from kube_node_status_capacity,
-- which corresponds to the root EBS volume size available to the node.

ALTER TABLE node_metrics
    ADD COLUMN IF NOT EXISTS disk_gb NUMERIC(10,3);

-- Add disk cost breakdown to node_daily_costs.
ALTER TABLE node_daily_costs
    ADD COLUMN IF NOT EXISTS disk_cost NUMERIC(12,8) NOT NULL DEFAULT 0;
