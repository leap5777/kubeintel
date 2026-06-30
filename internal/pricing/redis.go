package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

const redisPricingTTL = 25 * time.Hour

// RedisClient wraps go-redis and provides pricing-specific helpers.
type RedisClient struct {
	rdb *goredis.Client
}

// NewRedisClient connects to Redis and returns nil (not an error) if the ping fails,
// so callers can treat a nil RedisClient as "Redis unavailable".
func NewRedisClient(addr string) *RedisClient {
	rdb := goredis.NewClient(&goredis.Options{Addr: addr})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Printf("[pricing/redis] unavailable at %s: %v — falling back to DB+map", addr, err)
		_ = rdb.Close()
		return nil
	}
	log.Printf("[pricing/redis] connected: %s", addr)
	return &RedisClient{rdb: rdb}
}

func (r *RedisClient) Close() { _ = r.rdb.Close() }

// Delete removes the pricing hash for a provider+region from Redis.
func (r *RedisClient) Delete(ctx context.Context, provider, region string) {
	r.rdb.Del(ctx, regionKey(provider, region))
}

// regionKey returns the Redis key for a provider+region hash.
func regionKey(provider, region string) string {
	return fmt.Sprintf("pricing:%s:%s", provider, region)
}

// fieldKey returns the hash field for a single pricing record.
func fieldKey(rec PricingRecord) string {
	return fmt.Sprintf("%s:%s:%s:%s", rec.InstanceType, rec.OS, rec.PriceType, rec.UsageType)
}

type redisRecord struct {
	USDPerHour     float64 `json:"usd_per_hour"`
	VCPU           float64 `json:"vcpu"`
	MemoryGB       float64 `json:"memory_gb"`
	GPUCount       int     `json:"gpu_count"`
	GPUType        string  `json:"gpu_type"`
	SKU            string  `json:"sku"`
	InstanceFamily string  `json:"instance_family"`
	StorageType    string  `json:"storage_type"`
}

// Exists returns true if a pricing hash for this provider+region is already in Redis.
func (r *RedisClient) Exists(ctx context.Context, provider, region string) bool {
	n, err := r.rdb.Exists(ctx, regionKey(provider, region)).Result()
	return err == nil && n > 0
}

// Publish writes a batch of pricing records into Redis as a hash and sets a 25h TTL.
// All records must share the same provider+region (they're written to one key).
func (r *RedisClient) Publish(ctx context.Context, records []PricingRecord) error {
	// Group by region key — in practice callers pass one region at a time.
	type kv struct{ field, value string }
	byKey := make(map[string][]kv)

	for _, rec := range records {
		b, err := json.Marshal(redisRecord{
			USDPerHour:     rec.USDPerHour,
			VCPU:           rec.VCPU,
			MemoryGB:       rec.MemoryGB,
			GPUCount:       rec.GPUCount,
			GPUType:        rec.GPUType,
			SKU:            rec.SKU,
			InstanceFamily: rec.InstanceFamily,
			StorageType:    rec.StorageType,
		})
		if err != nil {
			continue
		}
		k := regionKey(rec.Provider, rec.Region)
		byKey[k] = append(byKey[k], kv{fieldKey(rec), string(b)})
	}

	for key, pairs := range byKey {
		args := make([]any, 0, len(pairs)*2)
		for _, p := range pairs {
			args = append(args, p.field, p.value)
		}
		pipe := r.rdb.Pipeline()
		pipe.HSet(ctx, key, args...)
		pipe.Expire(ctx, key, redisPricingTTL)
		if _, err := pipe.Exec(ctx); err != nil {
			return fmt.Errorf("redis HSET %s: %w", key, err)
		}
	}
	return nil
}

// LoadAll fetches all pricing records for a provider+region from Redis.
// Returns nil, nil if the key does not exist.
func (r *RedisClient) LoadAll(ctx context.Context, provider, region string) ([]PricingRecord, error) {
	key := regionKey(provider, region)
	fields, err := r.rdb.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return nil, nil
	}

	records := make([]PricingRecord, 0, len(fields))
	for field, val := range fields {
		var rr redisRecord
		if err := json.Unmarshal([]byte(val), &rr); err != nil {
			continue
		}
		// Parse field: instance_type:os:price_type:usage_type
		var instanceType, os, priceType, usageType string
		fmt.Sscanf(field, "%s", &field) // keep raw, split manually
		parts := splitField(field)
		if len(parts) == 4 {
			instanceType, os, priceType, usageType = parts[0], parts[1], parts[2], parts[3]
		}
		records = append(records, PricingRecord{
			Provider:       provider,
			Region:         region,
			InstanceType:   instanceType,
			OS:             os,
			PriceType:      priceType,
			UsageType:      usageType,
			USDPerHour:     rr.USDPerHour,
			VCPU:           rr.VCPU,
			MemoryGB:       rr.MemoryGB,
			GPUCount:       rr.GPUCount,
			GPUType:        rr.GPUType,
			SKU:            rr.SKU,
			InstanceFamily: rr.InstanceFamily,
			StorageType:    rr.StorageType,
		})
	}
	return records, nil
}

// splitField splits "a:b:c:d" into ["a","b","c","d"] on the first 3 colons only,
// so instance types like "db.m5.large" or usage types with colons are preserved.
func splitField(s string) []string {
	parts := make([]string, 0, 4)
	for i := 0; i < 3; i++ {
		idx := -1
		for j := 0; j < len(s); j++ {
			if s[j] == ':' {
				idx = j
				break
			}
		}
		if idx < 0 {
			break
		}
		parts = append(parts, s[:idx])
		s = s[idx+1:]
	}
	parts = append(parts, s)
	return parts
}
