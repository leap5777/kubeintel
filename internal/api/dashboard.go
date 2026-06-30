package api

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type DashboardHandler struct{ Pool *pgxpool.Pool }

// GET /api/v1/dashboard/summary
// Query params: cluster_id (optional), days (default 30)
func (h *DashboardHandler) Summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	days := queryInt(r, "days", 30)
	endDate := time.Now().UTC().Truncate(24 * time.Hour)
	startDate := endDate.AddDate(0, 0, -days)

	type result struct {
		TotalCost        float64 `json:"total_cost"`
		PrevPeriodCost   float64 `json:"prev_period_cost"`
		TrendPct         float64 `json:"trend_pct"`
		ActiveClusters   int     `json:"active_clusters"`
		AvgEfficiencyPct float64 `json:"avg_efficiency_pct"`
		WastedSpend      float64 `json:"wasted_spend"`
		PotentialSavings float64 `json:"potential_savings"`
		ComputeCost      float64 `json:"compute_cost"`
		StorageCost      float64 `json:"storage_cost"`
		LbCost           float64 `json:"lb_cost"`
		NetworkCost      float64 `json:"network_cost"`
	}

	var res result

	// Current period totals
	row := h.Pool.QueryRow(ctx, buildDashboardSumQuery(clusterID),
		buildDashboardSumArgs(clusterID, startDate, endDate)...)
	if err := row.Scan(&res.TotalCost, &res.ComputeCost, &res.StorageCost, &res.LbCost, &res.NetworkCost); err != nil {
		writeError(w, 500, err.Error())
		return
	}

	// Previous period for trend
	prevStart := startDate.AddDate(0, 0, -days)
	prevRow := h.Pool.QueryRow(ctx, buildDashboardSumQuery(clusterID),
		buildDashboardSumArgs(clusterID, prevStart, startDate)...)
	_ = prevRow.Scan(&res.PrevPeriodCost, new(float64), new(float64), new(float64), new(float64))
	if res.PrevPeriodCost > 0 {
		res.TrendPct = (res.TotalCost - res.PrevPeriodCost) / res.PrevPeriodCost * 100
	}

	// Active clusters
	res.ActiveClusters = h.countActiveClusters(ctx, clusterID, endDate)

	// Efficiency & waste (based on cpu/ram request vs used across namespaces)
	res.AvgEfficiencyPct, res.WastedSpend = h.efficiencySummary(ctx, clusterID, startDate, endDate)
	res.PotentialSavings = res.WastedSpend * 0.7 // 70% of waste is actionable

	writeJSON(w, 200, res)
}

func buildDashboardSumQuery(clusterID string) string {
	if clusterID != "" {
		return `SELECT COALESCE(SUM(total_cost),0), COALESCE(SUM(compute_cost),0),
			COALESCE(SUM(storage_cost),0), COALESCE(SUM(lb_cost),0), COALESCE(SUM(network_cost),0)
			FROM cluster_daily_costs WHERE cluster_id = $1 AND date >= $2 AND date < $3`
	}
	return `SELECT COALESCE(SUM(total_cost),0), COALESCE(SUM(compute_cost),0),
		COALESCE(SUM(storage_cost),0), COALESCE(SUM(lb_cost),0), COALESCE(SUM(network_cost),0)
		FROM cluster_daily_costs WHERE date >= $1 AND date < $2`
}

func buildDashboardSumArgs(clusterID string, start, end time.Time) []any {
	if clusterID != "" {
		return []any{clusterID, start, end}
	}
	return []any{start, end}
}

func (h *DashboardHandler) countActiveClusters(ctx context.Context, clusterID string, asOf time.Time) int {
	var n int
	if clusterID != "" {
		h.Pool.QueryRow(ctx,
			`SELECT COUNT(DISTINCT cluster_id) FROM cluster_daily_costs WHERE cluster_id=$1 AND date=$2`,
			clusterID, asOf).Scan(&n)
	} else {
		h.Pool.QueryRow(ctx,
			`SELECT COUNT(DISTINCT cluster_id) FROM cluster_daily_costs WHERE date=$1`,
			asOf).Scan(&n)
	}
	return n
}

func (h *DashboardHandler) efficiencySummary(ctx context.Context, clusterID string, start, end time.Time) (effPct, wastedSpend float64) {
	// Efficiency = avg_cpu_used / avg_cpu_requested across namespaces, weighted by cost
	type row struct {
		totalCost, cpuUsed, cpuReq, memUsed, memReq float64
	}
	var query string
	var args []any
	if clusterID != "" {
		query = `SELECT COALESCE(SUM(ndc.total_cost),0),
			COALESCE(SUM(nm.cpu_used_cores),0), COALESCE(SUM(nm.cpu_requested_cores),0),
			COALESCE(SUM(nm.memory_used_gb),0), COALESCE(SUM(nm.memory_requested_gb),0)
			FROM namespace_daily_costs ndc
			JOIN namespaces ns ON ns.id = ndc.namespace_id
			LEFT JOIN namespace_metrics nm ON nm.namespace_id = ndc.namespace_id AND nm.date = ndc.date
			WHERE ns.cluster_id = $1 AND ndc.date >= $2 AND ndc.date < $3`
		args = []any{clusterID, start, end}
	} else {
		query = `SELECT COALESCE(SUM(ndc.total_cost),0),
			COALESCE(SUM(nm.cpu_used_cores),0), COALESCE(SUM(nm.cpu_requested_cores),0),
			COALESCE(SUM(nm.memory_used_gb),0), COALESCE(SUM(nm.memory_requested_gb),0)
			FROM namespace_daily_costs ndc
			LEFT JOIN namespace_metrics nm ON nm.namespace_id = ndc.namespace_id AND nm.date = ndc.date
			WHERE ndc.date >= $1 AND ndc.date < $2`
		args = []any{start, end}
	}

	var r row
	h.Pool.QueryRow(ctx, query, args...).Scan(&r.totalCost, &r.cpuUsed, &r.cpuReq, &r.memUsed, &r.memReq)

	cpuEff, memEff := 1.0, 1.0
	if r.cpuReq > 0 {
		cpuEff = r.cpuUsed / r.cpuReq
	}
	if r.memReq > 0 {
		memEff = r.memUsed / r.memReq
	}
	effPct = (cpuEff + memEff) / 2 * 100
	if effPct > 100 {
		effPct = 100
	}

	// Wasted spend = cost attributed to idle resources
	wastedFraction := 1 - (effPct / 100)
	wastedSpend = r.totalCost * wastedFraction
	return
}

// GET /api/v1/dashboard/cost-trend
// Query params: cluster_id (optional), days (default 30)
func (h *DashboardHandler) CostTrend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	days := queryInt(r, "days", 30)
	end := time.Now().UTC().Truncate(24 * time.Hour)
	start := end.AddDate(0, 0, -days)

	type point struct {
		Date        string  `json:"date"`
		ComputeCost float64 `json:"compute_cost"`
		StorageCost float64 `json:"storage_cost"`
		LbCost      float64 `json:"lb_cost"`
		NetworkCost float64 `json:"network_cost"`
		TotalCost   float64 `json:"total_cost"`
	}

	var query string
	var args []any
	if clusterID != "" {
		query = `SELECT date::text, COALESCE(SUM(compute_cost),0), COALESCE(SUM(storage_cost),0),
			COALESCE(SUM(lb_cost),0), COALESCE(SUM(network_cost),0), COALESCE(SUM(total_cost),0)
			FROM cluster_daily_costs WHERE cluster_id=$1 AND date >= $2 AND date < $3
			GROUP BY date ORDER BY date`
		args = []any{clusterID, start, end}
	} else {
		query = `SELECT date::text, COALESCE(SUM(compute_cost),0), COALESCE(SUM(storage_cost),0),
			COALESCE(SUM(lb_cost),0), COALESCE(SUM(network_cost),0), COALESCE(SUM(total_cost),0)
			FROM cluster_daily_costs WHERE date >= $1 AND date < $2
			GROUP BY date ORDER BY date`
		args = []any{start, end}
	}

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	points := make([]point, 0)
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.Date, &p.ComputeCost, &p.StorageCost, &p.LbCost, &p.NetworkCost, &p.TotalCost); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		points = append(points, p)
	}
	writeJSON(w, 200, map[string]any{"data": points})
}

// GET /api/v1/dashboard/top-namespaces
// Query params: cluster_id (optional), date (default yesterday), limit (default 10)
func (h *DashboardHandler) TopNamespaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	limit := queryInt(r, "limit", 10)

	type nsRow struct {
		NamespaceID   string  `json:"namespace_id"`
		NamespaceName string  `json:"namespace_name"`
		ClusterID     string  `json:"cluster_id"`
		TotalCost     float64 `json:"total_cost"`
		ComputeCost   float64 `json:"compute_cost"`
		StorageCost   float64 `json:"storage_cost"`
		NetworkCost   float64 `json:"network_cost"`
		EfficiencyPct float64 `json:"efficiency_pct"`
		WorkloadCount int     `json:"workload_count"`
	}

	var query string
	var args []any
	base := `SELECT ndc.namespace_id::text, ns.name, ns.cluster_id::text,
		COALESCE(ndc.total_cost,0), COALESCE(ndc.compute_cost,0),
		COALESCE(ndc.storage_cost,0), COALESCE(ndc.network_cost,0),
		COALESCE(ndc.workload_count,0)
		FROM namespace_daily_costs ndc
		JOIN namespaces ns ON ns.id = ndc.namespace_id`
	if clusterID != "" {
		query = base + ` WHERE ns.cluster_id=$1 AND ndc.date=$2 ORDER BY ndc.total_cost DESC LIMIT $3`
		args = []any{clusterID, date, limit}
	} else {
		query = base + ` WHERE ndc.date=$1 ORDER BY ndc.total_cost DESC LIMIT $2`
		args = []any{date, limit}
	}

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]nsRow, 0)
	for rows.Next() {
		var nr nsRow
		if err := rows.Scan(&nr.NamespaceID, &nr.NamespaceName, &nr.ClusterID,
			&nr.TotalCost, &nr.ComputeCost, &nr.StorageCost, &nr.NetworkCost, &nr.WorkloadCount); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		nr.EfficiencyPct = namespaceEfficiency(ctx, h.Pool, nr.NamespaceID, date)
		result = append(result, nr)
	}
	writeJSON(w, 200, map[string]any{"date": date.Format("2006-01-02"), "data": result})
}

func namespaceEfficiency(ctx context.Context, pool *pgxpool.Pool, nsID string, date time.Time) float64 {
	var cpuUsed, cpuReq, memUsed, memReq float64
	pool.QueryRow(ctx,
		`SELECT COALESCE(AVG(cpu_used_cores),0), COALESCE(AVG(cpu_requested_cores),0),
		 COALESCE(AVG(memory_used_gb),0), COALESCE(AVG(memory_requested_gb),0)
		 FROM namespace_metrics WHERE namespace_id=$1 AND date=$2`,
		nsID, date).Scan(&cpuUsed, &cpuReq, &memUsed, &memReq)
	if cpuReq == 0 && memReq == 0 {
		return 100
	}
	cpuEff, memEff := 1.0, 1.0
	if cpuReq > 0 {
		cpuEff = min64(cpuUsed/cpuReq, 1)
	}
	if memReq > 0 {
		memEff = min64(memUsed/memReq, 1)
	}
	return (cpuEff + memEff) / 2 * 100
}

func min64(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
