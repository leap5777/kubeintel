package db

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
)

type WorkloadRepo struct {
	Pool *pgxpool.Pool
}

type WorkloadInput struct {
	NamespaceId string
	Name        string
}

func (r *WorkloadRepo) HasAnyData(ctx context.Context) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workloads)`).Scan(&exists)
	return exists, err
}

func (r *WorkloadRepo) Upsert(ctx context.Context, w WorkloadInput) error {
	query := `
	INSERT INTO workloads (namespace_id, name, type)
	VALUES (
		$1,
		$2,
		'pod'
	)
	ON CONFLICT (namespace_id, name)
	DO NOTHING;
	`

	log.Printf("SQL: insert workload")
	log.Printf("ARGS: pod=%s", w.Name)

	_, err := r.Pool.Exec(ctx,
		query,
		w.NamespaceId,
		w.Name,
	)

	return err
}

func (r *WorkloadRepo) GetWorkloadMap(ctx context.Context) (map[string]string, error) {
	query := `
	SELECT w.name, n.name, c.name, w.id
	FROM workloads w
	JOIN namespaces n ON w.namespace_id = n.id
	JOIN clusters c ON n.cluster_id = c.id
	`

	rows, err := r.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	workloadMap := make(map[string]string)

	for rows.Next() {
		var pod, namespace, cluster, id string

		if err := rows.Scan(&pod, &namespace, &cluster, &id); err != nil {
			return nil, err
		}

		key := cluster + ":" + namespace + ":" + pod
		workloadMap[key] = id
	}

	return workloadMap, nil
}
