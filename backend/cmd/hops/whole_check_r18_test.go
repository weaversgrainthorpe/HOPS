package main

import (
	"os"
	"slices"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The review of Task 9.18 (R18-1 to R18-6): what the "can't start" page, its log lines and `hops unpack-backup` say.

// newFormData is this HOPS's own data in a new folder, last used by lastRun.
func newFormData(t *testing.T, lastRun string) string {
	t.Helper()
	dir := t.TempDir()
	first := runStart(t, dir, "3.2.0")
	if _, err := first.Store.Exec(`UPDATE data_facts SET last_run_version = ?`, lastRun); err != nil {
		t.Fatal(err)
	}
	if err := first.Store.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// R18-1: a damaged database is never backed up, so an upgrade of one is refused each time. The page says that it is damaged and
// has the steps to put a backup back, never "check the data folder and the disk, then start HOPS again", which helps nobody.
func TestADamagedDatabaseBeforeAnUpgradeIsSaidSo(t *testing.T) {
	for name, c := range map[string]struct{ lastRun, lead string }{
		"an older release's": {"3.1.9", "HOPS can't start: This HOPS (3.2.0) is newer than the HOPS that last used this data (3.1.9), so it makes " +
			"a safety backup before using it, and that backup couldn't be made: HOPS's database is damaged. HOPS didn't change your data."},
		"HOPS can't tell whose": {"nonsense", "HOPS can't start: HOPS couldn't tell which HOPS last used this data, so it makes a safety backup " +
			"before using it, and that backup couldn't be made: HOPS's database is damaged. HOPS didn't change your data."},
	} {
		t.Run(name, func(t *testing.T) {
			dir := newFormData(t, c.lastRun)
			overwriteTable(t, store.LiveDBPath(dir), "tabs")
			sw := runStart(t, dir, "3.2.0")
			if sw.Unsafe == nil {
				t.Fatalf("not refused: %+v", sw.Outcome)
			}
			if sw.Unsafe.Lead != c.lead {
				t.Errorf("lead:\n got %q\nwant %q", sw.Unsafe.Lead, c.lead)
			}
			program, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			if want := settingsUnreadableAtStart(dir, program).Steps; !slices.Equal(sw.Unsafe.Steps, want) {
				t.Errorf("steps:\n got %q\nwant %q", sw.Unsafe.Steps, want)
			}
		})
	}
}
