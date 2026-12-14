package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A notice whose text names a moment in the server's clock also carries the
// moment (RFC 3339, UTC) and the exact words it replaces, so the page shows it
// in the viewer's own time zone and date style (Task 71).
func TestNoticesCarryTheirMoment(t *testing.T) {
	at := time.Date(2026, 11, 18, 14, 2, 33, 0, time.FixedZone("X", 3*3600))
	wantAt := "2026-11-18T11:02:33Z"

	r := &Router{}
	r.SetStatusHealth(func() status.Health {
		return status.Health{SaveError: "database is locked", SaveErrorAt: at, Took: time.Second, Interval: 5 * time.Minute}
	})
	got := r.statusNotices(at)
	if len(got) != 1 {
		t.Fatalf("status notices: %+v", got)
	}
	if got[0].At != wantAt || got[0].AtText == "" || !strings.Contains(got[0].Text, "since "+got[0].AtText+" HOPS") {
		t.Errorf("status notice moment: at %q, atText %q, text %q", got[0].At, got[0].AtText, got[0].Text)
	}

	kinds := []string{database.ProblemBackupFailed, database.ProblemRotationFailed, database.ProblemRestoreFailed,
		database.ProblemCeilingDeleted, database.ProblemRestoreRecovered, database.ProblemRestoreImages, database.ProblemJournalMode, "something-new"}
	for _, k := range kinds {
		n := backupProblemNotice(store.BackupProblem{Kind: k, At: hopstime.Stamp(at), Trigger: "startup", Reason: "why it happened"})
		if n.At != wantAt || n.AtText == "" || !strings.Contains(n.Text, n.AtText) {
			t.Errorf("%s: at %q, atText %q, text %q", k, n.At, n.AtText, n.Text)
		}
	}
}

// Review R1 (round 3): no notice carries a time HOPS wrote in words itself: its words mark where the moment goes
// (store.MomentMark), and the page puts it there through the one formatter, so it can't be shown twice or in the
// server's own form.
func TestNoNoticeWritesItsMomentInWords(t *testing.T) {
	at := time.Date(2026, 11, 18, 14, 2, 33, 0, time.UTC)
	written := []string{hopstime.Words(at), hopstime.Clock(at)}
	check := func(what string, n notice) {
		t.Helper()
		for _, w := range written {
			if strings.Contains(n.Text, w) {
				t.Errorf("%s writes the time %q: %q", what, w, n.Text)
			}
		}
		if n.AtText != store.MomentMark || !strings.Contains(n.Text, store.MomentMark) || n.At != hopstime.Stamp(at) {
			t.Errorf("%s: at %q, atText %q, text %q", what, n.At, n.AtText, n.Text)
		}
	}
	r := &Router{}
	r.SetStatusHealth(func() status.Health {
		return status.Health{SaveError: "database is locked", SaveErrorAt: at, LoadError: "x", LoadErrorAt: at,
			Took: time.Second, Interval: 5 * time.Minute}
	})
	for _, n := range r.statusNotices(at) {
		check(n.ID, n)
	}
	for _, k := range []string{database.ProblemBackupFailed, database.ProblemRotationFailed, database.ProblemRestoreFailed,
		database.ProblemCeilingDeleted, database.ProblemRestoreRecovered, database.ProblemRestoreImages, database.ProblemJournalMode,
		database.ProblemUpgradeBackupFailed, database.ProblemDatabaseDamaged, "something-new"} {
		check(k, backupProblemNotice(store.BackupProblem{Kind: k, At: hopstime.Stamp(at), Trigger: "startup", Reason: "why it happened"}))
	}
	n, _ := sweepFactNotice(store.BackupFacts{Sweep: &store.SweepFact{At: at.UnixMilli(), NotRemoved: []store.NotRemoved{{File: "a.png", Why: "w"}}}})
	check("sweep", n)
	// A clean-up that couldn't delete old backups names them on Settings › Backups (as the page names a backup), so
	// its words for the notice name no backup's time.
	for _, p := range backupFactProblems(store.BackupFacts{Rotation: &store.RotationFact{At: at.UnixMilli(),
		Failed: []store.RotationFailure{{MadeAt: at.UnixMilli(), Why: "w"}, {MadeAt: at.UnixMilli() - 1000, Why: "w"}}}}) {
		check("rotation", backupProblemNotice(p))
	}
}
