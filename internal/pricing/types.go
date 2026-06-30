package pricing

import "time"

type PricingRecord struct {
	Provider       string
	Region         string
	InstanceType   string
	OS             string
	PriceType      string // "ondemand" | "spot" | "reserved"
	UsageType      string // "NA" for most resources; EKS: "perCluster" | "extendedSupport" | "XL-ProvisionedTier" | ...
	USDPerHour     float64
	VCPU           float64
	MemoryGB       float64
	GPUCount       int
	GPUType        string
	SKU            string
	InstanceFamily string
	StorageType    string
	FetchedAt      time.Time
	SourceURL      string
}
