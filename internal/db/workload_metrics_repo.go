package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type WorkloadMetricsRepo struct {
	Pool *pgxpool.Pool
}

type WorkloadMetricsInput struct {
	WorkloadID        string
	Timestamp         time.Time
	CPUUsed           float64
	CPURequested      float64
	MemoryUsedGB      float64
	MemoryRequestedGB float64
	NodeName          string
	ActiveHours       float64
	NetworkRxGB       float64
	NetworkTxGB       float64
}

// HasDataForDate returns true if workload_metrics already has rows for the given UTC date.
func (r *WorkloadMetricsRepo) HasDataForDate(ctx context.Context, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM workload_metrics WHERE date = $1::date)`,
		date,
	).Scan(&exists)
	return exists, err
}

func (r *WorkloadMetricsRepo) Upsert(ctx context.Context, m WorkloadMetricsInput) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO workload_metrics (
			workload_id, timestamp,
			cpu_used_cores, cpu_requested_cores,
			memory_used_gb, memory_requested_gb,
			node_name, active_hours,
			network_rx_gb, network_tx_gb
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (workload_id, timestamp) DO UPDATE SET
			cpu_used_cores      = EXCLUDED.cpu_used_cores,
			cpu_requested_cores = EXCLUDED.cpu_requested_cores,
			memory_used_gb      = EXCLUDED.memory_used_gb,
			memory_requested_gb = EXCLUDED.memory_requested_gb,
			node_name           = EXCLUDED.node_name,
			active_hours        = EXCLUDED.active_hours,
			network_rx_gb       = EXCLUDED.network_rx_gb,
			network_tx_gb       = EXCLUDED.network_tx_gb
	`,
		m.WorkloadID, m.Timestamp,
		m.CPUUsed, m.CPURequested,
		m.MemoryUsedGB, m.MemoryRequestedGB,
		m.NodeName, m.ActiveHours,
		m.NetworkRxGB, m.NetworkTxGB,
	)
	return err
}
