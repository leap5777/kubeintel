package api

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ClusterHandler struct{ Pool *pgxpool.Pool }

type clusterSummary struct {
	ClusterID     string  `json:"cluster_id"`
	Name          string  `json:"cluster_name"`
	Provider      string  `json:"provider"`
	Region        string  `json:"region"`
	NodeCount     int     `json:"node_count"`
	TotalCPU      float64 `json:"total_cpu_cores"`
	TotalRAM      float64 `json:"total_ram_gb"`
	MonthlyCost   float64 `json:"monthly_cost"`
	DailyCost     float64 `json:"daily_cost"`
	LatestDate    string  `json:"latest_date"`
	EfficiencyPct float64 `json:"efficiency_pct"`
	Status        string  `json:"status"`
	LastSeen      *string `json:"last_seen,omitempty"`
}

// clusterEfficiency computes (cpu_used/cpu_req + mem_used/mem_req)/2 across all
// namespaces in the cluster for a given date.
func clusterEfficiency(ctx context.Context, pool *pgxpool.Pool, clusterID string, date time.Time) float64 {
	if date.IsZero() {
		return 0
	}
	var cpuUsed, cpuReq, memUsed, memReq float64
	pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(nm.cpu_used_cores),0), COALESCE(SUM(nm.cpu_requested_cores),0),
		       COALESCE(SUM(nm.memory_used_gb),0), COALESCE(SUM(nm.memory_requested_gb),0)
		FROM namespace_metrics nm
		JOIN namespaces ns ON ns.id = nm.namespace_id
		WHERE ns.cluster_id = $1 AND nm.date = $2
	`, clusterID, date).Scan(&cpuUsed, &cpuReq, &memUsed, &memReq)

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

// GET /api/v1/debug/cluster-dates — temporary diagnostic
func (h *ClusterHandler) DebugDates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	type row struct {
		Date      string `json:"date"`
		NodeCount *int   `json:"node_count"`
	}
	rows, err := h.Pool.Query(ctx, `SELECT date::text, node_count FROM cluster_daily_costs ORDER BY date DESC LIMIT 5`)
	if err != nil { writeError(w, 500, err.Error()); return }
	defer rows.Close()
	var out []row
	for rows.Next() {
		var r row
		rows.Scan(&r.Date, &r.NodeCount)
		out = append(out, r)
	}
	// Also run the subquery
	var maxDate *string
	h.Pool.QueryRow(ctx, `SELECT MAX(date)::text FROM cluster_daily_costs WHERE node_count > 0`).Scan(&maxDate)
	writeJSON(w, 200, map[string]any{"rows": out, "max_date_node_count_gt0": maxDate})
}

// GET /api/v1/clusters
func (h *ClusterHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().UTC().Truncate(24 * time.Hour)
	monthStart := now.AddDate(0, 0, -30)

	// Step 1: get per-cluster latest date (with data) and monthly totals
	type clusterBase struct {
		id, name, provider, region string
		lastSeen                   *string
		monthlyCost                float64
		latestDate                 *string
	}
	baseRows, err := h.Pool.Query(ctx, `
		SELECT c.id::text, c.name, COALESCE(ca.provider,''), COALESCE(c.region,''),
			c.last_seen::text,
			COALESCE((SELECT SUM(total_cost) FROM cluster_daily_costs WHERE cluster_id=c.id AND date>=$1),0),
			(SELECT MAX(date)::text FROM cluster_daily_costs WHERE cluster_id=c.id AND node_count>0)
		FROM clusters c
		JOIN cloud_accounts ca ON ca.id = c.cloud_account_id
		ORDER BY 6 DESC
	`, monthStart)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	bases := make([]clusterBase, 0)
	for baseRows.Next() {
		var b clusterBase
		baseRows.Scan(&b.id, &b.name, &b.provider, &b.region, &b.lastSeen, &b.monthlyCost, &b.latestDate)
		bases = append(bases, b)
	}
	baseRows.Close()

	// Step 2: for each cluster, fetch the daily snapshot for the latest date
	result := make([]clusterSummary, 0)
	for _, b := range bases {
		cs := clusterSummary{
			ClusterID:   b.id,
			Name:        b.name,
			Provider:    b.provider,
			Region:      b.region,
			MonthlyCost: b.monthlyCost,
			LastSeen:    b.lastSeen,
		}
		if b.latestDate != nil && *b.latestDate != "" {
			cs.LatestDate = *b.latestDate
			latestDate, _ := time.Parse("2006-01-02", cs.LatestDate)
			h.Pool.QueryRow(ctx, `
				SELECT COALESCE(node_count,0), COALESCE(total_cpu_cores,0),
					COALESCE(total_ram_gb,0), COALESCE(total_cost,0)
				FROM cluster_daily_costs WHERE cluster_id=$1 AND date=$2
			`, b.id, latestDate).Scan(&cs.NodeCount, &cs.TotalCPU, &cs.TotalRAM, &cs.DailyCost)

			daysSince := int(time.Since(latestDate).Hours() / 24)
			switch {
			case daysSince <= 2:
				cs.Status = "active"
			case daysSince <= 7:
				cs.Status = "warning"
			default:
				cs.Status = "stale"
			}
			cs.EfficiencyPct = clusterEfficiency(ctx, h.Pool, b.id, latestDate)
		} else {
			cs.Status = "unknown"
		}
		result = append(result, cs)
	}
	writeJSON(w, 200, map[string]any{"data": result, "meta": Meta{Total: len(result)}})
}

// GET /api/v1/clusters/{clusterID}
func (h *ClusterHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "clusterID")
	now := time.Now().UTC().Truncate(24 * time.Hour)
	monthStart := now.AddDate(0, 0, -30)

	type detail struct {
		clusterSummary
		EksFee      float64 `json:"eks_fee_monthly"`
		ComputeCost float64 `json:"compute_cost_monthly"`
		StorageCost float64 `json:"storage_cost_monthly"`
		LbCost      float64 `json:"lb_cost_monthly"`
		NetworkCost float64 `json:"network_cost_monthly"`
	}

	var d detail
	err := h.Pool.QueryRow(ctx, `
		SELECT
			c.id::text, c.name,
			COALESCE(ca.provider,''), COALESCE(c.region,''),
			COALESCE(cdc.node_count,0), COALESCE(cdc.total_cpu_cores,0), COALESCE(cdc.total_ram_gb,0),
			COALESCE((SELECT SUM(total_cost)   FROM cluster_daily_costs WHERE cluster_id=$1 AND date>=$2),0),
			COALESCE(cdc.total_cost,0),
			COALESCE(cdc.date::text,''),
			c.last_seen::text,
			COALESCE((SELECT SUM(eks_fee)      FROM cluster_daily_costs WHERE cluster_id=$1 AND date>=$2),0),
			COALESCE((SELECT SUM(compute_cost) FROM cluster_daily_costs WHERE cluster_id=$1 AND date>=$2),0),
			COALESCE((SELECT SUM(storage_cost) FROM cluster_daily_costs WHERE cluster_id=$1 AND date>=$2),0),
			COALESCE((SELECT SUM(lb_cost)      FROM cluster_daily_costs WHERE cluster_id=$1 AND date>=$2),0),
			COALESCE((SELECT SUM(network_cost) FROM cluster_daily_costs WHERE cluster_id=$1 AND date>=$2),0)
		FROM clusters c
		JOIN cloud_accounts ca ON ca.id = c.cloud_account_id
		LEFT JOIN cluster_daily_costs cdc ON cdc.cluster_id = c.id
			AND cdc.date = (
				SELECT MAX(date) FROM cluster_daily_costs
				WHERE cluster_id = $1 AND node_count > 0
			)
		WHERE c.id = $1
	`, id, monthStart).Scan(
		&d.ClusterID, &d.Name, &d.Provider, &d.Region,
		&d.NodeCount, &d.TotalCPU, &d.TotalRAM,
		&d.MonthlyCost, &d.DailyCost, &d.LatestDate, &d.LastSeen,
		&d.EksFee, &d.ComputeCost, &d.StorageCost, &d.LbCost, &d.NetworkCost,
	)
	if err != nil {
		writeError(w, 404, "cluster not found")
		return
	}
	var latestDate time.Time
	if d.LatestDate != "" {
		latestDate, _ = time.Parse("2006-01-02", d.LatestDate)
		daysSince := int(time.Since(latestDate).Hours() / 24)
		switch {
		case daysSince <= 2:
			d.Status = "active"
		case daysSince <= 7:
			d.Status = "warning"
		default:
			d.Status = "stale"
		}
	} else {
		d.Status = "unknown"
	}
	d.EfficiencyPct = clusterEfficiency(ctx, h.Pool, id, latestDate)
	writeJSON(w, 200, d)
}
