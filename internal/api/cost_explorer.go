package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CostExplorerHandler struct{ Pool *pgxpool.Pool }

// GET /api/v1/cost-explorer/namespaces
// Query params: cluster_id (required), date (default yesterday)
func (h *CostExplorerHandler) Namespaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	if clusterID == "" {
		writeError(w, 400, "cluster_id is required")
		return
	}
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	type nsRow struct {
		NamespaceID   string  `json:"namespace_id"`
		Name          string  `json:"name"`
		TotalCost     float64 `json:"total_cost"`
		ComputeCost   float64 `json:"compute_cost"`
		StorageCost   float64 `json:"storage_cost"`
		LbCost        float64 `json:"lb_cost"`
		NetworkCost   float64 `json:"network_cost"`
		CPUUsed       float64 `json:"cpu_used_cores"`
		CPURequested  float64 `json:"cpu_requested_cores"`
		MemUsedGB     float64 `json:"mem_used_gb"`
		MemRequestedGB float64 `json:"mem_requested_gb"`
		WorkloadCount int     `json:"workload_count"`
	}

	rows, err := h.Pool.Query(ctx, `
		SELECT ndc.namespace_id::text, ns.name,
			COALESCE(ndc.total_cost,0), COALESCE(ndc.compute_cost,0),
			COALESCE(ndc.storage_cost,0), COALESCE(ndc.lb_cost,0), COALESCE(ndc.network_cost,0),
			COALESCE(nm.cpu_used_cores,0), COALESCE(nm.cpu_requested_cores,0),
			COALESCE(nm.memory_used_gb,0), COALESCE(nm.memory_requested_gb,0),
			COALESCE(ndc.workload_count,0)
		FROM namespace_daily_costs ndc
		JOIN namespaces ns ON ns.id = ndc.namespace_id
		LEFT JOIN namespace_metrics nm ON nm.namespace_id = ndc.namespace_id AND nm.date = ndc.date
		WHERE ns.cluster_id = $1 AND ndc.date = $2
		ORDER BY ndc.total_cost DESC
	`, clusterID, date)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]nsRow, 0)
	for rows.Next() {
		var n nsRow
		if err := rows.Scan(&n.NamespaceID, &n.Name,
			&n.TotalCost, &n.ComputeCost, &n.StorageCost, &n.LbCost, &n.NetworkCost,
			&n.CPUUsed, &n.CPURequested, &n.MemUsedGB, &n.MemRequestedGB,
			&n.WorkloadCount); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		result = append(result, n)
	}
	writeJSON(w, 200, map[string]any{"cluster_id": clusterID, "date": date.Format("2006-01-02"), "data": result})
}

// GET /api/v1/cost-explorer/workloads
// Query params: namespace_id (required), date (default yesterday)
func (h *CostExplorerHandler) Workloads(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	namespaceID := queryString(r, "namespace_id")
	if namespaceID == "" {
		writeError(w, 400, "namespace_id is required")
		return
	}
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	type wlRow struct {
		WorkloadID     string  `json:"workload_id"`
		Name           string  `json:"name"`
		Type           string  `json:"type"`
		NodeName       string  `json:"node_name"`
		TotalCost      float64 `json:"total_cost"`
		CPUCost        float64 `json:"cpu_cost"`
		RAMCost        float64 `json:"ram_cost"`
		NetworkCost    float64 `json:"network_cost"`
		CPUUsed        float64 `json:"cpu_used_cores"`
		CPURequested   float64 `json:"cpu_requested_cores"`
		MemUsedGB      float64 `json:"mem_used_gb"`
		MemRequestedGB float64 `json:"mem_requested_gb"`
		ActiveHours    float64 `json:"active_hours"`
		NetworkTxGB    float64 `json:"network_tx_gb"`
		NetworkRxGB    float64 `json:"network_rx_gb"`
	}

	rows, err := h.Pool.Query(ctx, `
		SELECT wdc.workload_id::text, w.name, w.type,
			COALESCE(wdc.node_name,''),
			COALESCE(wdc.total_cost,0), COALESCE(wdc.cpu_cost,0),
			COALESCE(wdc.ram_cost,0), COALESCE(wdc.network_cost,0),
			COALESCE(wdc.avg_cpu_used_cores,0), COALESCE(wdc.avg_cpu_requested_cores,0),
			COALESCE(wdc.avg_memory_used_gb,0), COALESCE(wdc.avg_memory_requested_gb,0),
			COALESCE(wdc.active_hours,0),
			COALESCE(wdc.network_tx_gb,0), COALESCE(wdc.network_rx_gb,0)
		FROM workload_daily_costs wdc
		JOIN workloads w ON w.id = wdc.workload_id
		WHERE w.namespace_id = $1 AND wdc.date = $2
		ORDER BY wdc.total_cost DESC
	`, namespaceID, date)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]wlRow, 0)
	for rows.Next() {
		var wl wlRow
		if err := rows.Scan(&wl.WorkloadID, &wl.Name, &wl.Type, &wl.NodeName,
			&wl.TotalCost, &wl.CPUCost, &wl.RAMCost, &wl.NetworkCost,
			&wl.CPUUsed, &wl.CPURequested, &wl.MemUsedGB, &wl.MemRequestedGB,
			&wl.ActiveHours, &wl.NetworkTxGB, &wl.NetworkRxGB); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		result = append(result, wl)
	}
	writeJSON(w, 200, map[string]any{"namespace_id": namespaceID, "date": date.Format("2006-01-02"), "data": result})
}

// GET /api/v1/cost-explorer/workloads/{workloadID}
// Query params: date (default yesterday)
func (h *CostExplorerHandler) WorkloadDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workloadID := chi.URLParam(r, "workloadID")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	type detail struct {
		WorkloadID     string  `json:"workload_id"`
		Name           string  `json:"name"`
		Type           string  `json:"type"`
		NamespaceID    string  `json:"namespace_id"`
		NamespaceName  string  `json:"namespace_name"`
		ClusterID      string  `json:"cluster_id"`
		NodeName       string  `json:"node_name"`
		TotalCost      float64 `json:"total_cost"`
		CPUCost        float64 `json:"cpu_cost"`
		RAMCost        float64 `json:"ram_cost"`
		NetworkCost    float64 `json:"network_cost"`
		CPUUsed        float64 `json:"cpu_used_cores"`
		CPURequested   float64 `json:"cpu_requested_cores"`
		MemUsedGB      float64 `json:"mem_used_gb"`
		MemRequestedGB float64 `json:"mem_requested_gb"`
		ActiveHours    float64 `json:"active_hours"`
		NetworkTxGB    float64 `json:"network_tx_gb"`
		NetworkRxGB    float64 `json:"network_rx_gb"`
	}

	var d detail
	err = h.Pool.QueryRow(ctx, `
		SELECT wdc.workload_id::text, w.name, w.type,
			w.namespace_id::text, ns.name, ns.cluster_id::text,
			COALESCE(wdc.node_name,''),
			COALESCE(wdc.total_cost,0), COALESCE(wdc.cpu_cost,0),
			COALESCE(wdc.ram_cost,0), COALESCE(wdc.network_cost,0),
			COALESCE(wdc.avg_cpu_used_cores,0), COALESCE(wdc.avg_cpu_requested_cores,0),
			COALESCE(wdc.avg_memory_used_gb,0), COALESCE(wdc.avg_memory_requested_gb,0),
			COALESCE(wdc.active_hours,0),
			COALESCE(wdc.network_tx_gb,0), COALESCE(wdc.network_rx_gb,0)
		FROM workload_daily_costs wdc
		JOIN workloads w ON w.id = wdc.workload_id
		JOIN namespaces ns ON ns.id = w.namespace_id
		WHERE wdc.workload_id = $1 AND wdc.date = $2
	`, workloadID, date).Scan(
		&d.WorkloadID, &d.Name, &d.Type,
		&d.NamespaceID, &d.NamespaceName, &d.ClusterID, &d.NodeName,
		&d.TotalCost, &d.CPUCost, &d.RAMCost, &d.NetworkCost,
		&d.CPUUsed, &d.CPURequested, &d.MemUsedGB, &d.MemRequestedGB,
		&d.ActiveHours, &d.NetworkTxGB, &d.NetworkRxGB)
	if err != nil {
		writeError(w, 404, "workload not found for given date")
		return
	}
	writeJSON(w, 200, d)
}
