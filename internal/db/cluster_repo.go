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

func (r *ClusterRepo) HasAnyData(ctx context.Context) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clusters)`).Scan(&exists)
	return exists, err
}

// NameExists returns true if a cluster with the given name already exists.
func (r *ClusterRepo) NameExists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM clusters WHERE name = $1)`, name,
	).Scan(&exists)
	return exists, err
}

// GetClusterNameByID returns the cluster name for a given UUID.
func (r *ClusterRepo) GetClusterNameByID(ctx context.Context, id string) (string, error) {
	var name string
	err := r.Pool.QueryRow(ctx, `SELECT name FROM clusters WHERE id = $1`, id).Scan(&name)
	return name, err
}

// UpsertAndReturnID inserts or updates a cluster and returns its UUID.
func (r *ClusterRepo) UpsertAndReturnID(ctx context.Context, c ClusterInput) (string, error) {
	var id string
	err := r.Pool.QueryRow(ctx, `
		INSERT INTO clusters (name, cloud_account_id, region, environment, last_seen)
		VALUES (
			$1,
			(SELECT id FROM cloud_accounts WHERE provider = $2 AND account_id = $3),
			$4, $5, NOW()
		)
		ON CONFLICT (name, cloud_account_id) DO UPDATE SET
			region      = EXCLUDED.region,
			environment = EXCLUDED.environment,
			last_seen   = NOW()
		RETURNING id
	`, c.Name, c.Provider, c.AccountID, c.Region, c.Environment).Scan(&id)
	return id, err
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
