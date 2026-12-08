package store

import "testing"

// Review R27-5 (R29 4, accurate): an upgrade rejected because the saved dashboards can't be read doesn't claim no HOPS
// wrote them, which would contradict its step ("Start the HOPS you had before again: it still opens your data"); the
// reason is in the log.
func TestUpgradeCorruptWhat_SaysOnlyWhatHappened(t *testing.T) {
	if want := "HOPS couldn't read your saved dashboards, so it didn't change anything"; upgradeCorruptWhat != want {
		t.Errorf("upgradeCorruptWhat = %q, want %q", upgradeCorruptWhat, want)
	}
}
