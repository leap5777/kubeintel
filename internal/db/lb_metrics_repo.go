package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type LBMetricsInput struct {
	ClusterID   string
	NamespaceID string // empty if unknown
	Date        time.Time
	ServiceName string
	LBType      string // alb | nlb | elb
	Hostname    string
	ActiveHours float64
}

type LBMetricsRepo struct {
	Pool *pgxpool.Pool
}

func (r *LBMetricsRepo) HasDataForDate(ctx context.Context, clusterID string, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM lb_daily_costs WHERE cluster_id = $1 AND date = $2::date)`,
		clusterID, date,
	).Scan(&exists)
	return exists, err
}

func (r *LBMetricsRepo) Upsert(ctx context.Context, in LBMetricsInput) error {
	var nsID *string
	if in.NamespaceID != "" {
		nsID = &in.NamespaceID
	}
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO lb_daily_costs
			(cluster_id, namespace_id, date, service_name, lb_type, hostname, active_hours, cost, updated_at)
		VALUES ($1, $2, $3::date, $4, $5, $6, $7, 0, NOW())
		ON CONFLICT (cluster_id, service_name, date) DO UPDATE SET
			namespace_id  = EXCLUDED.namespace_id,
			lb_type       = EXCLUDED.lb_type,
			hostname      = EXCLUDED.hostname,
			active_hours  = EXCLUDED.active_hours,
			updated_at    = NOW()
	`, in.ClusterID, nsID, in.Date, in.ServiceName, in.LBType, in.Hostname, in.ActiveHours)
	return err
}
