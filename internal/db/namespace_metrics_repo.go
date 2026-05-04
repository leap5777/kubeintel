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
}

func (r *NamespaceMetricsRepo) Upsert(ctx context.Context, m NamespaceMetricsInput) error {
	query := `
	INSERT INTO namespace_metrics (
		namespace_id,
		timestamp,
		cpu_used_cores,
		cpu_requested_cores,
		memory_used_gb,
		memory_requested_gb
	)
	VALUES (
		$1,
		$2,
		$3,
		$4,
		$5,
		$6
	)
	ON CONFLICT (namespace_id, timestamp)
	DO UPDATE SET
		cpu_used_cores = EXCLUDED.cpu_used_cores,
		memory_used_gb = EXCLUDED.memory_used_gb;
	`

	_, err := r.Pool.Exec(ctx,
		query,
		m.NamespaceId,
		m.Timestamp,
		m.CPUUsed,
		m.CPURequested,
		m.MemoryUsedGB,
		m.MemoryRequestedGb,
	)

	return err
}
