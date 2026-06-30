package costengine

import (
	"context"
	"time"
)

func (e *Engine) loadNodes(ctx context.Context, clusterID string, date time.Time) ([]NodeRow, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT
			n.id, n.name,
			COALESCE(nl.instance_type,
				(SELECT instance_type FROM node_labels WHERE node_id = n.id AND instance_type IS NOT NULL ORDER BY date DESC LIMIT 1),
				n.instance_type, 'unknown'),
			COALESCE(nl.az,
				(SELECT az FROM node_labels WHERE node_id = n.id AND az IS NOT NULL ORDER BY date DESC LIMIT 1),
				''),
			COALESCE(nl.capacity_type,
				(SELECT capacity_type FROM node_labels WHERE node_id = n.id AND capacity_type IS NOT NULL ORDER BY date DESC LIMIT 1),
				'ON_DEMAND'),
			COALESCE(nm.cpu_cores, 0),
			COALESCE(nm.ram_gb, 0),
			COALESCE(nm.disk_gb, 0),
			COALESCE(nm.active_hours, 0)
		FROM node_metrics nm
		JOIN nodes n ON n.id = nm.node_id
		LEFT JOIN node_labels nl ON nl.node_id = nm.node_id AND nl.date = nm.date
		WHERE n.cluster_id = $1 AND nm.date = $2::date
	`, clusterID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []NodeRow
	for rows.Next() {
		var r NodeRow
		if err := rows.Scan(&r.NodeID, &r.NodeName, &r.InstanceType, &r.AZ, &r.CapacityType, &r.CPUCores, &r.RAMGB, &r.DiskGB, &r.ActiveHours); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (e *Engine) loadWorkloads(ctx context.Context, clusterID string, date time.Time) ([]WorkloadRow, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT
			w.id, w.name, w.namespace_id,
			COALESCE(wm.cpu_used_cores, 0),
			COALESCE(wm.cpu_requested_cores, 0),
			COALESCE(wm.memory_used_gb, 0),
			COALESCE(wm.memory_requested_gb, 0),
			COALESCE(wm.active_hours, 0),
			COALESCE(wm.node_name, ''),
			COALESCE(wm.network_tx_gb, 0),
			COALESCE(wm.network_rx_gb, 0)
		FROM workload_metrics wm
		JOIN workloads w ON w.id = wm.workload_id
		JOIN namespaces ns ON ns.id = w.namespace_id
		WHERE ns.cluster_id = $1 AND wm.date = $2::date
	`, clusterID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WorkloadRow
	for rows.Next() {
		var r WorkloadRow
		if err := rows.Scan(&r.WorkloadID, &r.WorkloadName, &r.NamespaceID,
			&r.CPUUsed, &r.CPUReq, &r.MemUsedGB, &r.MemReqGB,
			&r.ActiveHours, &r.NodeName, &r.NetworkTxGB, &r.NetworkRxGB); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (e *Engine) loadPVs(ctx context.Context, clusterID string, date time.Time) ([]PVRow, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT pd.id::text, pd.pv_name,
			COALESCE(pd.namespace_id::text, ns.id::text, ''),
			COALESCE(pd.storageclass, pl.storageclass, 'gp2'),
			COALESCE(pd.size_gb, 0),
			COALESCE(pd.active_hours, 0)
		FROM pv_daily_costs pd
		LEFT JOIN pv_labels pl
			ON pl.cluster_id = pd.cluster_id AND pl.pv_name = pd.pv_name AND pl.date = pd.date
		LEFT JOIN namespaces ns
			ON ns.cluster_id = pd.cluster_id AND ns.name = pl.namespace
		WHERE pd.cluster_id = $1 AND pd.date = $2::date
	`, clusterID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PVRow
	for rows.Next() {
		var r PVRow
		if err := rows.Scan(&r.ID, &r.PVName, &r.NamespaceID, &r.Storageclass, &r.SizeGB, &r.ActiveHours); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (e *Engine) loadLBs(ctx context.Context, clusterID string, date time.Time) ([]LBRow, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT ld.id::text, ld.service_name,
			COALESCE(ld.namespace_id::text, ns.id::text, ''),
			COALESCE(ld.lb_type, ll.lb_type, 'alb'),
			COALESCE(ld.active_hours, 0)
		FROM lb_daily_costs ld
		LEFT JOIN lb_labels ll
			ON ll.cluster_id = ld.cluster_id AND ll.service_name = ld.service_name AND ll.date = ld.date
		LEFT JOIN namespaces ns
			ON ns.cluster_id = ld.cluster_id AND ns.name = ll.namespace
		WHERE ld.cluster_id = $1 AND ld.date = $2::date
	`, clusterID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LBRow
	for rows.Next() {
		var r LBRow
		if err := rows.Scan(&r.ID, &r.ServiceName, &r.NamespaceID, &r.LBType, &r.ActiveHours); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// loadPodLabels returns a map of workload_id → Kubernetes label key-value pairs.
// Uses the most recent pod_labels row available so historical dates still resolve.
func (e *Engine) loadPodLabels(ctx context.Context, clusterID string, _ time.Time) (map[string]map[string]string, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT DISTINCT ON (pl.workload_id)
			pl.workload_id::text,
			pl.labels
		FROM pod_labels pl
		JOIN workloads w ON w.id = pl.workload_id
		JOIN namespaces ns ON ns.id = w.namespace_id
		WHERE ns.cluster_id = $1
		ORDER BY pl.workload_id, pl.date DESC
	`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]map[string]string)
	for rows.Next() {
		var workloadID string
		var raw map[string]string
		if err := rows.Scan(&workloadID, &raw); err != nil {
			return nil, err
		}
		out[workloadID] = raw
	}
	return out, rows.Err()
}

// loadNamespaceLabels returns a map of namespace_id → Kubernetes label key-value pairs.
// Uses the most recent namespace_labels row available per namespace.
func (e *Engine) loadNamespaceLabels(ctx context.Context, clusterID string) (map[string]map[string]string, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT DISTINCT ON (nl.namespace_id)
			nl.namespace_id::text,
			nl.labels
		FROM namespace_labels nl
		JOIN namespaces ns ON ns.id = nl.namespace_id
		WHERE ns.cluster_id = $1
		ORDER BY nl.namespace_id, nl.date DESC
	`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]map[string]string)
	for rows.Next() {
		var nsID string
		var raw map[string]string
		if err := rows.Scan(&nsID, &raw); err != nil {
			return nil, err
		}
		out[nsID] = raw
	}
	return out, rows.Err()
}

// loadNodeLabelMap returns a map of node_name → JSONB label key-value pairs.
// Uses the most recent node_labels row available per node.
func (e *Engine) loadNodeLabelMap(ctx context.Context, clusterID string) (map[string]map[string]string, error) {
	rows, err := e.Pool.Query(ctx, `
		SELECT DISTINCT ON (n.name)
			n.name,
			nl.labels
		FROM node_labels nl
		JOIN nodes n ON n.id = nl.node_id
		WHERE n.cluster_id = $1
		ORDER BY n.name, nl.date DESC
	`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]map[string]string)
	for rows.Next() {
		var name string
		var raw map[string]string
		if err := rows.Scan(&name, &raw); err != nil {
			return nil, err
		}
		out[name] = raw
	}
	return out, rows.Err()
}
