package api

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type EfficiencyHandler struct{ Pool *pgxpool.Pool }

// GET /api/v1/efficiency/summary
// Query params: cluster_id (optional), days (default 30)
func (h *EfficiencyHandler) Summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	days := queryInt(r, "days", 30)
	end := time.Now().UTC().Truncate(24 * time.Hour)
	start := end.AddDate(0, 0, -days)

	type result struct {
		AvgEfficiencyPct    float64 `json:"avg_efficiency_pct"`
		TotalWastedSpend    float64 `json:"total_wasted_spend"`
		PotentialSavings    float64 `json:"potential_savings"`
		LowEfficiencyNsCount int    `json:"low_efficiency_namespace_count"`
		Threshold           float64 `json:"efficiency_threshold"`
	}

	effPct, wastedSpend := h.effSummary(ctx, clusterID, start, end)
	threshold := 40.0

	// Count namespaces below threshold
	var lowNsQuery string
	var args []any
	lowNsQuery = `
		WITH ns_eff AS (
			SELECT ndc.namespace_id,
				CASE WHEN SUM(nm.cpu_requested_cores) > 0
					THEN SUM(nm.cpu_used_cores)/SUM(nm.cpu_requested_cores) ELSE 1 END AS cpu_eff,
				CASE WHEN SUM(nm.memory_requested_gb) > 0
					THEN SUM(nm.memory_used_gb)/SUM(nm.memory_requested_gb) ELSE 1 END AS mem_eff
			FROM namespace_daily_costs ndc
			JOIN namespaces ns ON ns.id = ndc.namespace_id
			LEFT JOIN namespace_metrics nm ON nm.namespace_id = ndc.namespace_id AND nm.date = ndc.date`
	if clusterID != "" {
		lowNsQuery += ` WHERE ns.cluster_id=$1 AND ndc.date >= $2 AND ndc.date < $3`
		args = []any{clusterID, start, end}
	} else {
		lowNsQuery += ` WHERE ndc.date >= $1 AND ndc.date < $2`
		args = []any{start, end}
	}
	lowNsQuery += `
			GROUP BY ndc.namespace_id
		)
		SELECT COUNT(*) FROM ns_eff WHERE (cpu_eff + mem_eff) / 2 * 100 < ` + "40"

	var lowCount int
	h.Pool.QueryRow(ctx, lowNsQuery, args...).Scan(&lowCount)

	writeJSON(w, 200, result{
		AvgEfficiencyPct:    effPct,
		TotalWastedSpend:    wastedSpend,
		PotentialSavings:    wastedSpend * 0.7,
		LowEfficiencyNsCount: lowCount,
		Threshold:           threshold,
	})
}

func (h *EfficiencyHandler) effSummary(ctx context.Context, clusterID string, start, end time.Time) (float64, float64) {
	dh := &DashboardHandler{Pool: h.Pool}
	return dh.efficiencySummary(ctx, clusterID, start, end)
}

// GET /api/v1/efficiency/namespaces
// Query params: cluster_id (optional), date (default yesterday), limit (default 50)
func (h *EfficiencyHandler) Namespaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	limit := queryInt(r, "limit", 50)

	type nsEff struct {
		NamespaceID     string  `json:"namespace_id"`
		NamespaceName   string  `json:"namespace_name"`
		ClusterID       string  `json:"cluster_id"`
		TotalCost       float64 `json:"total_cost"`
		CPUUsed         float64 `json:"cpu_used_cores"`
		CPURequested    float64 `json:"cpu_requested_cores"`
		MemUsedGB       float64 `json:"mem_used_gb"`
		MemRequestedGB  float64 `json:"mem_requested_gb"`
		WastedCPUPct    float64 `json:"wasted_cpu_pct"`
		WastedCPUCost   float64 `json:"wasted_cpu_cost"`
		WastedMemPct    float64 `json:"wasted_mem_pct"`
		WastedMemCost   float64 `json:"wasted_mem_cost"`
		TotalWasted     float64 `json:"total_wasted"`
		EfficiencyPct   float64 `json:"efficiency_pct"`
		IsWasteful      bool    `json:"is_wasteful"`
	}

	var query string
	var args []any
	base := `
		SELECT
			ndc.namespace_id::text, ns.name, ns.cluster_id::text,
			COALESCE(ndc.total_cost,0),
			COALESCE(nm.cpu_used_cores,0), COALESCE(nm.cpu_requested_cores,0),
			COALESCE(nm.memory_used_gb,0), COALESCE(nm.memory_requested_gb,0),
			COALESCE(ndc.compute_cost,0)
		FROM namespace_daily_costs ndc
		JOIN namespaces ns ON ns.id = ndc.namespace_id
		LEFT JOIN namespace_metrics nm ON nm.namespace_id = ndc.namespace_id AND nm.date = ndc.date`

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

	result := make([]nsEff, 0)
	for rows.Next() {
		var n nsEff
		var computeCost float64
		if err := rows.Scan(&n.NamespaceID, &n.NamespaceName, &n.ClusterID,
			&n.TotalCost, &n.CPUUsed, &n.CPURequested, &n.MemUsedGB, &n.MemRequestedGB,
			&computeCost); err != nil {
			writeError(w, 500, err.Error())
			return
		}

		cpuEff, memEff := 1.0, 1.0
		if n.CPURequested > 0 {
			cpuEff = min64(n.CPUUsed/n.CPURequested, 1)
			n.WastedCPUPct = (1 - cpuEff) * 100
			n.WastedCPUCost = computeCost * 0.5 * (1 - cpuEff) // 50% of compute is CPU
		}
		if n.MemRequestedGB > 0 {
			memEff = min64(n.MemUsedGB/n.MemRequestedGB, 1)
			n.WastedMemPct = (1 - memEff) * 100
			n.WastedMemCost = computeCost * 0.5 * (1 - memEff) // 50% of compute is RAM
		}
		n.TotalWasted = n.WastedCPUCost + n.WastedMemCost
		n.EfficiencyPct = (cpuEff + memEff) / 2 * 100
		n.IsWasteful = n.EfficiencyPct < 40
		result = append(result, n)
	}
	writeJSON(w, 200, map[string]any{"date": date.Format("2006-01-02"), "data": result, "meta": Meta{Total: len(result)}})
}
