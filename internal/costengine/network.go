package costengine

import (
	"net"
)

// TrafficClass categorizes network egress by destination.
type TrafficClass int

const (
	TrafficInZone      TrafficClass = iota // same AZ or private RFC-1918 → free
	TrafficInRegion                        // cross-AZ same region → $0.01/GB
	TrafficCrossRegion                     // inter-region → $0.02/GB
	TrafficInternet                        // public internet → $0.09/GB
)

// NetworkCostConfig maps IP CIDR ranges to traffic classes and holds the per-class
// egress rates. It mirrors the kubecost network cost Helm values structure.
type NetworkCostConfig struct {
	// CIDR lists for each traffic class. Evaluated in order; first match wins.
	InZoneCIDRs      []string
	InRegionCIDRs    []string
	CrossRegionCIDRs []string
	// Traffic not matched by any range above is classified as Internet.

	InZoneRatePerGB      float64
	InRegionRatePerGB    float64
	CrossRegionRatePerGB float64
	InternetRatePerGB    float64
}

// DefaultNetworkCostConfig classifies RFC-1918, loopback, and link-local
// addresses as in-zone (free). All other destinations are internet egress.
// This matches a standard single-AZ AWS VPC kubecost configuration.
var DefaultNetworkCostConfig = &NetworkCostConfig{
	InZoneCIDRs: []string{
		"127.0.0.0/8",    // loopback
		"169.254.0.0/16", // link-local
		"10.0.0.0/8",     // RFC-1918 (remove if multi-AZ cross-AZ is billable)
		"172.16.0.0/12",  // RFC-1918
		"192.168.0.0/16", // RFC-1918
	},
	InRegionCIDRs:    []string{},
	CrossRegionCIDRs: []string{},

	InZoneRatePerGB:      0.0,
	InRegionRatePerGB:    0.01,
	CrossRegionRatePerGB: 0.02,
	InternetRatePerGB:    networkEgressPerGB, // 0.1093 $/GB
}

type cidrEntry struct {
	class TrafficClass
	ipnet *net.IPNet
}

// NetworkClassifier parses CIDR ranges from a NetworkCostConfig and classifies
// destination IPs into traffic classes.
type NetworkClassifier struct {
	cfg    *NetworkCostConfig
	ranges []cidrEntry
}

// NewNetworkClassifier builds a classifier from cfg. Pass nil to use DefaultNetworkCostConfig.
func NewNetworkClassifier(cfg *NetworkCostConfig) *NetworkClassifier {
	if cfg == nil {
		cfg = DefaultNetworkCostConfig
	}
	nc := &NetworkClassifier{cfg: cfg}
	for _, cidr := range cfg.InZoneCIDRs {
		if _, n, err := net.ParseCIDR(cidr); err == nil {
			nc.ranges = append(nc.ranges, cidrEntry{TrafficInZone, n})
		}
	}
	for _, cidr := range cfg.InRegionCIDRs {
		if _, n, err := net.ParseCIDR(cidr); err == nil {
			nc.ranges = append(nc.ranges, cidrEntry{TrafficInRegion, n})
		}
	}
	for _, cidr := range cfg.CrossRegionCIDRs {
		if _, n, err := net.ParseCIDR(cidr); err == nil {
			nc.ranges = append(nc.ranges, cidrEntry{TrafficCrossRegion, n})
		}
	}
	return nc
}

// Classify returns the TrafficClass for a destination IP string.
// Unresolvable IPs and anything not matching a configured range → Internet.
func (nc *NetworkClassifier) Classify(ipStr string) TrafficClass {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return TrafficInternet
	}
	for _, e := range nc.ranges {
		if e.ipnet.Contains(ip) {
			return e.class
		}
	}
	return TrafficInternet
}

// RatePerGB returns the $/GB egress rate for the given traffic class.
func (nc *NetworkClassifier) RatePerGB(class TrafficClass) float64 {
	switch class {
	case TrafficInZone:
		return nc.cfg.InZoneRatePerGB
	case TrafficInRegion:
		return nc.cfg.InRegionRatePerGB
	case TrafficCrossRegion:
		return nc.cfg.CrossRegionRatePerGB
	default:
		return nc.cfg.InternetRatePerGB
	}
}

// CostForTraffic computes total egress cost from a per-class breakdown (class → GB).
// Used when per-destination metrics are available (e.g. from a CNI/eBPF agent).
func (nc *NetworkClassifier) CostForTraffic(trafficByClass map[TrafficClass]float64) float64 {
	var total float64
	for class, gb := range trafficByClass {
		total += gb * nc.RatePerGB(class)
	}
	return total
}

// FlatEgressCost returns cost for totalTxGB using the internet rate.
// Used when per-destination classification is unavailable — standard Prometheus
// metrics (container_network_transmit_bytes_total) do not carry destination IPs,
// so all egress is conservatively priced at the internet rate.
// To get per-destination classification, deploy a network cost agent (e.g. Hubble,
// Cilium, or the kubecost network-cost DaemonSet) and feed its metrics here.
func (nc *NetworkClassifier) FlatEgressCost(totalTxGB float64) float64 {
	return totalTxGB * nc.cfg.InternetRatePerGB
}
