//go:build dev

package discovery

import "strings"

// HoldScans makes every scan whose id starts with prefix count as having a
// live worker, for the test server only (--test-held-scans): an e2e spec
// writes "running" scans straight into the database to show a scan
// finishing while its page is open, and HOPS would otherwise mark them as
// stopped (SettleStuck). This file exists only in `-tags dev` builds.
func HoldScans(prefix string) {
	if prefix == "" {
		return
	}
	devHeldScan = func(scanID string) bool { return strings.HasPrefix(scanID, prefix) }
}
