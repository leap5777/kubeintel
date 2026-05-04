package jobs

import (
	"regexp"
	"strconv"
)

// ExtractAccount is now a package-level function accessible to any file in 'package jobs'
func ExtractAccount(metric map[string]string) (string, string, bool) {
	cloud := metric["cloud"]

	switch cloud {
	case "aws":
		accountID := metric["account_id"]
		if accountID == "" {
			return "", "", false
		}
		return "aws", accountID, true

	case "azure":
		providerID := metric["provider_id"]
		if providerID == "" {
			return "", "", false
		}

		// Reusable regex logic
		re := regexp.MustCompile(`/subscriptions/([^/]+)`)
		match := re.FindStringSubmatch(providerID)

		if len(match) < 2 {
			return "", "", false
		}

		return "azure", match[1], true
	}

	return "", "", false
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
