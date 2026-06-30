package db

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type LabelRepo struct {
	Pool *pgxpool.Pool
}

// PodLabelsExistForDate returns true if pod_labels already has rows for the given date.
func (r *LabelRepo) PodLabelsExistForDate(ctx context.Context, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM pod_labels WHERE date = $1::date)`, date,
	).Scan(&exists)
	return exists, err
}

// NamespaceLabelsExistForDate returns true if namespace_labels already has rows for the given date.
func (r *LabelRepo) NamespaceLabelsExistForDate(ctx context.Context, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM namespace_labels WHERE date = $1::date)`, date,
	).Scan(&exists)
	return exists, err
}

// NodeLabelsExistForDate returns true if node_labels already has rows for the given date.
func (r *LabelRepo) NodeLabelsExistForDate(ctx context.Context, date time.Time) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM node_labels WHERE date = $1::date)`, date,
	).Scan(&exists)
	return exists, err
}

// ── Pod labels ────────────────────────────────────────────────────────────────

type PodLabelInput struct {
	WorkloadID string
	Date       time.Time
	OwnerKind  string
	OwnerName  string
	Labels     map[string]string
}

func (r *LabelRepo) UpsertPod(ctx context.Context, in PodLabelInput) error {
	b, _ := json.Marshal(in.Labels)
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO pod_labels (workload_id, date, owner_kind, owner_name, labels, scraped_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (workload_id, date) DO UPDATE SET
			owner_kind = EXCLUDED.owner_kind,
			owner_name = EXCLUDED.owner_name,
			labels     = EXCLUDED.labels,
			scraped_at = NOW()
	`, in.WorkloadID, in.Date, in.OwnerKind, in.OwnerName, b)
	return err
}

// ── Namespace labels ──────────────────────────────────────────────────────────

type NamespaceLabelInput struct {
	NamespaceID string
	Date        time.Time
	Labels      map[string]string
}

func (r *LabelRepo) UpsertNamespace(ctx context.Context, in NamespaceLabelInput) error {
	b, _ := json.Marshal(in.Labels)
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO namespace_labels (namespace_id, date, labels, scraped_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (namespace_id, date) DO UPDATE SET
			labels     = EXCLUDED.labels,
			scraped_at = NOW()
	`, in.NamespaceID, in.Date, b)
	return err
}

// ── Node labels ───────────────────────────────────────────────────────────────

type NodeLabelInput struct {
	NodeID       string
	Date         time.Time
	AZ           string
	Region       string
	InstanceType string
	CapacityType string
	Nodegroup    string
	Labels       map[string]string
}

func (r *LabelRepo) UpsertNode(ctx context.Context, in NodeLabelInput) error {
	b, _ := json.Marshal(in.Labels)
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO node_labels (node_id, date, az, region, instance_type, capacity_type, nodegroup, labels, scraped_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
		ON CONFLICT (node_id, date) DO UPDATE SET
			az            = EXCLUDED.az,
			region        = EXCLUDED.region,
			instance_type = EXCLUDED.instance_type,
			capacity_type = EXCLUDED.capacity_type,
			nodegroup     = EXCLUDED.nodegroup,
			labels        = EXCLUDED.labels,
			scraped_at    = NOW()
	`, in.NodeID, in.Date, in.AZ, in.Region, in.InstanceType, in.CapacityType, in.Nodegroup, b)
	return err
}
