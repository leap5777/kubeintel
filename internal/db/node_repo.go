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
