# KubeIntel API Reference

Base URL: `http://localhost:8080/api/v1`

All responses are JSON. Dates use `YYYY-MM-DD` format. Costs are in USD.

---

## Common Query Parameters

| Param | Type | Default | Description |
|---|---|---|---|
| `cluster_id` | UUID string | _(all clusters)_ | Filter to a specific cluster |
| `date` | `YYYY-MM-DD` | Yesterday | Reference date for daily snapshots |
| `days` | int | 30 | Look-back window for trend/period queries |
| `limit` | int | 10–50 | Max rows returned |

---

## 1. Dashboard & Overview

### `GET /dashboard/summary`

Returns the top-level KPIs for the dashboard header cards.

**Query params:** `cluster_id`, `days`

**Response:**
```json
{
  "total_cost": 142.50,
  "prev_period_cost": 135.20,
  "trend_pct": 5.4,
  "active_clusters": 2,
  "avg_efficiency_pct": 62.3,
  "wasted_spend": 23.80,
  "potential_savings": 16.66,
  "compute_cost": 90.10,
  "storage_cost": 8.40,
  "lb_cost": 12.00,
  "network_cost": 32.00
}
```

| Field | Description |
|---|---|
| `total_cost` | Summed cluster cost for the period |
| `prev_period_cost` | Same-length prior period for trend comparison |
| `trend_pct` | % change vs previous period (positive = more expensive) |
| `avg_efficiency_pct` | (cpu_used/cpu_req + mem_used/mem_req) / 2 × 100 |
| `wasted_spend` | Cost attributed to idle resources |
| `potential_savings` | 70% of wasted spend (actionable portion) |

---

### `GET /dashboard/cost-trend`

Time-series cost data broken down by resource type for the trend chart.

**Query params:** `cluster_id`, `days`

**Response:**
```json
{
  "data": [
    {
      "date": "2026-05-01",
      "compute_cost": 5.20,
      "storage_cost": 0.45,
      "lb_cost": 0.57,
      "network_cost": 2.10,
      "total_cost": 8.32
    }
  ]
}
```

---

### `GET /dashboard/top-namespaces`

Top namespaces by cost for the dashboard table, with efficiency scores.

**Query params:** `cluster_id`, `date`, `limit` (default 10)

**Response:**
```json
{
  "date": "2026-05-22",
  "data": [
    {
      "namespace_id": "uuid",
      "namespace_name": "kube-system",
      "cluster_id": "uuid",
      "total_cost": 3.36,
      "compute_cost": 0.78,
      "storage_cost": 0.00,
      "network_cost": 2.58,
      "efficiency_pct": 68.4,
      "workload_count": 13
    }
  ]
}
```

---

## 2. Cluster Management

### `GET /clusters`

Lists all clusters with provider info, capacity, and 30-day cost.

**Response:**
```json
{
  "data": [
    {
      "cluster_id": "uuid",
      "cluster_name": "prod-ap-south-1",
      "provider": "aws",
      "region": "ap-south-1",
      "node_count": 2,
      "total_cpu_cores": 4.0,
      "total_ram_gb": 8.0,
      "monthly_cost": 280.50,
      "daily_cost": 9.35,
      "efficiency_pct": 61.2,
      "status": "active",
      "last_seen": "2026-05-22"
    }
  ],
  "meta": { "total": 1 }
}
```

---

### `GET /clusters/{clusterID}`

Single cluster detail with 30-day cost breakdown by resource type.

**Path param:** `clusterID` — cluster UUID

**Response:**
```json
{
  "cluster_id": "uuid",
  "cluster_name": "prod-ap-south-1",
  "provider": "aws",
  "region": "ap-south-1",
  "node_count": 2,
  "total_cpu_cores": 4.0,
  "total_ram_gb": 8.0,
  "monthly_cost": 280.50,
  "daily_cost": 9.35,
  "efficiency_pct": 61.2,
  "status": "active",
  "last_seen": "2026-05-22",
  "eks_fee_monthly": 72.00,
  "compute_cost_monthly": 140.00,
  "storage_cost_monthly": 12.50,
  "lb_cost_monthly": 17.20,
  "network_cost_monthly": 38.80
}
```

---

## 3. Efficiency Dashboard

### `GET /efficiency/summary`

Aggregate efficiency KPIs: wasted spend, low-efficiency namespace count, potential savings.

**Query params:** `cluster_id`, `days`

**Response:**
```json
{
  "avg_efficiency_pct": 62.3,
  "total_wasted_spend": 23.80,
  "potential_savings": 16.66,
  "low_efficiency_namespace_count": 4,
  "efficiency_threshold": 40.0
}
```

`low_efficiency_namespace_count` — namespaces where `(cpu_eff + mem_eff)/2 < threshold`.

---

### `GET /efficiency/namespaces`

Per-namespace efficiency analysis with wasted CPU/memory costs and WASTEFUL flags.

**Query params:** `cluster_id`, `date`, `limit` (default 50)

**Response:**
```json
{
  "date": "2026-05-22",
  "data": [
    {
      "namespace_id": "uuid",
      "namespace_name": "monitoring",
      "cluster_id": "uuid",
      "total_cost": 1.77,
      "cpu_used_cores": 0.12,
      "cpu_requested_cores": 0.80,
      "mem_used_gb": 1.2,
      "mem_requested_gb": 2.0,
      "wasted_cpu_pct": 85.0,
      "wasted_cpu_cost": 0.38,
      "wasted_mem_pct": 40.0,
      "wasted_mem_cost": 0.18,
      "total_wasted": 0.56,
      "efficiency_pct": 37.5,
      "is_wasteful": true
    }
  ],
  "meta": { "total": 12 }
}
```

`is_wasteful` is `true` when `efficiency_pct < 40`.

---

## 4. Cost Explorer

### `GET /cost-explorer/namespaces`

Namespace-level cost breakdown for a cluster on a given day.

**Query params:** `cluster_id` _(required)_, `date`

**Response:**
```json
{
  "cluster_id": "uuid",
  "date": "2026-05-22",
  "data": [
    {
      "namespace_id": "uuid",
      "name": "kube-system",
      "total_cost": 3.36,
      "compute_cost": 0.78,
      "storage_cost": 0.00,
      "lb_cost": 0.00,
      "network_cost": 2.58,
      "cpu_used_cores": 0.35,
      "cpu_requested_cores": 0.80,
      "mem_used_gb": 0.9,
      "mem_requested_gb": 1.5,
      "workload_count": 13
    }
  ]
}
```

---

### `GET /cost-explorer/workloads`

Workload-level costs within a namespace.

**Query params:** `namespace_id` _(required)_, `date`

**Response:**
```json
{
  "namespace_id": "uuid",
  "date": "2026-05-22",
  "data": [
    {
      "workload_id": "uuid",
      "name": "coredns",
      "type": "Deployment",
      "node_name": "ip-172-31-30-198.ap-south-1.compute.internal",
      "total_cost": 0.42,
      "cpu_cost": 0.18,
      "ram_cost": 0.18,
      "network_cost": 0.06,
      "cpu_used_cores": 0.02,
      "cpu_requested_cores": 0.10,
      "mem_used_gb": 0.04,
      "mem_requested_gb": 0.07,
      "active_hours": 24.0,
      "network_tx_gb": 0.55,
      "network_rx_gb": 0.60
    }
  ]
}
```

---

### `GET /cost-explorer/workloads/{workloadID}`

Single workload detail including namespace and cluster context.

**Path param:** `workloadID` — workload UUID  
**Query params:** `date`

**Response:**
```json
{
  "workload_id": "uuid",
  "name": "coredns",
  "type": "Deployment",
  "namespace_id": "uuid",
  "namespace_name": "kube-system",
  "cluster_id": "uuid",
  "node_name": "ip-172-31-30-198.ap-south-1.compute.internal",
  "total_cost": 0.42,
  "cpu_cost": 0.18,
  "ram_cost": 0.18,
  "network_cost": 0.06,
  "cpu_used_cores": 0.02,
  "cpu_requested_cores": 0.10,
  "mem_used_gb": 0.04,
  "mem_requested_gb": 0.07,
  "active_hours": 24.0,
  "network_tx_gb": 0.55,
  "network_rx_gb": 0.60
}
```

---

## 5. Cost Allocations

### `GET /allocations/keys`

Returns all label keys that have tag cost data, ordered by total cost. Use this to populate the label key selector in the Allocations UI.

**Query params:** `cluster_id`, `date`

**Response:**
```json
{
  "date": "2026-05-22",
  "data": [
    { "label_key": "department",  "value_count": 3,  "total_cost": 6.62 },
    { "label_key": "app",         "value_count": 7,  "total_cost": 1.04 },
    { "label_key": "environment", "value_count": 2,  "total_cost": 0.85 }
  ]
}
```

---

### `GET /allocations`

Cost breakdown by label value for a specific label key. Powers the allocation donut chart and table.

**Query params:** `label_key` _(required)_, `cluster_id`, `date`, `days` (default 1 — single day; increase for period totals)

**Response:**
```json
{
  "label_key": "department",
  "start_date": "2026-05-22",
  "end_date": "2026-05-22",
  "grand_total": 6.62,
  "data": [
    {
      "label_value": "nexus",
      "compute_cost": 0.78,
      "storage_cost": 0.00,
      "lb_cost": 0.00,
      "network_cost": 2.58,
      "total_cost": 3.36,
      "workload_count": 13,
      "share_pct": 50.8
    },
    {
      "label_value": "nova",
      "compute_cost": 0.09,
      "storage_cost": 0.11,
      "lb_cost": 0.57,
      "network_cost": 1.00,
      "total_cost": 1.77,
      "workload_count": 5,
      "share_pct": 26.7
    }
  ],
  "meta": { "total": 3 }
}
```

---

## 6. Assets

### `GET /assets/summary`

Asset counts and costs grouped by type — drives the Assets dashboard header cards.

**Query params:** `cluster_id`, `date`

**Response:**
```json
{
  "date": "2026-05-22",
  "total_count": 9,
  "total_daily": 9.35,
  "total_monthly": 280.50,
  "by_type": [
    { "asset_type": "node",        "count": 2, "daily_cost": 4.80, "monthly_cost": 144.00 },
    { "asset_type": "eks_cluster", "count": 1, "daily_cost": 2.40, "monthly_cost": 72.00 },
    { "asset_type": "lb",          "count": 3, "daily_cost": 1.72, "monthly_cost": 51.60 },
    { "asset_type": "pv",          "count": 3, "daily_cost": 0.35, "monthly_cost": 10.50 }
  ]
}
```

---

### `GET /assets`

Paginated asset list with metadata (instance type, AZ, storage class, etc.).

**Query params:** `cluster_id`, `asset_type` (`node` | `pv` | `lb` | `eks_cluster`), `date`, `page` (default 1), `page_size` (default 50)

**Response:**
```json
{
  "date": "2026-05-22",
  "page": 1,
  "page_size": 50,
  "data": [
    {
      "asset_name": "ip-172-31-30-198.ap-south-1.compute.internal",
      "asset_type": "node",
      "cluster_id": "uuid",
      "cluster_name": "prod-ap-south-1",
      "provider": "aws",
      "usd_per_hour": 0.0416,
      "active_hours": 24.0,
      "daily_cost": 0.998,
      "metadata": {
        "instance_type": "t3.medium",
        "az": "ap-south-1c",
        "cpu_cores": 2,
        "ram_gb": 4.0,
        "disk_gb": 0,
        "disk_cost": 0,
        "capacity_type": "ON_DEMAND"
      }
    }
  ]
}
```

**Metadata fields by asset_type:**

| Type | Fields |
|---|---|
| `node` | `instance_type`, `az`, `cpu_cores`, `ram_gb`, `disk_gb`, `disk_cost`, `capacity_type` |
| `pv` | `storageclass`, `size_gb` |
| `lb` | `lb_type` |
| `eks_cluster` | `usage_type`, `region` |

---

## 7. Network Costs

### `GET /network/summary`

Aggregate network cost broken down by traffic class (internet egress, inter-zone, cross-region).

**Query params:** `cluster_id`, `days`

> **Note:** Currently all traffic is classified as internet egress using flat per-GB pricing. Inter-zone and cross-region breakdowns require per-flow destination IPs (not available from standard Prometheus `container_network_*` metrics) and are reserved for a future release.

**Response:**
```json
{
  "total_network_cost": 109.00,
  "internet_egress_cost": 109.00,
  "inter_zone_cost": 0,
  "cross_region_cost": 0,
  "total_tx_gb": 997.2,
  "total_rx_gb": 1050.0,
  "days_in_range": 30
}
```

---

### `GET /network/by-namespace`

Network cost per namespace, ordered by cost, with share percentage for horizontal bar chart.

**Query params:** `cluster_id`, `date`, `limit` (default 20)

**Response:**
```json
{
  "date": "2026-05-22",
  "total_cost": 3.63,
  "data": [
    {
      "namespace_id": "uuid",
      "namespace_name": "kube-system",
      "cluster_id": "uuid",
      "network_cost": 2.58,
      "tx_gb": 23.6,
      "rx_gb": 24.1,
      "share_pct": 71.1
    }
  ],
  "meta": { "total": 3 }
}
```

---

## Error Responses

All errors return a JSON body with an `error` field:

```json
{ "error": "cluster_id is required" }
```

| HTTP Status | Meaning |
|---|---|
| 400 | Bad request — invalid or missing parameter |
| 404 | Resource not found |
| 500 | Internal server error |

---

## Changelog

| Version | Date | Change |
|---|---|---|
| v1.0 | 2026-05-24 | Initial API — dashboard, clusters, efficiency, cost explorer, allocations, assets, network |
