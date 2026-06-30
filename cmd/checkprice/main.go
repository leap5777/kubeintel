package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"kubeintel/internal/db"
	"kubeintel/internal/pricing"
)

func main() {
	cfg := db.Config{Host: "localhost", Port: 5433, User: "postgres", Password: "root", DBName: "kubeintel"}
	pool, err := db.NewPool(cfg)
	if err != nil { log.Fatal(err) }
	defer pool.Close()
	ctx := context.Background()

	r := pricing.NewRedisClient("localhost:6379")
	records, _ := r.LoadAll(ctx, "aws", "ap-south-1")
	fmt.Printf("Redis ap-south-1 records: %d\n", len(records))

	// Simulate LookupEC2 directly
	for _, rec := range records {
		if rec.InstanceType == "t3.medium" && strings.EqualFold(rec.OS, "linux") && rec.PriceType == "ondemand" {
			fmt.Printf("FOUND t3.medium linux ondemand: usd_per_hour=%f\n", rec.USDPerHour)
		}
	}
}
