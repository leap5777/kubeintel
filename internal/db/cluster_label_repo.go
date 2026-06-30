package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type ClusterLabelInput struct {
	ClusterID     string
	Date          time.Time
	Region        string
	CloudProvider string
	NodeCount     int
}

type ClusterLabelRepo struct {
	Pool *pgxpool.Pool
}

func (r *ClusterLabelRepo) ExistsForDate(ctx context.Context, clusterID string, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM cluster_labels WHERE cluster_id = $1 AND date = $2::date)`,
		clusterID, date,
	).Scan(&exists)
	return exists, err
}

func (r *ClusterLabelRepo) Upsert(ctx context.Context, in ClusterLabelInput) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO cluster_labels
			(cluster_id, date, region, cloud_provider, node_count, updated_at)
		VALUES ($1, $2::date, $3, $4, $5, NOW())
		ON CONFLICT (cluster_id, date) DO UPDATE SET
			region         = EXCLUDED.region,
			cloud_provider = EXCLUDED.cloud_provider,
			node_count     = EXCLUDED.node_count,
			updated_at     = NOW()
	`, in.ClusterID, in.Date, in.Region, in.CloudProvider, in.NodeCount)
	return err
}
