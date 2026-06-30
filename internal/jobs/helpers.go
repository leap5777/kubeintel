package jobs

import (
	"strconv"
	"strings"
)

// ExtractAccount derives (provider, accountID) from a Prometheus metric map.
// It first tries the custom 'cloud'+'account_id' labels (federated setups),
// then falls back to parsing the standard 'provider_id' label from kube_node_info.
func ExtractAccount(metric map[string]string) (provider, accountID string, ok bool) {
	// ── federated / custom label path ────────────────────────────────────────
	cloud := metric["cloud"]
	switch cloud {
	case "aws":
		if id := metric["account_id"]; id != "" {
			return "aws", id, true
		}
	case "azure":
		if id := subscriptionFromProviderID(metric["provider_id"]); id != "" {
			return "azure", id, true
		}
	case "gcp", "gce":
		if id := gceProjectFromProviderID(metric["provider_id"]); id != "" {
			return "gcp", id, true
		}
	}

	// ── standard provider_id path ─────────────────────────────────────────────
	// AWS:   aws:///ap-south-1a/i-0xxx          → provider=aws, accountID=""
	//        aws:///123456789012/ap-south-1a/i-0 → provider=aws, accountID=12-digit
	// GCE:   gce://project-id/zone/name          → provider=gcp, accountID=project-id
	// Azure: azure:///subscriptions/sub-id/...   → provider=azure, accountID=sub-id
	pid := metric["provider_id"]
	if pid == "" {
		return "", "", false
	}
	return parseProviderID(pid)
}

// parseProviderID extracts (provider, accountID) from a standard Kubernetes provider_id.
func parseProviderID(pid string) (provider, accountID string, ok bool) {
	switch {
	case strings.HasPrefix(pid, "aws:"):
		// strip "aws:///" prefix, split remaining path
		path := strings.TrimPrefix(pid, "aws:///")
		parts := strings.SplitN(path, "/", 3)
		// 2-part: region-az/instance-id → no account
		// 3-part: account-id/region-az/instance-id
		if len(parts) >= 3 && isAWSAccountID(parts[0]) {
			return "aws", parts[0], true
		}
		return "aws", "", true // provider known, account unknown

	case strings.HasPrefix(pid, "gce:"):
		// gce://project-id/zone/name
		path := strings.TrimPrefix(pid, "gce://")
		parts := strings.SplitN(path, "/", 3)
		if len(parts) >= 1 && parts[0] != "" {
			return "gcp", parts[0], true
		}
		return "gcp", "", true

	case strings.HasPrefix(pid, "azure:"):
		if id := subscriptionFromProviderID(pid); id != "" {
			return "azure", id, true
		}
		return "azure", "", true
	}
	return "", "", false
}

func isAWSAccountID(s string) bool {
	if len(s) != 12 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func subscriptionFromProviderID(pid string) string {
	// azure:///subscriptions/<sub-id>/...
	const marker = "/subscriptions/"
	idx := strings.Index(pid, marker)
	if idx < 0 {
		return ""
	}
	rest := pid[idx+len(marker):]
	end := strings.IndexByte(rest, '/')
	if end < 0 {
		return rest
	}
	return rest[:end]
}

func gceProjectFromProviderID(pid string) string {
	// gce://project-id/zone/name
	path := strings.TrimPrefix(pid, "gce://")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) >= 1 {
		return parts[0]
	}
	return ""
}

// clusterLabel returns the cluster name from a metric label map.
// For single-cluster sources the label may be absent; fallback is used in that case.
func clusterLabel(metric map[string]string, fallback string) string {
	if v := metric["cluster"]; v != "" {
		return v
	}
	return fallback
}

func parseFloat(s string) float64 {
	val, _ := strconv.ParseFloat(s, 64)
	return val
}

func parseFloatv2(v []interface{}) float64 {
	if len(v) < 2 {
		return 0
	}
	s, _ := v[1].(string)
	f, _ := strconv.ParseFloat(s, 64)
	return f
}
