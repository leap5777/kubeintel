package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PVLabelInput struct {
	ClusterID   string
	PVName      string
	Date        time.Time
	StorageClass string
	EBSVolumeID string
	PVCName     string
	Namespace   string
	Phase       string
}

type PVLabelRepo struct {
	Pool *pgxpool.Pool
}

func (r *PVLabelRepo) ExistsForDate(ctx context.Context, clusterID string, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pv_labels WHERE cluster_id = $1 AND date = $2::date)`,
		clusterID, date,
	).Scan(&exists)
	return exists, err
}

func (r *PVLabelRepo) Upsert(ctx context.Context, in PVLabelInput) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO pv_labels
			(cluster_id, pv_name, date, storageclass, ebs_volume_id, pvc_name, namespace, phase, updated_at)
		VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8, NOW())
		ON CONFLICT (cluster_id, pv_name, date) DO UPDATE SET
			storageclass  = EXCLUDED.storageclass,
			ebs_volume_id = EXCLUDED.ebs_volume_id,
			pvc_name      = EXCLUDED.pvc_name,
			namespace     = EXCLUDED.namespace,
			phase         = EXCLUDED.phase,
			updated_at    = NOW()
	`, in.ClusterID, in.PVName, in.Date,
		in.StorageClass, in.EBSVolumeID, in.PVCName, in.Namespace, in.Phase)
	return err
}
