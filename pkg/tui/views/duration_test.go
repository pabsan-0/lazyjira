package views

import "testing"

func TestFormatEstimate(t *testing.T) {
	t.Parallel()
	cases := map[string]any{
		"2h 30m": 9000.0,
		"2h":     7200,
		"30m":    int64(1800),
		"0m":     0.0,
		"None":   nil,
		"Task":   "Task",
	}
	for want, in := range cases {
		if got := FormatEstimate(in); got != want {
			t.Errorf("FormatEstimate(%v) = %q; want %q", in, got, want)
		}
	}
}
