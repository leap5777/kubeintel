package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type LBLabelInput struct {
	ClusterID   string
	ServiceName string
	Date        time.Time
	Namespace   string
	Hostname    string
	LBType      string
}

type LBLabelRepo struct {
	Pool *pgxpool.Pool
}

func (r *LBLabelRepo) ExistsForDate(ctx context.Context, clusterID string, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM lb_labels WHERE cluster_id = $1 AND date = $2::date)`,
		clusterID, date,
	).Scan(&exists)
	return exists, err
}

func (r *LBLabelRepo) Upsert(ctx context.Context, in LBLabelInput) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO lb_labels
			(cluster_id, service_name, date, namespace, hostname, lb_type, updated_at)
		VALUES ($1, $2, $3::date, $4, $5, $6, NOW())
		ON CONFLICT (cluster_id, service_name, date) DO UPDATE SET
			namespace  = EXCLUDED.namespace,
			hostname   = EXCLUDED.hostname,
			lb_type    = EXCLUDED.lb_type,
			updated_at = NOW()
	`, in.ClusterID, in.ServiceName, in.Date, in.Namespace, in.Hostname, in.LBType)
	return err
}
