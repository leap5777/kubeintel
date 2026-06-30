package pricing

import (
	"context"
	"io"
	"log"
	"strings"
	"sync"
	"time"
)

const onDemandRefreshInterval = 24 * time.Hour

// PricingKey identifies a single pricing record for in-process map lookups.
type PricingKey struct {
	Provider, Region, InstanceType, OS, PriceType, UsageType string
}

// Service fetches, caches, and exposes pricing data.
// Cache priority: Redis → DB → AWS API.
// The in-process Map is always populated regardless of which source wins.
type Service struct {
	fetcher *Fetcher
	repo    *Repository
	redis   *RedisClient // nil when Redis is unavailable

	mu  sync.RWMutex
	Map map[PricingKey]PricingRecord // in-process cache, populated after FetchOnce
}

func NewService(fetcher *Fetcher, repo *Repository, redis *RedisClient) *Service {
	return &Service{
		fetcher: fetcher,
		repo:    repo,
		redis:   redis,
		Map:     make(map[PricingKey]PricingRecord),
	}
}

// FetchOnce runs a single full fetch across all regions and returns when done.
func (s *Service) FetchOnce(ctx context.Context) {
	log.Printf("[pricing] one-shot fetch starting, %d regions", len(awsRegions))
	s.fetchAll(ctx)
	log.Printf("[pricing] one-shot fetch complete, %d records in map", len(s.Map))
}

// Start runs an immediate fetch then refreshes on interval. Blocks until ctx is cancelled.
func (s *Service) Start(ctx context.Context) {
	log.Printf("[pricing] service starting, fetching %d regions", len(awsRegions))
	s.fetchAll(ctx)

	log.Printf("[pricing] initial fetch complete, next refresh in %s", onDemandRefreshInterval)
	ticker := time.NewTicker(onDemandRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			log.Printf("[pricing] refresh triggered")
			s.fetchAll(ctx)
		case <-ctx.Done():
			log.Printf("[pricing] context cancelled, shutting down")
			return
		}
	}
}

// Lookup returns the pricing record for a given key from the in-process map.
func (s *Service) Lookup(key PricingKey) (PricingRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.Map[key]
	return rec, ok
}

// LookupEC2 returns the on-demand Linux hourly rate for an instance type in a region.
// UsageType is not matched — first matching record wins.
func (s *Service) LookupEC2(region, instanceType string) (float64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k, v := range s.Map {
		if k.Provider == "aws" && k.Region == region &&
			k.InstanceType == instanceType && strings.EqualFold(k.OS, "linux") && k.PriceType == "ondemand" {
			return v.USDPerHour, true
		}
	}
	return 0, false
}

// LookupEKS returns the per-cluster EKS control-plane fee in $/hr (usage_type="perCluster").
func (s *Service) LookupEKS() (float64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k, v := range s.Map {
		if k.Provider == "aws" && k.InstanceType == "eks.cluster" && k.UsageType == "perCluster" {
			return v.USDPerHour, true
		}
	}
	return 0, false
}

func (s *Service) fetchAll(ctx context.Context) {
	start := time.Now()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	var (
		mu      sync.Mutex
		failed  []string
		success int
	)

	for _, region := range awsRegions {
		wg.Add(1)
		go func(r string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			log.Printf("[pricing] starting fetch: region=%s", r)
			if err := s.fetchRegion(ctx, r); err != nil {
				log.Printf("[pricing] ERROR region=%s err=%v", r, err)
				mu.Lock()
				failed = append(failed, r)
				mu.Unlock()
			} else {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(region)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		sem <- struct{}{}
		defer func() { <-sem }()

		log.Printf("[pricing] starting fetch: EKS global")
		if err := s.fetchEKS(ctx); err != nil {
			log.Printf("[pricing] ERROR EKS err=%v", err)
			mu.Lock()
			failed = append(failed, "EKS")
			mu.Unlock()
		} else {
			mu.Lock()
			success++
			mu.Unlock()
		}
	}()

	wg.Wait()

	elapsed := time.Since(start).Round(time.Millisecond)
	if len(failed) > 0 {
		log.Printf("[pricing] fetchAll done in %s: %d succeeded, %d failed: %v", elapsed, success, len(failed), failed)
	} else {
		log.Printf("[pricing] fetchAll done in %s: all %d succeeded", elapsed, success)
	}
}

// fetchRegion implements the three-layer cache: Redis → DB → AWS API.
func (s *Service) fetchRegion(ctx context.Context, region string) error {
	// ── Layer 1: Redis ────────────────────────────────────────────────────────
	if s.redis != nil && s.redis.Exists(ctx, "aws", region) {
		log.Printf("[pricing] SKIP region=%s found in Redis", region)
		records, err := s.redis.LoadAll(ctx, "aws", region)
		if err == nil && len(records) > 0 {
			s.warmMap(records)
			return nil
		}
		// Redis key existed but load failed — fall through to DB
		log.Printf("[pricing] WARN Redis load failed for region=%s, falling through: %v", region, err)
	}

	// ── Layer 2: DB (today's data) ────────────────────────────────────────────
	fresh, err := s.repo.IsFetchedToday(ctx, "aws", region)
	if err != nil {
		log.Printf("[pricing] WARN could not check DB freshness region=%s: %v", region, err)
	} else if fresh {
		log.Printf("[pricing] SKIP region=%s found in DB, loading into cache", region)
		records, err := s.repo.LoadRegion(ctx, "aws", region)
		if err != nil {
			log.Printf("[pricing] WARN DB load failed region=%s: %v", region, err)
		} else {
			s.warmMap(records)
			if s.redis != nil {
				if err := s.redis.Publish(ctx, records); err != nil {
					log.Printf("[pricing] WARN Redis publish failed region=%s: %v", region, err)
				} else {
					log.Printf("[pricing] Redis warmed from DB: region=%s records=%d", region, len(records))
				}
			}
			return nil
		}
	}

	// ── Layer 3: AWS API ──────────────────────────────────────────────────────
	resp, sourceURL, err := s.fetcher.FetchRegion(region)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	log.Printf("[pricing] HTTP 200: region=%s url=%s", region, sourceURL)
	return s.drainAndUpsert(ctx, resp.Body, sourceURL, region, "")
}

// fetchEKS implements the three-layer cache for EKS global pricing.
func (s *Service) fetchEKS(ctx context.Context) error {
	const eksRegionKey = "eks-global"

	// ── Layer 1: Redis ────────────────────────────────────────────────────────
	if s.redis != nil && s.redis.Exists(ctx, "aws", eksRegionKey) {
		log.Printf("[pricing] SKIP EKS found in Redis")
		records, err := s.redis.LoadAll(ctx, "aws", eksRegionKey)
		if err == nil && len(records) > 0 {
			s.warmMap(records)
			return nil
		}
		log.Printf("[pricing] WARN Redis load failed for EKS, falling through: %v", err)
	}

	// ── Layer 2: DB (today's data) ────────────────────────────────────────────
	fresh, err := s.repo.IsEKSFetchedToday(ctx)
	if err != nil {
		log.Printf("[pricing] WARN could not check DB freshness EKS: %v", err)
	} else if fresh {
		log.Printf("[pricing] SKIP EKS found in DB, loading into cache")
		records, err := s.repo.LoadEKS(ctx)
		if err != nil {
			log.Printf("[pricing] WARN DB load failed EKS: %v", err)
		} else {
			s.warmMap(records)
			if s.redis != nil {
				// Publish EKS records under the eks-global key
				keyed := make([]PricingRecord, len(records))
				copy(keyed, records)
				for i := range keyed {
					keyed[i].Region = eksRegionKey
				}
				if err := s.redis.Publish(ctx, keyed); err != nil {
					log.Printf("[pricing] WARN Redis publish failed EKS: %v", err)
				} else {
					log.Printf("[pricing] Redis warmed from DB: EKS records=%d", len(records))
				}
			}
			return nil
		}
	}

	// ── Layer 3: AWS API ──────────────────────────────────────────────────────
	resp, sourceURL, err := s.fetcher.FetchEKS()
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	log.Printf("[pricing] HTTP 200: EKS url=%s", sourceURL)
	return s.drainAndUpsert(ctx, resp.Body, sourceURL, eksRegionKey, eksRegionKey)
}

// drainAndUpsert parses a pricing response, saves to DB, publishes to Redis, warms the map.
// redisRegion overrides the region used as the Redis key; empty means use each record's own region.
func (s *Service) drainAndUpsert(ctx context.Context, body io.Reader, sourceURL, label, redisRegion string) error {
	fetchedAt := time.Now().UTC()
	out := make(chan PricingRecord, 200)
	parseErr := make(chan error, 1)

	go func() {
		parseErr <- Parse(body, sourceURL, fetchedAt, out)
	}()

	var (
		batch         = make([]PricingRecord, 0, 500)
		allRecords    []PricingRecord
		upsertErr     error
		totalRecords  int
		totalUpserted int
	)

	for rec := range out {
		totalRecords++
		if upsertErr != nil {
			continue
		}
		batch = append(batch, rec)
		allRecords = append(allRecords, rec)
		if len(batch) >= 500 {
			if err := s.repo.BulkUpsert(ctx, batch); err != nil {
				log.Printf("[pricing] ERROR upsert: label=%s err=%v", label, err)
				upsertErr = err
			} else {
				totalUpserted += len(batch)
			}
			batch = batch[:0]
		}
	}

	if upsertErr != nil {
		<-parseErr
		return upsertErr
	}
	if len(batch) > 0 {
		if err := s.repo.BulkUpsert(ctx, batch); err != nil {
			log.Printf("[pricing] ERROR upsert final batch: label=%s err=%v", label, err)
			<-parseErr
			return err
		}
		totalUpserted += len(batch)
	}

	if err := <-parseErr; err != nil {
		log.Printf("[pricing] ERROR parse: label=%s err=%v", label, err)
		return err
	}

	log.Printf("[pricing] done: label=%s parsed=%d upserted=%d", label, totalRecords, totalUpserted)

	// Warm in-process map
	s.warmMap(allRecords)

	// Publish to Redis — override region key for EKS so records don't pollute per-region keys.
	if s.redis != nil && len(allRecords) > 0 {
		toPublish := allRecords
		if redisRegion != "" {
			keyed := make([]PricingRecord, len(allRecords))
			copy(keyed, allRecords)
			for i := range keyed {
				keyed[i].Region = redisRegion
			}
			toPublish = keyed
		}
		if err := s.redis.Publish(ctx, toPublish); err != nil {
			log.Printf("[pricing] WARN Redis publish failed label=%s: %v", label, err)
		} else {
			log.Printf("[pricing] Redis published: label=%s records=%d", label, len(toPublish))
		}
	}

	return nil
}

// warmMap merges records into the in-process map (thread-safe).
func (s *Service) warmMap(records []PricingRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range records {
		s.Map[PricingKey{
			Provider:     rec.Provider,
			Region:       rec.Region,
			InstanceType: rec.InstanceType,
			OS:           rec.OS,
			PriceType:    rec.PriceType,
			UsageType:    rec.UsageType,
		}] = rec
	}
}
