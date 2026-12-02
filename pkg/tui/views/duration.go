package views

import "fmt"

// FieldOriginalEstimate is Jira's system field holding the original estimate
// in seconds.
const FieldOriginalEstimate = "timeoriginalestimate"

// FormatEstimate renders seconds as a Jira-style duration ("2h 30m").
func FormatEstimate(v any) string {
	var secs int64
	switch n := v.(type) {
	case nil:
		return noneLabelUpper
	case float64:
		secs = int64(n)
	case int64:
		secs = n
	case int:
		secs = int64(n)
	default:
		return formatCustomFieldValue(v)
	}
	if secs <= 0 {
		return "0m"
	}
	h := secs / 3600
	m := (secs % 3600) / 60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dm", m)
	}
}
