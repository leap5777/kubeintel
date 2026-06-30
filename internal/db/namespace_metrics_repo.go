package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type NamespaceMetricsRepo struct {
	Pool *pgxpool.Pool
}

type NamespaceMetricsInput struct {
	NamespaceId       string
	Timestamp         time.Time
	CPUUsed           float64
	CPURequested      float64
	MemoryUsedGB      float64
	MemoryRequestedGb float64
	NetworkRxGB       float64
	NetworkTxGB       float64
}

// HasDataForDate returns true if namespace_metrics already has rows for the given UTC date.
func (r *NamespaceMetricsRepo) HasDataForDate(ctx context.Context, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM namespace_metrics WHERE date = $1::date)`,
		date,
	).Scan(&exists)
	return exists, err
}

func (r *NamespaceMetricsRepo) Upsert(ctx context.Context, m NamespaceMetricsInput) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO namespace_metrics (
			namespace_id, timestamp,
			cpu_used_cores, cpu_requested_cores,
			memory_used_gb, memory_requested_gb,
			network_rx_gb, network_tx_gb
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (namespace_id, timestamp) DO UPDATE SET
			cpu_used_cores      = EXCLUDED.cpu_used_cores,
			cpu_requested_cores = EXCLUDED.cpu_requested_cores,
			memory_used_gb      = EXCLUDED.memory_used_gb,
			memory_requested_gb = EXCLUDED.memory_requested_gb,
			network_rx_gb       = EXCLUDED.network_rx_gb,
			network_tx_gb       = EXCLUDED.network_tx_gb
	`,
		m.NamespaceId, m.Timestamp,
		m.CPUUsed, m.CPURequested,
		m.MemoryUsedGB, m.MemoryRequestedGb,
		m.NetworkRxGB, m.NetworkTxGB,
	)
	return err
}
