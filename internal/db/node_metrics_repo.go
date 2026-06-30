package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type NodeMetricsInput struct {
	NodeID      string
	Date        time.Time
	CPUCores    float64
	RAMGB       float64
	DiskGB      float64
	ActiveHours float64
}

type NodeMetricsRepo struct {
	Pool *pgxpool.Pool
}

func (r *NodeMetricsRepo) HasDataForDate(ctx context.Context, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM node_metrics WHERE date = $1::date)`,
		date,
	).Scan(&exists)
	return exists, err
}

func (r *NodeMetricsRepo) Upsert(ctx context.Context, in NodeMetricsInput) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO node_metrics (node_id, date, cpu_cores, ram_gb, disk_gb, active_hours, updated_at)
		VALUES ($1, $2::date, $3, $4, $5, $6, NOW())
		ON CONFLICT (node_id, date) DO UPDATE SET
			cpu_cores    = EXCLUDED.cpu_cores,
			ram_gb       = EXCLUDED.ram_gb,
			disk_gb      = EXCLUDED.disk_gb,
			active_hours = EXCLUDED.active_hours,
			updated_at   = NOW()
	`, in.NodeID, in.Date, in.CPUCores, in.RAMGB, in.DiskGB, in.ActiveHours)
	return err
}
