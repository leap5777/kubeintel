package api

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AllocationHandler struct{ Pool *pgxpool.Pool }

// GET /api/v1/allocations/keys
// Query params: cluster_id (optional), date (default yesterday)
// Returns the distinct label keys that have cost data so the frontend can build a selector.
func (h *AllocationHandler) Keys(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	type keyRow struct {
		LabelKey    string  `json:"label_key"`
		ValueCount  int     `json:"value_count"`
		TotalCost   float64 `json:"total_cost"`
	}

	var query string
	var args []any
	if clusterID != "" {
		query = `SELECT label_key, COUNT(DISTINCT label_value), SUM(total_cost)
			FROM tag_daily_costs WHERE cluster_id=$1 AND date=$2
			GROUP BY label_key ORDER BY SUM(total_cost) DESC`
		args = []any{clusterID, date}
	} else {
		query = `SELECT label_key, COUNT(DISTINCT label_value), SUM(total_cost)
			FROM tag_daily_costs WHERE date=$1
			GROUP BY label_key ORDER BY SUM(total_cost) DESC`
		args = []any{date}
	}

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]keyRow, 0)
	for rows.Next() {
		var k keyRow
		rows.Scan(&k.LabelKey, &k.ValueCount, &k.TotalCost)
		result = append(result, k)
	}
	writeJSON(w, 200, map[string]any{"date": date.Format("2006-01-02"), "data": result})
}

// GET /api/v1/allocations
// Query params: cluster_id (optional), label_key (required), date (default yesterday), days (default 1)
// Returns cost breakdown by label value for the given key, with trend if days > 1.
func (h *AllocationHandler) Breakdown(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	labelKey := queryString(r, "label_key")
	if labelKey == "" {
		writeError(w, 400, "label_key is required")
		return
	}
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	days := queryInt(r, "days", 1)
	startDate := date.AddDate(0, 0, -(days - 1))

	type allocRow struct {
		LabelValue    string  `json:"label_value"`
		ComputeCost   float64 `json:"compute_cost"`
		StorageCost   float64 `json:"storage_cost"`
		LbCost        float64 `json:"lb_cost"`
		NetworkCost   float64 `json:"network_cost"`
		TotalCost     float64 `json:"total_cost"`
		WorkloadCount int     `json:"workload_count"`
		SharePct      float64 `json:"share_pct"`
	}

	var query string
	var args []any
	if clusterID != "" {
		query = `SELECT label_value,
			SUM(compute_cost), SUM(storage_cost), SUM(lb_cost), SUM(network_cost),
			SUM(total_cost), SUM(workload_count)
			FROM tag_daily_costs
			WHERE cluster_id=$1 AND label_key=$2 AND date >= $3 AND date <= $4
			GROUP BY label_value ORDER BY SUM(total_cost) DESC`
		args = []any{clusterID, labelKey, startDate, date}
	} else {
		query = `SELECT label_value,
			SUM(compute_cost), SUM(storage_cost), SUM(lb_cost), SUM(network_cost),
			SUM(total_cost), SUM(workload_count)
			FROM tag_daily_costs
			WHERE label_key=$1 AND date >= $2 AND date <= $3
			GROUP BY label_value ORDER BY SUM(total_cost) DESC`
		args = []any{labelKey, startDate, date}
	}

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]allocRow, 0)
	var grandTotal float64
	for rows.Next() {
		var a allocRow
		rows.Scan(&a.LabelValue, &a.ComputeCost, &a.StorageCost, &a.LbCost, &a.NetworkCost, &a.TotalCost, &a.WorkloadCount)
		grandTotal += a.TotalCost
		result = append(result, a)
	}
	for i := range result {
		if grandTotal > 0 {
			result[i].SharePct = result[i].TotalCost / grandTotal * 100
		}
	}
	writeJSON(w, 200, map[string]any{
		"label_key":   labelKey,
		"start_date":  startDate.Format("2006-01-02"),
		"end_date":    date.Format("2006-01-02"),
		"grand_total": grandTotal,
		"data":        result,
		"meta":        Meta{Total: len(result)},
	})
}
