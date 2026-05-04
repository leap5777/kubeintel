package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type ClusterRepo struct {
	Pool *pgxpool.Pool
}

type ClusterInput struct {
	Name        string
	Provider    string
	AccountID   string
	Region      string
	Environment string
}

func (r *ClusterRepo) Upsert(ctx context.Context, c ClusterInput) error {
	query := `
	INSERT INTO clusters (name, cloud_account_id, region, environment, last_seen)
	VALUES (
		$1,
		(SELECT id FROM cloud_accounts WHERE provider = $2 AND account_id = $3),
		$4,
		$5,
		NOW()
	)
	ON CONFLICT (name,cloud_account_id)
	DO UPDATE SET
		region = EXCLUDED.region,
		environment = EXCLUDED.environment,
		last_seen = NOW();
	`

	_, err := r.Pool.Exec(ctx,
		query,
		c.Name,
		c.Provider,
		c.AccountID,
		c.Region,
		c.Environment,
	)

	return err
}

func (r *ClusterRepo) GetClusterMap(ctx context.Context) (map[string]string, error) {
	query := `
	SELECT c.name, c.id
	FROM clusters c
	`

	rows, err := r.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	clusterMap := make(map[string]string)

	for rows.Next() {
		var name string
		var id string

		if err := rows.Scan(&name, &id); err != nil {
			return nil, err
		}

		clusterMap[name] = id
	}

	return clusterMap, nil
}
