package util

import (
	"fmt"
	"time"
)

// regionTimezone maps AWS region codes to IANA timezone names.
// Used to convert a local calendar day into the correct UTC window
// before issuing Prometheus range queries.
var regionTimezone = map[string]string{
	// North America
	"us-east-1":      "America/New_York",
	"us-east-2":      "America/New_York",
	"us-west-1":      "America/Los_Angeles",
	"us-west-2":      "America/Los_Angeles",
	"ca-central-1":   "America/Toronto",
	"ca-west-1":      "America/Vancouver",
	// Europe
	"eu-west-1":      "Europe/Dublin",
	"eu-west-2":      "Europe/London",
	"eu-west-3":      "Europe/Paris",
	"eu-central-1":   "Europe/Berlin",
	"eu-central-2":   "Europe/Zurich",
	"eu-north-1":     "Europe/Stockholm",
	"eu-south-1":     "Europe/Milan",
	"eu-south-2":     "Europe/Madrid",
	// Asia Pacific
	"ap-east-1":      "Asia/Hong_Kong",
	"ap-south-1":     "Asia/Kolkata",
	"ap-south-2":     "Asia/Hyderabad",
	"ap-southeast-1": "Asia/Singapore",
	"ap-southeast-2": "Australia/Sydney",
	"ap-southeast-3": "Asia/Jakarta",
	"ap-southeast-4": "Australia/Melbourne",
	"ap-southeast-5": "Asia/Kuala_Lumpur",
	"ap-northeast-1": "Asia/Tokyo",
	"ap-northeast-2": "Asia/Seoul",
	"ap-northeast-3": "Asia/Osaka",
	// Middle East & Africa
	"me-south-1":     "Asia/Bahrain",
	"me-central-1":   "Asia/Dubai",
	"af-south-1":     "Africa/Johannesburg",
	"il-central-1":   "Asia/Jerusalem",
	// South America
	"sa-east-1":      "America/Sao_Paulo",
}

// RegionToIANA returns the IANA timezone for an AWS region.
// Falls back to "UTC" for unknown regions.
func RegionToIANA(region string) string {
	if tz, ok := regionTimezone[region]; ok {
		return tz
	}
	return "UTC"
}

// DayWindow returns the UTC start and end times that bound a single
// local calendar day in the given IANA timezone.
//
// Example: date=2026-05-24, timezone="Asia/Kolkata" (UTC+5:30)
//   start = 2026-05-23 18:30:00 UTC
//   end   = 2026-05-24 18:30:00 UTC
//
// The day is midnight-to-midnight in local time, expressed as UTC.
func DayWindow(date time.Time, timezone string) (start, end time.Time, err error) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("unknown timezone %q: %w", timezone, err)
	}

	// Anchor to local midnight of the requested date
	local := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
	start = local.UTC()
	// Subtract 1s so the Prometheus range query end is exclusive — prevents
	// the boundary sample from being counted in both the current and next day.
	end = local.Add(24*time.Hour - time.Second).UTC()
	return start, end, nil
}
