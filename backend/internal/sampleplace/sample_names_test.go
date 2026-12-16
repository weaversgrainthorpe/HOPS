package sampleplace

import (
	"strings"
	"testing"
)

// Owner, 2026-12-09 ("yes"): the two dashboards are always "Sample 3.2" at /sample-3-2 and "Admin tools 3.2" at
// /admin-tools-3-2, whichever way HOPS adds them: a fresh install (store's TestFreshInstallReadsAsANewInstall), an
// upgrade's one-time add (store's TestTheUpgradeAddsTheSampleOnce) and a factory reset (store's TestFactoryResetPutsBackOnlyTheSampleDashboards,
// phase 3.9 b9). The Sample's own words that point at a dashboard stay true when the clash rule gives it the next free
// name: they say "this dashboard", never a name.
func TestSampleWordsSayThisDashboard(t *testing.T) {
	if strings.Contains(SampleConfig, "beside Admin tools") || !strings.Contains(SampleConfig, "beside this dashboard") {
		t.Fatal("the Admin tools note must point at its row by \"this dashboard\", which stays true under any name")
	}
}
