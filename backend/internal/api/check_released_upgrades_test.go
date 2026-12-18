package api

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 4.1: Check database (the full check, with the backups part) on HOPS's data just after the upgrade of each
// released form finds nothing but what the owner ruled is to be found: link tiles with no address (owner, 2026-11-29:
// kept, and found by the check). The backups part finds nothing for the admin to delete either (the upgrade tidied
// its old files). It also says how long the check took, for the report (Pi Zero: it must stay quick).
func TestCheckDatabaseOnEachReleasedUpgradeFindsOnlyWhatTheOwnerRuled(t *testing.T) {
	cases := []struct{ release, fixture string }{
		{"v2.2.1", "v2_basic.json"}, {"v2.2.1", "v2_messy.json"},
		{"v3.0.1", "v2_basic.v31.json"}, {"v3.1.0", "v2_basic.v31.json"}, {"v3.1.0", "v2_messy.v31.json"},
		{"v3.1.0", "real_sample.json"},
	}
	for _, c := range cases {
		t.Run(c.release+"/"+c.fixture, func(t *testing.T) {
			dir := t.TempDir()
			raw := jsonText(t, fixtureDocument(t, c.fixture))
			db := oldInstallOf(t, dir, raw, c.release)
			putOldPictures(t, dir, raw)
			upgradeOldInstall(t, db, dir)
			pics := store.NewPictures(filepath.Join(dir, "pictures"))
			backups := store.NewBackupService(db, dir, pics, nil)
			start := time.Now()
			res := store.DatabaseCheck{DB: db, Pictures: pics, Backups: backups, Full: true, Trigger: dbcheck.CheckByButton}.Run(context.Background())
			took := time.Since(start)
			if res.Physical != dbcheck.PhysicalSound || !res.DataChecked || len(res.Unchecked) != 0 {
				t.Fatalf("physical %q, data checked %v, unchecked %v", res.Physical, res.DataChecked, res.Unchecked)
			}
			for _, f := range res.Findings {
				if !strings.Contains(f.Text, "This tile has no address") {
					t.Errorf("a finding on a released upgrade: %q (place %+v)", f.Text, f.Place)
				}
			}
			for _, p := range res.Parts {
				if p.Part == dbcheck.PartBackups {
					if p.Files == nil || p.Files.NoFile+p.Files.NotListed+p.Files.SetAside+p.Files.OldFiles != 0 || p.Files.Unchecked != "" {
						t.Errorf("backups part files %+v: want nothing to delete after the upgrade", p.Files)
					}
				} else if p.State != dbcheck.PartOK && !(p.Part == dbcheck.PartData && p.State == dbcheck.PartProblems) {
					t.Errorf("part %s is %q (%s)", p.Part, p.State, p.Reason)
				}
			}
			t.Logf("%s %s: the full check took %s, %d findings (link tiles with no address)", c.release, c.fixture, took.Round(time.Millisecond), res.Count)
		})
	}
}
