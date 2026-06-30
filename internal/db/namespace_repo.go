package db

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
)

type NamespaceRepo struct {
	Pool *pgxpool.Pool
}

type NamespaceInput struct {
	ClusterId string
	Name      string
}

func (r *NamespaceRepo) HasAnyData(ctx context.Context) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM namespaces)`).Scan(&exists)
	return exists, err
}

func (r *NamespaceRepo) Upsert(ctx context.Context, n NamespaceInput) error {
	query := `
	INSERT INTO namespaces (cluster_id, name)
	VALUES (
		$1,
		$2
	)
	ON CONFLICT (cluster_id, name)
	DO NOTHING;
	`

	log.Printf("SQL: %s", query)
	log.Printf("ARGS: name=%s",
		n.Name)

	_, err := r.Pool.Exec(ctx,
		query,
		n.ClusterId,
		n.Name,
	)

	return err
}

func (r *NamespaceRepo) GetNamespaceMap(ctx context.Context) (map[string]string, error) {
	query := `
	SELECT 
		n.name AS namespace,
		c.name AS cluster,
		n.id
	FROM namespaces n
	JOIN clusters c ON n.cluster_id = c.id
	`

	rows, err := r.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	namespaceMap := make(map[string]string)

	for rows.Next() {
		var namespace string
		var cluster string
		var id string

		if err := rows.Scan(&namespace, &cluster, &id); err != nil {
			return nil, err
		}

		key := cluster + ":" + namespace

		namespaceMap[key] = id
	}

	return namespaceMap, nil
}
