package db

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
)

type NodeRepo struct {
	Pool *pgxpool.Pool
}

type NodeInput struct {
	ClusterId string
	Name      string
}

func (r *NodeRepo) HasAnyData(ctx context.Context) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nodes)`).Scan(&exists)
	return exists, err
}

// GetNodeMap returns a map of "cluster:node" → node UUID for all known nodes.
func (r *NodeRepo) GetNodeMap(ctx context.Context) (map[string]string, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT n.name, c.name, n.id
		FROM   nodes n
		JOIN   clusters c ON n.cluster_id = c.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	m := make(map[string]string)
	for rows.Next() {
		var node, cluster, id string
		if err := rows.Scan(&node, &cluster, &id); err != nil {
			return nil, err
		}
		m[cluster+":"+node] = id
	}
	return m, rows.Err()
}

// GetNodeMapByClusterName returns a map of "node" → node UUID for a single cluster.
// Used by single-cluster sources where the cluster label may be absent from metrics.
func (r *NodeRepo) GetNodeMapByClusterName(ctx context.Context, clusterName string) (map[string]string, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT n.name, n.id
		FROM   nodes n
		JOIN   clusters c ON n.cluster_id = c.id
		WHERE  c.name = $1
	`, clusterName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	m := make(map[string]string)
	for rows.Next() {
		var node, id string
		if err := rows.Scan(&node, &id); err != nil {
			return nil, err
		}
		m[node] = id
	}
	return m, rows.Err()
}

func (r *NodeRepo) Upsert(ctx context.Context, n NodeInput) error {
	query := `
	INSERT INTO nodes (cluster_id, name)
	VALUES (
		$1,
		$2
	)
	ON CONFLICT (cluster_id, name)
	DO NOTHING;
	`

	log.Printf("SQL: insert node")
	log.Printf("ARGS: node=%s", n.Name)

	_, err := r.Pool.Exec(ctx,
		query,
		n.ClusterId,
		n.Name,
	)

	return err
}
