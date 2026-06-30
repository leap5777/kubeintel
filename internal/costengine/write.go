package costengine

import (
	"context"
	"encoding/json"
	"time"
)

func (e *Engine) upsertNodeDailyCost(ctx context.Context, _ string, n NodeRow, date time.Time, hourlyRate, diskCost, totalCost float64) error {
	computeCost := hourlyRate * n.ActiveHours
	cpuCost := computeCost * cpuWeight
	ramCost := computeCost * ramWeight
	_, err := e.Pool.Exec(ctx, `
		INSERT INTO node_daily_costs
			(node_id, date, instance_type, purchase_type, usd_per_hour,
			 active_hours, cpu_cost, ram_cost, disk_cost, total_cost, cpu_cores, ram_gb)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (node_id, date) DO UPDATE SET
			instance_type = EXCLUDED.instance_type,
			purchase_type = EXCLUDED.purchase_type,
			usd_per_hour  = EXCLUDED.usd_per_hour,
			active_hours  = EXCLUDED.active_hours,
			cpu_cost      = EXCLUDED.cpu_cost,
			ram_cost      = EXCLUDED.ram_cost,
			disk_cost     = EXCLUDED.disk_cost,
			total_cost    = EXCLUDED.total_cost,
			cpu_cores     = EXCLUDED.cpu_cores,
			ram_gb        = EXCLUDED.ram_gb,
			updated_at    = NOW()
	`, n.NodeID, date, n.InstanceType, n.CapacityType, hourlyRate,
		n.ActiveHours, cpuCost, ramCost, diskCost, totalCost, n.CPUCores, n.RAMGB)
	return err
}

func (e *Engine) upsertWorkloadDailyCost(ctx context.Context, w WorkloadRow, date time.Time, cpuCost, ramCost, netCost, totalCost float64) error {
	_, err := e.Pool.Exec(ctx, `
		INSERT INTO workload_daily_costs
			(workload_id, date, cpu_cost, ram_cost, network_cost, total_cost,
			 avg_cpu_used_cores, avg_cpu_requested_cores,
			 avg_memory_used_gb, avg_memory_requested_gb,
			 active_hours, network_tx_gb, network_rx_gb, node_name)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (workload_id, date) DO UPDATE SET
			cpu_cost                 = EXCLUDED.cpu_cost,
			ram_cost                 = EXCLUDED.ram_cost,
			network_cost             = EXCLUDED.network_cost,
			total_cost               = EXCLUDED.total_cost,
			avg_cpu_used_cores       = EXCLUDED.avg_cpu_used_cores,
			avg_cpu_requested_cores  = EXCLUDED.avg_cpu_requested_cores,
			avg_memory_used_gb       = EXCLUDED.avg_memory_used_gb,
			avg_memory_requested_gb  = EXCLUDED.avg_memory_requested_gb,
			active_hours             = EXCLUDED.active_hours,
			network_tx_gb            = EXCLUDED.network_tx_gb,
			network_rx_gb            = EXCLUDED.network_rx_gb,
			node_name                = EXCLUDED.node_name,
			updated_at               = NOW()
	`, w.WorkloadID, date, cpuCost, ramCost, netCost, totalCost,
		w.CPUUsed, w.CPUReq, w.MemUsedGB, w.MemReqGB,
		w.ActiveHours, w.NetworkTxGB, w.NetworkRxGB, w.NodeName)
	return err
}

func (e *Engine) upsertNamespaceDailyCost(ctx context.Context, namespaceID string, date time.Time,
	compute, storage, lb, network, total float64, workloadCount int, txGB, rxGB float64) error {
	_, err := e.Pool.Exec(ctx, `
		INSERT INTO namespace_daily_costs
			(namespace_id, date, compute_cost, storage_cost, lb_cost, network_cost, total_cost, workload_count, network_tx_gb, network_rx_gb)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (namespace_id, date) DO UPDATE SET
			compute_cost   = EXCLUDED.compute_cost,
			storage_cost   = EXCLUDED.storage_cost,
			lb_cost        = EXCLUDED.lb_cost,
			network_cost   = EXCLUDED.network_cost,
			total_cost     = EXCLUDED.total_cost,
			workload_count = EXCLUDED.workload_count,
			network_tx_gb  = EXCLUDED.network_tx_gb,
			network_rx_gb  = EXCLUDED.network_rx_gb,
			updated_at     = NOW()
	`, namespaceID, date, compute, storage, lb, network, total, workloadCount, txGB, rxGB)
	return err
}

func (e *Engine) upsertClusterDailyCost(ctx context.Context, clusterID string, date time.Time,
	_, eksCost, computeCost, storageCost, lbCost, networkCost, totalCost float64,
	nodeCount int, totalCPU, totalRAM float64) error {

	const eksUsageType = "perCluster"
	_, err := e.Pool.Exec(ctx, `
		INSERT INTO cluster_daily_costs
			(cluster_id, date, eks_fee, eks_usage_type, compute_cost, storage_cost, lb_cost, network_cost, total_cost,
			 node_count, total_cpu_cores, total_ram_gb, updated_at)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NOW())
		ON CONFLICT (cluster_id, date) DO UPDATE SET
			eks_fee        = EXCLUDED.eks_fee,
			eks_usage_type = EXCLUDED.eks_usage_type,
			compute_cost   = EXCLUDED.compute_cost,
			storage_cost   = EXCLUDED.storage_cost,
			lb_cost        = EXCLUDED.lb_cost,
			network_cost   = EXCLUDED.network_cost,
			total_cost     = EXCLUDED.total_cost,
			node_count     = EXCLUDED.node_count,
			total_cpu_cores= EXCLUDED.total_cpu_cores,
			total_ram_gb   = EXCLUDED.total_ram_gb,
			updated_at     = NOW()
	`, clusterID, date, eksCost, eksUsageType, computeCost, storageCost, lbCost, networkCost, totalCost,
		nodeCount, totalCPU, totalRAM)
	return err
}

func (e *Engine) updatePVCost(ctx context.Context, pvID string, ratePerGBHr, cost float64) error {
	_, err := e.Pool.Exec(ctx,
		`UPDATE pv_daily_costs SET cost = $1, usd_per_gb_hr = $2, updated_at = NOW() WHERE id = $3::uuid`,
		cost, ratePerGBHr, pvID)
	return err
}

func (e *Engine) updateLBCost(ctx context.Context, lbID string, ratePerHr, cost float64) error {
	_, err := e.Pool.Exec(ctx,
		`UPDATE lb_daily_costs SET cost = $1, usd_per_hour = $2, updated_at = NOW() WHERE id = $3::uuid`,
		cost, ratePerHr, lbID)
	return err
}

func (e *Engine) upsertTagDailyCost(ctx context.Context, clusterID string, date time.Time,
	labelKey, labelValue string, compute, storage, lb, network, total float64, workloadCount int) error {
	_, err := e.Pool.Exec(ctx, `
		INSERT INTO tag_daily_costs
			(cluster_id, date, label_key, label_value,
			 compute_cost, storage_cost, lb_cost, network_cost, total_cost, workload_count, updated_at)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, NOW())
		ON CONFLICT (cluster_id, date, label_key, label_value) DO UPDATE SET
			compute_cost   = EXCLUDED.compute_cost,
			storage_cost   = EXCLUDED.storage_cost,
			lb_cost        = EXCLUDED.lb_cost,
			network_cost   = EXCLUDED.network_cost,
			total_cost     = EXCLUDED.total_cost,
			workload_count = EXCLUDED.workload_count,
			updated_at     = NOW()
	`, clusterID, date, labelKey, labelValue, compute, storage, lb, network, total, workloadCount)
	return err
}

func (e *Engine) upsertAsset(ctx context.Context, clusterID string, date time.Time,
	assetType, assetName string, usdPerHour, activeHours, cost float64, metadata map[string]any) error {

	metaJSON, _ := json.Marshal(metadata)
	_, err := e.Pool.Exec(ctx, `
		INSERT INTO asset_daily_costs
			(cluster_id, date, asset_type, asset_name, usd_per_hour, active_hours, cost, metadata)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (cluster_id, asset_type, asset_name, date) DO UPDATE SET
			usd_per_hour = EXCLUDED.usd_per_hour,
			active_hours = EXCLUDED.active_hours,
			cost         = EXCLUDED.cost,
			metadata     = EXCLUDED.metadata,
			updated_at   = NOW()
	`, clusterID, date, assetType, assetName, usdPerHour, activeHours, cost, metaJSON)
	return err
}
