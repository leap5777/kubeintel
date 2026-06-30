package api

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type NetworkHandler struct{ Pool *pgxpool.Pool }

// GET /api/v1/network/summary
// Query params: cluster_id (optional), days (default 30)
// Returns aggregate network costs split by estimated traffic class.
// Note: since we use flat egress pricing (no per-destination IP from Prometheus),
// all network cost is classified as internet_egress. Inter-zone/cross-region
// columns are reserved for future per-flow data.
func (h *NetworkHandler) Summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	days := queryInt(r, "days", 30)
	end := time.Now().UTC().Truncate(24 * time.Hour)
	start := end.AddDate(0, 0, -days)

	type result struct {
		TotalNetworkCost    float64 `json:"total_network_cost"`
		InternetEgressCost  float64 `json:"internet_egress_cost"`
		InterZoneCost       float64 `json:"inter_zone_cost"`
		CrossRegionCost     float64 `json:"cross_region_cost"`
		TotalTxGB           float64 `json:"total_tx_gb"`
		TotalRxGB           float64 `json:"total_rx_gb"`
		DaysInRange         int     `json:"days_in_range"`
	}

	var netCost, txGB, rxGB float64
	if clusterID != "" {
		h.Pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(network_cost),0),
				COALESCE(SUM(network_tx_gb),0), COALESCE(SUM(network_rx_gb),0)
			FROM namespace_daily_costs ndc
			JOIN namespaces ns ON ns.id = ndc.namespace_id
			WHERE ns.cluster_id=$1 AND ndc.date >= $2 AND ndc.date < $3
		`, clusterID, start, end).Scan(&netCost, &txGB, &rxGB)
	} else {
		h.Pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(network_cost),0),
				COALESCE(SUM(network_tx_gb),0), COALESCE(SUM(network_rx_gb),0)
			FROM namespace_daily_costs
			WHERE date >= $1 AND date < $2
		`, start, end).Scan(&netCost, &txGB, &rxGB)
	}

	writeJSON(w, 200, result{
		TotalNetworkCost:   netCost,
		InternetEgressCost: netCost, // all traffic classified as internet egress (flat pricing)
		InterZoneCost:      0,
		CrossRegionCost:    0,
		TotalTxGB:          txGB,
		TotalRxGB:          rxGB,
		DaysInRange:        days,
	})
}

// GET /api/v1/network/by-namespace
// Query params: cluster_id (optional), date (default yesterday), limit (default 20)
func (h *NetworkHandler) ByNamespace(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	limit := queryInt(r, "limit", 20)

	type nsNet struct {
		NamespaceID   string  `json:"namespace_id"`
		NamespaceName string  `json:"namespace_name"`
		ClusterID     string  `json:"cluster_id"`
		NetworkCost   float64 `json:"network_cost"`
		TxGB          float64 `json:"tx_gb"`
		RxGB          float64 `json:"rx_gb"`
		SharePct      float64 `json:"share_pct"`
	}

	var query string
	var args []any
	if clusterID != "" {
		query = `SELECT ndc.namespace_id::text, ns.name, ns.cluster_id::text,
			COALESCE(ndc.network_cost,0), COALESCE(ndc.network_tx_gb,0), COALESCE(ndc.network_rx_gb,0)
			FROM namespace_daily_costs ndc
			JOIN namespaces ns ON ns.id = ndc.namespace_id
			WHERE ns.cluster_id=$1 AND ndc.date=$2
			ORDER BY ndc.network_cost DESC LIMIT $3`
		args = []any{clusterID, date, limit}
	} else {
		query = `SELECT ndc.namespace_id::text, ns.name, ns.cluster_id::text,
			COALESCE(ndc.network_cost,0), COALESCE(ndc.network_tx_gb,0), COALESCE(ndc.network_rx_gb,0)
			FROM namespace_daily_costs ndc
			JOIN namespaces ns ON ns.id = ndc.namespace_id
			WHERE ndc.date=$1
			ORDER BY ndc.network_cost DESC LIMIT $2`
		args = []any{date, limit}
	}

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]nsNet, 0)
	var total float64
	for rows.Next() {
		var n nsNet
		rows.Scan(&n.NamespaceID, &n.NamespaceName, &n.ClusterID, &n.NetworkCost, &n.TxGB, &n.RxGB)
		total += n.NetworkCost
		result = append(result, n)
	}
	for i := range result {
		if total > 0 {
			result[i].SharePct = result[i].NetworkCost / total * 100
		}
	}
	writeJSON(w, 200, map[string]any{
		"date":        date.Format("2006-01-02"),
		"total_cost":  total,
		"data":        result,
		"meta":        Meta{Total: len(result)},
	})
}
