package costengine

// EBS storage rates: $/GB/hr = (monthly $/GB) / 720
// Source: AWS ap-south-1 pricing (used as regional default; override via pricing map when available)
var ebsRatePerGBHr = map[string]float64{
	"gp2": 0.112435 / 720,
	"gp3": 0.08995 / 720,
	"io1": 0.1292 / 720,
	"io2": 0.1292 / 720,
	"st1": 0.0503 / 720,
	"sc1": 0.0172 / 720,
}

// LB base fee: $/hr (excludes LCU charges)
var lbRatePerHr = map[string]float64{
	"alb": 0.0239,
	"nlb": 0.0239,
	"elb": 0.028,
}

const (
	cpuWeight            = 0.5
	ramWeight            = 0.5
	eksClusterFeeDefault = 0.10 // $/hr fallback when not in pricing map
	networkEgressPerGB   = 0.1093
)

func ebsRate(storageclass string) float64 {
	if r, ok := ebsRatePerGBHr[storageclass]; ok {
		return r
	}
	return ebsRatePerGBHr["gp2"]
}

func lbRate(lbType string) float64 {
	if r, ok := lbRatePerHr[lbType]; ok {
		return r
	}
	return lbRatePerHr["alb"]
}
