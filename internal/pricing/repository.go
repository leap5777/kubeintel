package pricing

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pricingKey struct {
	provider, region, instanceType, os, priceType, usageType string
}

// LastFetchedAt returns the most recent fetched_at for a provider+region, or zero time if no data exists.
func (r *Repository) LastFetchedAt(ctx context.Context, provider, region string) (time.Time, error) {
	var t time.Time
	err := r.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(fetched_at), '1970-01-01') FROM cloud_pricing WHERE provider = $1 AND region = $2`,
		provider, region,
	).Scan(&t)
	return t, err
}

// IsFetchedToday returns true if pricing data for the given provider+region
// was already fetched on the current UTC calendar date.
func (r *Repository) IsFetchedToday(ctx context.Context, provider, region string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM cloud_pricing
			WHERE  provider       = $1
			AND    region         = $2
			AND    instance_type != 'eks.cluster'
			AND    fetched_at::date = (NOW() AT TIME ZONE 'UTC')::date
		)
	`, provider, region).Scan(&exists)
	return exists, err
}

// IsEKSFetchedToday returns true if EKS cluster pricing was already fetched today (UTC).
// EKS records span multiple regions so we check by instance_type rather than region.
func (r *Repository) IsEKSFetchedToday(ctx context.Context) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM cloud_pricing
			WHERE  provider      = 'aws'
			AND    instance_type = 'eks.cluster'
			AND    fetched_at::date = (NOW() AT TIME ZONE 'UTC')::date
		)
	`).Scan(&exists)
	return exists, err
}

type Repository struct {
	pool      *pgxpool.Pool
	batchSize int
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, batchSize: 500}
}

// LoadRegion returns all pricing records for a provider+region stored today (UTC).
func (r *Repository) LoadRegion(ctx context.Context, provider, region string) ([]PricingRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT provider, region, instance_type, os, price_type, usage_type,
		       usd_per_hour, vcpu, memory_gb, gpu_count, gpu_type,
		       sku, instance_family, storage_type, fetched_at, source_url
		FROM   cloud_pricing
		WHERE  provider       = $1
		AND    region         = $2
		AND    instance_type != 'eks.cluster'
		AND    fetched_at::date = (NOW() AT TIME ZONE 'UTC')::date
	`, provider, region)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []PricingRecord
	for rows.Next() {
		var rec PricingRecord
		if err := rows.Scan(
			&rec.Provider, &rec.Region, &rec.InstanceType, &rec.OS,
			&rec.PriceType, &rec.UsageType, &rec.USDPerHour,
			&rec.VCPU, &rec.MemoryGB, &rec.GPUCount, &rec.GPUType,
			&rec.SKU, &rec.InstanceFamily, &rec.StorageType,
			&rec.FetchedAt, &rec.SourceURL,
		); err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return records, rows.Err()
}

// LoadEKS returns all EKS pricing records stored today (UTC).
func (r *Repository) LoadEKS(ctx context.Context) ([]PricingRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT provider, region, instance_type, os, price_type, usage_type,
		       usd_per_hour, vcpu, memory_gb, gpu_count, gpu_type,
		       sku, instance_family, storage_type, fetched_at, source_url
		FROM   cloud_pricing
		WHERE  provider      = 'aws'
		AND    instance_type = 'eks.cluster'
		AND    fetched_at::date = (NOW() AT TIME ZONE 'UTC')::date
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []PricingRecord
	for rows.Next() {
		var rec PricingRecord
		if err := rows.Scan(
			&rec.Provider, &rec.Region, &rec.InstanceType, &rec.OS,
			&rec.PriceType, &rec.UsageType, &rec.USDPerHour,
			&rec.VCPU, &rec.MemoryGB, &rec.GPUCount, &rec.GPUType,
			&rec.SKU, &rec.InstanceFamily, &rec.StorageType,
			&rec.FetchedAt, &rec.SourceURL,
		); err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return records, rows.Err()
}

func (r *Repository) BulkUpsert(ctx context.Context, records []PricingRecord) error {
	if len(records) == 0 {
		return nil
	}

	// deduplicate by PK — last write wins within a batch
	seen := make(map[pricingKey]int, len(records))
	deduped := make([]PricingRecord, 0, len(records))
	for _, rec := range records {
		k := pricingKey{rec.Provider, rec.Region, rec.InstanceType, rec.OS, rec.PriceType, rec.UsageType}
		if idx, exists := seen[k]; exists {
			log.Printf("[pricing/repo] duplicate key skipped: provider=%s region=%s instance_type=%s os=%s price_type=%s (keeping later entry)", rec.Provider, rec.Region, rec.InstanceType, rec.OS, rec.PriceType)
			deduped[idx] = rec // overwrite with the later record
		} else {
			seen[k] = len(deduped)
			deduped = append(deduped, rec)
		}
	}
	if dupes := len(records) - len(deduped); dupes > 0 {
		log.Printf("[pricing/repo] deduped %d records → %d unique (dropped %d duplicates)", len(records), len(deduped), dupes)
	}
	records = deduped

	log.Printf("[pricing/repo] beginning BulkUpsert: %d records", len(records))

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// 1. create a temp table with same shape (no constraints)
	log.Printf("[pricing/repo] creating temp table")
	_, err = tx.Exec(ctx, `
          CREATE TEMP TABLE tmp_pricing (LIKE cloud_pricing INCLUDING DEFAULTS)
          ON COMMIT DROP
      `)
	if err != nil {
		return fmt.Errorf("create temp table: %w", err)
	}

	// 2. bulk copy all records into temp table — single round trip
	log.Printf("[pricing/repo] copying %d rows into tmp_pricing", len(records))
	_, err = tx.CopyFrom(
		ctx,
		pgx.Identifier{"tmp_pricing"},
		[]string{
			"provider", "region", "instance_type", "os", "price_type", "usage_type",
			"usd_per_hour", "vcpu", "memory_gb", "gpu_count", "gpu_type",
			"sku", "instance_family", "storage_type", "fetched_at", "source_url",
		},
		pgx.CopyFromSlice(len(records), func(i int) ([]any, error) {
			r := records[i]
			return []any{
				r.Provider, r.Region, r.InstanceType, r.OS, r.PriceType, r.UsageType,
				r.USDPerHour, r.VCPU, r.MemoryGB, r.GPUCount, r.GPUType,
				r.SKU, r.InstanceFamily, r.StorageType, r.FetchedAt, r.SourceURL,
			}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("copy from: %w", err)
	}

	// 3. upsert from temp → target — only write when price or specs actually changed
	log.Printf("[pricing/repo] running upsert from tmp_pricing → cloud_pricing")
	_, err = tx.Exec(ctx, `
          INSERT INTO cloud_pricing
          SELECT * FROM tmp_pricing
          ON CONFLICT (provider, region, instance_type, os, price_type, usage_type)
          DO UPDATE SET
              usd_per_hour    = EXCLUDED.usd_per_hour,
              vcpu            = EXCLUDED.vcpu,
              memory_gb       = EXCLUDED.memory_gb,
              gpu_count       = EXCLUDED.gpu_count,
              sku             = EXCLUDED.sku,
              instance_family = EXCLUDED.instance_family,
              storage_type    = EXCLUDED.storage_type,
              fetched_at      = EXCLUDED.fetched_at,
              source_url      = EXCLUDED.source_url
          WHERE cloud_pricing.fetched_at < EXCLUDED.fetched_at
            AND (
              cloud_pricing.usd_per_hour  IS DISTINCT FROM EXCLUDED.usd_per_hour  OR
              cloud_pricing.vcpu          IS DISTINCT FROM EXCLUDED.vcpu          OR
              cloud_pricing.memory_gb     IS DISTINCT FROM EXCLUDED.memory_gb     OR
              cloud_pricing.gpu_count     IS DISTINCT FROM EXCLUDED.gpu_count     OR
              cloud_pricing.storage_type  IS DISTINCT FROM EXCLUDED.storage_type
            )
      `)
	if err != nil {
		return fmt.Errorf("upsert from temp: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	log.Printf("[pricing/repo] BulkUpsert committed: %d records", len(records))
	return nil
}
