package pricing

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"
)

// raw AWS JSON shapes
type awsProduct struct {
	Sku        string `json:"sku"`
	Attributes struct {
		InstanceType    string `json:"instanceType"`
		RegionCode      string `json:"location"`
		OperatingSystem string `json:"operatingSystem"`
		VCPU            string `json:"vcpu"`
		Memory          string `json:"memory"`
		GPU             string `json:"gpu"`
		GPUMemory       string `json:"gpuMemory"`
		Storage         string `json:"storage"`
		UsageType       string `json:"usagetype"`
		PreInstalledSw  string `json:"preInstalledSw"`
		CapacityStatus  string `json:"capacitystatus"`
		MarketOption    string `json:"marketoption"`
		// non compute
		Operation   string `json:"operation"`
		VolumeType  string `json:"volumeType"`
		ServiceCode string `json:"servicecode"`
		Group       string `json:"group"`
	} `json:"attributes"`
}

type awsOfferTerm struct {
	PriceDimensions map[string]struct {
		PricePerUnit struct {
			USD string `json:"USD"`
		} `json:"pricePerUnit"`
	} `json:"priceDimensions"`
}

type awsPricingTerms struct {
	OnDemand map[string]map[string]*awsOfferTerm `json:"OnDemand"`
}

// Parse streams the AWS price list JSON and sends PricingRecords to out.
// Closes out when done or on error.
func Parse(body io.Reader, sourceURL string, fetchedAt time.Time, out chan<- PricingRecord) error {
	defer close(out)

	products := map[string]*awsProduct{} // sku → product
	var terms awsPricingTerms

	dec := json.NewDecoder(body)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		key, ok := tok.(string)
		if !ok {
			continue
		}

		switch key {
		case "products":
			dec.Token() // opening {
			for dec.More() {
				dec.Token() // sku key
				var p awsProduct
				if err := dec.Decode(&p); err != nil {
					continue
				}
				if isEC2Compute(p) || isNonCompute(p) {
					products[p.Sku] = &p
				}
			}

		case "terms":
			if err := dec.Decode(&terms); err != nil {
				return err
			}
		}
	}

	// join products with ondemand terms
	for sku, product := range products {
		skuTerms, ok := terms.OnDemand[sku]
		if !ok {
			continue
		}
		usd := extractUSD(skuTerms)
		if usd == 0 {
			continue
		}

		var rec PricingRecord
		switch {
		case isEC2Compute(*product):
			rec = buildComputeRecord(product, "ondemand", usd, sourceURL, fetchedAt)
		case isNonCompute(*product):
			rec = buildNonComputeRecord(product, "ondemand", usd, sourceURL, fetchedAt)
		default:
			continue
		}

		out <- rec
	}

	return nil
}

func isEC2Compute(p awsProduct) bool {
	return p.Attributes.PreInstalledSw == "NA" &&
		(strings.HasPrefix(p.Attributes.UsageType, "BoxUsage") ||
			strings.Contains(p.Attributes.UsageType, "-BoxUsage")) &&
		p.Attributes.CapacityStatus == "Used" &&
		p.Attributes.MarketOption == "OnDemand"
}

func isNonCompute(p awsProduct) bool {
	return isEBSVolume(p) || isEBSIOPS(p) || isLoadBalancer(p) || isNATGatewayHourly(p) || isNATGatewayPerGB(p) || isNetworkEgress(p) || isEKSCluster(p)
}

func isEBSVolume(p awsProduct) bool {
	ut := p.Attributes.UsageType
	return strings.Contains(ut, "EBS:VolumeUsage") &&
		!strings.Contains(ut, "EBS:VolumeP-IOPS") // IOPS charge handled separately
}

func isEBSIOPS(p awsProduct) bool {
	return strings.Contains(p.Attributes.UsageType, "EBS:VolumeP-IOPS")
}

func isLoadBalancer(p awsProduct) bool {
	return strings.Contains(p.Attributes.UsageType, "LoadBalancerUsage") &&
		(p.Attributes.Operation == "LoadBalancing:Network" ||
			p.Attributes.Operation == "LoadBalancing:Application")
}

func isNATGatewayHourly(p awsProduct) bool {
	return strings.Contains(p.Attributes.UsageType, "NatGateway-Hours")
}

func isNATGatewayPerGB(p awsProduct) bool {
	return strings.Contains(p.Attributes.UsageType, "NatGateway-Bytes")
}

func isNetworkEgress(p awsProduct) bool {
	ut := p.Attributes.UsageType
	// cross-AZ, cross-region, internet egress
	return strings.Contains(ut, "DataTransfer-Regional-Bytes") ||
		strings.Contains(ut, "DataTransfer-Out-Bytes") ||
		strings.Contains(ut, "DataTransfer-In-Bytes")
}

func isEKSCluster(p awsProduct) bool {
	// Matches all three EKS cluster billing tiers from the pricing JSON:
	//   AmazonEKS-Hours:perCluster        — standard fee   ($0.10/hr)
	//   AmazonEKS-Hours:extendedSupport   — deprecated k8s ($0.50/hr)
	//   AmazonEKS-Hours:*-ProvisionedTier — Zonal Shift    ($1.65–$13.90/hr)
	// EKS Auto Mode node SKUs use "EKS-Auto:" prefix and are intentionally excluded.
	return strings.Contains(p.Attributes.UsageType, "AmazonEKS-Hours:")
}

// eksUsageType extracts the billing tier suffix from an EKS usage type string.
// "APS3-AmazonEKS-Hours:perCluster"       → "perCluster"
// "APS3-AmazonEKS-Hours:2XL-ProvisionedTier" → "2XL-ProvisionedTier"
func eksUsageType(usageType string) string {
	_, after, found := strings.Cut(usageType, "AmazonEKS-Hours:")
	if !found {
		return "perCluster"
	}
	return after
}

func extractUSD(skuTerms map[string]*awsOfferTerm) float64 {
	for _, term := range skuTerms {
		for _, dim := range term.PriceDimensions {
			v, _ := strconv.ParseFloat(dim.PricePerUnit.USD, 64)
			return v
		}
	}
	return 0
}

// awsLocationToRegion maps the human-readable location in the pricing JSON to the AWS region code.
var awsLocationToRegion = map[string]string{
	// North America
	"US East (N. Virginia)":       "us-east-1",
	"US East (Ohio)":              "us-east-2",
	"US West (N. California)":     "us-west-1",
	"US West (Oregon)":            "us-west-2",
	"Canada (Central)":            "ca-central-1",
	"Canada West (Calgary)":       "ca-west-1",
	"Mexico (Central)":            "mx-central-1",
	// South America
	"South America (Sao Paulo)":   "sa-east-1",
	// Europe
	"EU (Ireland)":                "eu-west-1",
	"EU (London)":                 "eu-west-2",
	"EU (Paris)":                  "eu-west-3",
	"EU (Frankfurt)":              "eu-central-1",
	"EU (Zurich)":                 "eu-central-2",
	"EU (Stockholm)":              "eu-north-1",
	"EU (Milan)":                  "eu-south-1",
	"EU (Spain)":                  "eu-south-2",
	// Middle East & Africa
	"Middle East (Bahrain)":       "me-south-1",
	"Middle East (UAE)":           "me-central-1",
	"Africa (Cape Town)":          "af-south-1",
	"Israel (Tel Aviv)":           "il-central-1",
	// Asia Pacific
	"Asia Pacific (Mumbai)":       "ap-south-1",
	"Asia Pacific (Hyderabad)":    "ap-south-2",
	"Asia Pacific (Singapore)":    "ap-southeast-1",
	"Asia Pacific (Sydney)":       "ap-southeast-2",
	"Asia Pacific (Jakarta)":      "ap-southeast-3",
	"Asia Pacific (Melbourne)":    "ap-southeast-4",
	"Asia Pacific (Malaysia)":     "ap-southeast-5",
	"Asia Pacific (Thailand)":     "ap-southeast-7",
	"Asia Pacific (Tokyo)":        "ap-northeast-1",
	"Asia Pacific (Seoul)":        "ap-northeast-2",
	"Asia Pacific (Osaka)":        "ap-northeast-3",
	"Asia Pacific (Hong Kong)":    "ap-east-1",
	"Asia Pacific (Taipei)":       "ap-east-2",
	// China
	"China (Beijing)":             "cn-north-1",
	"China (Ningxia)":             "cn-northwest-1",
	// GovCloud
	"AWS GovCloud (US-East)":      "us-gov-east-1",
	"AWS GovCloud (US-West)":      "us-gov-west-1",
}

func buildComputeRecord(p *awsProduct, priceType string, usd float64, sourceURL string, fetchedAt time.Time) PricingRecord {
	vcpu, _ := strconv.ParseFloat(p.Attributes.VCPU, 64)
	memGB := parseMemoryGB(p.Attributes.Memory) // "8 GiB" → 8.0
	gpuCount, _ := strconv.Atoi(p.Attributes.GPU)

	region := awsLocationToRegion[p.Attributes.RegionCode]
	if region == "" {
		region = p.Attributes.RegionCode // fall back to raw value if not in map
	}

	return PricingRecord{
		Provider:       "aws",
		Region:         region,
		InstanceType:   p.Attributes.InstanceType,
		OS:             strings.ToLower(p.Attributes.OperatingSystem),
		PriceType:      priceType,
		UsageType:      "NA",
		SKU:            p.Sku,
		USDPerHour:     usd,
		VCPU:           vcpu,
		MemoryGB:       memGB,
		GPUCount:       gpuCount,
		StorageType:    p.Attributes.Storage,
		InstanceFamily: instanceFamily(p.Attributes.InstanceType), // "m5.large" → "m5"
		FetchedAt:      fetchedAt,
		SourceURL:      sourceURL,
	}
}

func buildNonComputeRecord(p *awsProduct, pricingType string, usd float64, sourceURL string, fetchedAt time.Time) PricingRecord {
	region := resolveRegion(p.Attributes.RegionCode)
	ut := p.Attributes.UsageType

	rec := PricingRecord{
		Provider:  "aws",
		Region:    region,
		OS:        "NA",
		PriceType: pricingType,
		UsageType: "NA",
		SKU:       p.Sku,
		FetchedAt: fetchedAt,
		SourceURL: sourceURL,
	}

	switch {
	case isEBSVolume(*p):
		// AWS publishes per GB-month → convert to per GB-hour
		volType := ebsVolumeType(ut)
		rec.InstanceType = "ebs." + volType
		rec.InstanceFamily = "ebs"
		rec.StorageType = ebsStorageClass(volType)
		rec.USDPerHour = usd / 730 // GB-month → GB-hour

	case isEBSIOPS(*p):
		// per-IOPS charge for io1/io2: stored as raw rate (per IOPS-month)
		// convert to per IOPS-hour so the unit stays consistent
		rec.InstanceType = "ebs.io1.iops"
		if strings.Contains(ut, "io2") {
			rec.InstanceType = "ebs.io2.iops"
		}
		rec.InstanceFamily = "ebs"
		rec.StorageType = "SSD"
		rec.USDPerHour = usd / 730

	case isLoadBalancer(*p):
		// flat hourly rate, no conversion needed
		if p.Attributes.Operation == "LoadBalancing:Network" {
			rec.InstanceType = "nlb"
		} else {
			rec.InstanceType = "alb"
		}
		rec.InstanceFamily = "load_balancer"
		rec.StorageType = "NA"
		rec.USDPerHour = usd

	case isNATGatewayHourly(*p):
		// flat hourly rate per NAT gateway instance
		rec.InstanceType = "nat_gateway.hourly"
		rec.InstanceFamily = "nat_gateway"
		rec.StorageType = "NA"
		rec.USDPerHour = usd

	case isNATGatewayPerGB(*p):
		// per-GB processing fee
		rec.InstanceType = "nat_gateway.per_gb"
		rec.InstanceFamily = "nat_gateway"
		rec.StorageType = "NA"
		rec.USDPerHour = usd // raw per-GB rate, not time-based

	case isNetworkEgress(*p):
		rec.InstanceType, rec.InstanceFamily = networkEgressKey(ut)
		rec.StorageType = "NA"
		rec.USDPerHour = usd // per-GB rate

	case isEKSCluster(*p):
		rec.InstanceType = "eks.cluster"
		rec.InstanceFamily = "eks"
		rec.StorageType = "NA"
		rec.UsageType = eksUsageType(p.Attributes.UsageType) // "perCluster" | "extendedSupport" | "*-ProvisionedTier"
		rec.USDPerHour = usd
	}

	return rec
}

var ebsUsageTypeToVolume = map[string]string{
	"EBS:VolumeUsage.gp2":   "gp2",
	"EBS:VolumeUsage.gp3":   "gp3",
	"EBS:VolumeUsage.io2":   "io2",
	"EBS:VolumeUsage.piops": "io1",
	"EBS:VolumeUsage.st1":   "st1",
	"EBS:VolumeUsage.sc1":   "sc1",
	"EBS:VolumeUsage":       "standard",
}

func ebsVolumeType(usageType string) string {
	// strip region prefix: "USE1-EBS:VolumeUsage.gp3" → "EBS:VolumeUsage.gp3"
	idx := strings.Index(usageType, "EBS:")
	if idx >= 0 {
		usageType = usageType[idx:]
	}
	if vt, ok := ebsUsageTypeToVolume[usageType]; ok {
		return vt
	}
	return "unknown"
}

func ebsStorageClass(volType string) string {
	switch volType {
	case "gp2", "gp3", "io1", "io2":
		return "SSD"
	case "st1":
		return "HDD"
	case "sc1":
		return "HDD"
	default:
		return "NA"
	}
}

func networkEgressKey(usageType string) (instanceType, family string) {
	switch {
	case strings.Contains(usageType, "DataTransfer-Regional-Bytes"):
		return "network.cross_az", "network"
	case strings.Contains(usageType, "DataTransfer-Out-Bytes"):
		return "network.internet_egress", "network"
	case strings.Contains(usageType, "DataTransfer-In-Bytes"):
		return "network.internet_ingress", "network"
	default:
		return "network.transfer", "network"
	}
}
func resolveRegion(location string) string {
	if r, ok := awsLocationToRegion[location]; ok {
		return r
	}
	return location
}

func instanceFamily(instanceType string) string {
	parts := strings.SplitN(instanceType, ".", 2)
	if len(parts) == 2 {
		return parts[0]
	}
	return instanceType
}

func parseMemoryGB(s string) float64 {
	// "8 GiB" → 8.0
	s = strings.TrimSuffix(strings.TrimSpace(s), " GiB")
	v, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return v
}
