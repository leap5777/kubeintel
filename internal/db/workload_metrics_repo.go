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
}

func (r *WorkloadMetricsRepo) Upsert(ctx context.Context, m WorkloadMetricsInput) error {

	query := `
	INSERT INTO workload_metrics (
		workload_id,
		timestamp,
		cpu_used_cores,
		cpu_requested_cores,
		memory_used_gb,
		memory_requested_gb
	)
	VALUES ($1, $2, $3, $4, $5, $6)
	ON CONFLICT (workload_id, timestamp)
	DO UPDATE SET
		cpu_used_cores = EXCLUDED.cpu_used_cores,
		cpu_requested_cores = EXCLUDED.cpu_requested_cores,
		memory_used_gb = EXCLUDED.memory_used_gb,
		memory_requested_gb = EXCLUDED.memory_requested_gb;
	`

	_, err := r.Pool.Exec(ctx,
		query,
		m.WorkloadID,
		m.Timestamp,
		m.CPUUsed,
		m.CPURequested,
		m.MemoryUsedGB,
		m.MemoryRequestedGB,
	)

	return err
}
