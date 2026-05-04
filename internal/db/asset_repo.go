package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AssetRepo struct {
	Pool *pgxpool.Pool
}

type AssetInput struct {
	ClusterID  string
	Type       string
	Name       string
	ExternalID string
	ProviderID string
}

func (r *AssetRepo) Upsert(ctx context.Context, a AssetInput) error {

	query := `
	INSERT INTO assets (
		cluster_id,
		type,
		name,
		external_id,
		metadata
	)
	VALUES ($1, $2, $3, $4, jsonb_build_object('provider_id', $5))
	ON CONFLICT (cluster_id, external_id)
	DO UPDATE SET
		name = EXCLUDED.name,
		metadata = EXCLUDED.metadata;
	`

	_, err := r.Pool.Exec(ctx,
		query,
		a.ClusterID,
		a.Type,
		a.Name,
		a.ExternalID,
		a.ProviderID,
	)

	return err
}
