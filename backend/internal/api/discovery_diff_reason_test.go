package api

import (
	"errors"
	"strings"
	"testing"
)

// Task 106 fix round 1, I1: the reason a comparison failed has no lead of its own and never names
// a scan or a check (the page puts "Couldn't compare with the previous scan/check" in front).
func TestDiffFailureReasonNamesNoJob(t *testing.T) {
	for _, err := range []error{errors.New("database is locked"), errors.New("weird")} {
		got := diffFailureReason(err)
		if strings.Contains(got, "scan") || strings.Contains(got, "check") || strings.HasPrefix(got, "Couldn't compare") {
			t.Errorf("diffFailureReason(%v) = %q", err, got)
		}
		if !strings.Contains(got, "Settings › Logs") {
			t.Errorf("no next step: %q", got)
		}
	}
}
