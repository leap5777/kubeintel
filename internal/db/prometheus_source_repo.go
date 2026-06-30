package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PrometheusSource struct {
	ID            string
	Name          string
	URL           string
	ClusterID     *string // nullable
	AuthType      string  // "none" | "bearer" | "basic"
	BearerToken   *string // set when AuthType == "bearer"
	Username      *string // set when AuthType == "basic"
	Password      *string // set when AuthType == "basic"
	Timezone      string  // IANA timezone, e.g. "Asia/Kolkata"; defaults to "UTC"
	Region        *string // AWS/GCP/Azure region code, detected from Prometheus
	CloudProvider *string // "aws" | "gcp" | "azure" | "unknown"
	SourceType    string  // "single" | "federated"; default "single"
	Enabled       bool
	LastScrapedAt *time.Time
}

type PrometheusSourceRepo struct {
	Pool *pgxpool.Pool
}

// AllEnabled returns every source with enabled = true.
func (r *PrometheusSourceRepo) AllEnabled(ctx context.Context) ([]PrometheusSource, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT id, name, url, cluster_id,
		       auth_type, bearer_token, username, password,
		       timezone, region, cloud_provider, source_type, enabled, last_scraped_at
		FROM   prometheus_sources
		WHERE  enabled = TRUE
		ORDER  BY name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sources []PrometheusSource
	for rows.Next() {
		var s PrometheusSource
		if err := rows.Scan(
			&s.ID, &s.Name, &s.URL, &s.ClusterID,
			&s.AuthType, &s.BearerToken, &s.Username, &s.Password,
			&s.Timezone, &s.Region, &s.CloudProvider, &s.SourceType, &s.Enabled, &s.LastScrapedAt,
		); err != nil {
			return nil, err
		}
		sources = append(sources, s)
	}
	return sources, rows.Err()
}

// UpdateClusterID links a single-cluster source to its discovered cluster record.
// Pass an empty string to clear the link (sets cluster_id = NULL).
func (r *PrometheusSourceRepo) UpdateClusterID(ctx context.Context, id, clusterID string) error {
	var val *string
	if clusterID != "" {
		val = &clusterID
	}
	_, err := r.Pool.Exec(ctx, `
		UPDATE prometheus_sources
		SET    cluster_id = $2,
		       updated_at = NOW()
		WHERE  id = $1
	`, id, val)
	return err
}

// UpdateDetectedInfo persists the region, cloud provider, and IANA timezone
// detected from the Prometheus endpoint. Called once on first scrape;
// subsequent runs use the stored values and skip detection.
func (r *PrometheusSourceRepo) UpdateDetectedInfo(ctx context.Context, id, region, cloudProvider, timezone string) error {
	_, err := r.Pool.Exec(ctx, `
		UPDATE prometheus_sources
		SET    region         = $2,
		       cloud_provider = $3,
		       timezone       = $4,
		       updated_at     = NOW()
		WHERE  id = $1
	`, id, region, cloudProvider, timezone)
	return err
}

// MarkScraped stamps last_scraped_at = now for a given source id.
func (r *PrometheusSourceRepo) MarkScraped(ctx context.Context, id string) error {
	_, err := r.Pool.Exec(ctx, `
		UPDATE prometheus_sources
		SET    last_scraped_at = NOW(),
		       updated_at      = NOW()
		WHERE  id = $1
	`, id)
	return err
}

// Upsert inserts or updates a source by URL (the natural unique key).
func (r *PrometheusSourceRepo) Upsert(ctx context.Context, s PrometheusSource) error {
	_, err := r.Pool.Exec(ctx, `
		INSERT INTO prometheus_sources
		    (name, url, cluster_id, auth_type, bearer_token, username, password, timezone, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (url) DO UPDATE SET
		    name         = EXCLUDED.name,
		    cluster_id   = EXCLUDED.cluster_id,
		    auth_type    = EXCLUDED.auth_type,
		    bearer_token = EXCLUDED.bearer_token,
		    username     = EXCLUDED.username,
		    password     = EXCLUDED.password,
		    timezone     = EXCLUDED.timezone,
		    enabled      = EXCLUDED.enabled,
		    updated_at   = NOW()
	`,
		s.Name, s.URL, s.ClusterID,
		s.AuthType, s.BearerToken, s.Username, s.Password,
		s.Timezone, s.Enabled,
	)
	return err
}
