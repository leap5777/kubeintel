package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PVMetricsInput struct {
	ClusterID   string
	NamespaceID string // empty if orphaned
	Date        time.Time
	PVName      string
	StorageClass string
	SizeGB      float64
	ActiveHours float64
}

type PVMetricsRepo struct {
	Pool *pgxpool.Pool
}

func (r *PVMetricsRepo) HasDataForDate(ctx context.Context, clusterID string, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pv_daily_costs WHERE cluster_id = $1 AND date = $2::date)`,
		clusterID, date,
	).Scan(&exists)
	return exists, err
}

func (r *PVMetricsRepo) Upsert(ctx context.Context, in PVMetricsInput) error {
	var nsID *string
	if in.NamespaceID != "" {
		nsID = &in.NamespaceID
	}
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO pv_daily_costs
			(cluster_id, namespace_id, date, pv_name, storageclass, size_gb, active_hours, cost, updated_at)
		VALUES ($1, $2, $3::date, $4, $5, $6, $7, 0, NOW())
		ON CONFLICT (cluster_id, pv_name, date) DO UPDATE SET
			namespace_id  = EXCLUDED.namespace_id,
			storageclass  = EXCLUDED.storageclass,
			size_gb       = EXCLUDED.size_gb,
			active_hours  = EXCLUDED.active_hours,
			updated_at    = NOW()
	`, in.ClusterID, nsID, in.Date, in.PVName, in.StorageClass, in.SizeGB, in.ActiveHours)
	return err
}
