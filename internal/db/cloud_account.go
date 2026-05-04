package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type CloudAccountRepo struct {
	Pool *pgxpool.Pool
}

type CloudAccount struct {
	Provider  string
	AccountID string
	Name      string
}

func (r *CloudAccountRepo) Upsert(ctx context.Context, acc CloudAccount) error {
	query := `
	INSERT INTO cloud_accounts (provider, account_id, name)
	VALUES ($1, $2, $3)
	ON CONFLICT (provider, account_id)
	DO UPDATE SET name = EXCLUDED.name;
	`

	_, err := r.Pool.Exec(ctx, query, acc.Provider, acc.AccountID, acc.Name)
	return err
}
