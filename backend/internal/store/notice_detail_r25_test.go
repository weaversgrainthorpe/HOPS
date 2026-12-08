package store

import (
	"context"
	"os"
	"strings"
	"testing"
)

// Fix round 25 (owner, 2026-12-08: "failure technical details should go"): no notice shows its technical side behind a
// Details fold any more, so each notice's technical side is written to HOPS's log, once, when what it tells of has
// happened: a restore's notices when the restore is in place (never from a carry that rolls back), an upgrade's
// carried notices after its commit, the check of a restored database when it runs. Nothing is lost silently.

// loggedNoticeDetail is the log message of a notice's technical side (noticeDetailLog), written out so this test
// reads the log as it is.
const loggedNoticeDetail = "the technical side of a notice on the admin's pages"

// noticeDetailsLogged counts the log lines of notices' technical sides, by kind, subject and detail, and fails the
// test on one logged under another component than want.
func noticeDetailsLogged(t *testing.T, records []map[string]any, component string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, r := range records {
		if r["msg"] != loggedNoticeDetail {
			continue
		}
		if r["component"] != component {
			t.Errorf("a notice's technical side logged as component %v, want %q: %v", r["component"], component, r)
		}
		kind, _ := r["notice"].(string)
		subject, _ := r["subject"].(string)
		detail, _ := r["detail"].(string)
		out[kind+"|"+subject+"|"+detail]++
	}
	return out
}

// An applied restore logs, once, what its carry couldn't read from the database HOPS had before (each group, with
// why) and the damage that database had: the notices say each in plain words, the log has the technical side.
func TestAnAppliedRestoreLogsItsNoticesTechnicalSideOnce(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		name := "one start"
		if stopped {
			name = "stopped after the carry"
		}
		t.Run(name, func(t *testing.T) {
			records := logRecords(t)
			dir := t.TempDir()
			f := newCarryFilesIn(t, dir)
			live := openFile(t, f.live, "")
			mustExec(t, live, `DROP TABLE version_check`)
			closeDB(t, live)
			if stopped {
				mustCarry(t, f)
			}
			applied, err := ApplyRestore(context.Background(), dir, "3.2.0", unreached)
			if err != nil || !applied.Applied() {
				t.Fatalf("ApplyRestore: %+v, %v", applied, err)
			}
			logged := noticeDetailsLogged(t, records(), "restore")
			if logged["damaged-before-restore|full-check|page 7"] != 1 {
				t.Errorf("the damage the replaced database had is not logged once: %v", logged)
			}
			lost := 0
			for k, n := range logged {
				if strings.HasPrefix(k, "restore-facts-lost|version-check|") && strings.TrimPrefix(k, "restore-facts-lost|version-check|") != "" {
					lost += n
				}
			}
			if lost != 1 {
				t.Errorf("what the carry couldn't read is logged %d times, want once, with why: %v", lost, logged)
			}
		})
	}
}

// A carry that rolls back keeps none of its notices, so none of their technical sides is logged.
func TestARolledBackCarryLogsNoNoticeDetail(t *testing.T) {
	records := logRecords(t)
	dir := t.TempDir()
	_ = newCarryFilesIn(t, dir)
	carryCrashAfter = func(s string) bool { return s == "keys" }
	t.Cleanup(func() { carryCrashAfter = nil })
	if applied, err := ApplyRestore(context.Background(), dir, "3.2.0", unreached); err == nil || applied.Applied() {
		t.Fatalf("the restore went ahead: %+v", applied)
	}
	for _, r := range records() {
		if r["msg"] == loggedNoticeDetail {
			t.Errorf("a notice of a restore that didn't happen is logged: %v", r)
		}
	}
}

// The check of a restored database logs what it found (or why it couldn't check), once, as it raises its notice.
func TestCheckRestoredLogsWhatItFound(t *testing.T) {
	records := logRecords(t)
	db := created(t)
	damageForQuickCheck(t, db)
	if n, err := CheckRestored(context.Background(), db, 10); err != nil || n == nil {
		t.Fatalf("%+v %v", n, err)
	}
	logged := noticeDetailsLogged(t, records(), "restore")
	found := 0
	for k, n := range logged {
		if strings.HasPrefix(k, "restored-damaged||") && strings.Contains(k, "zz_damaged") {
			found += n
		}
	}
	if found != 1 {
		t.Errorf("the damage found is logged %d times, want once: %v", found, logged)
	}
}

// An older HOPS's backup notices that the upgrade carries (a restore that failed, one that was undone) keep its old
// sentence only in HOPS's log, written once after the upgrade's commit.
func TestTheUpgradesCarriedNoticesAreLoggedOnce(t *testing.T) {
	shortBudget(t)
	records := logRecords(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.putJSON("backups/.notices.json", map[string]any{
		"restore":   map[string]any{"kind": "restore-failed", "at": "2026-01-02T03:04:05Z", "reason": "the file was damaged"},
		"recovered": map[string]any{"kind": "restore-recovered", "at": "2026-01-02T03:04:05Z", "reason": "An interrupted restore was undone: …"},
	})
	in.mustUpgrade()
	logged := noticeDetailsLogged(t, records(), "upgrade")
	for _, want := range []string{"restore-failed|older-hops|the file was damaged", "restore-recovered|undone|An interrupted restore was undone: …"} {
		if logged[want] != 1 {
			t.Errorf("%q logged %d times, want once: %v", want, logged[want], logged)
		}
	}
}

// An upgrade that fails keeps none of the notices it carried, so none is logged.
func TestAFailedUpgradeLogsNoCarriedNotice(t *testing.T) {
	shortBudget(t)
	records := logRecords(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.putJSON("backups/.notices.json", map[string]any{
		"restore": map[string]any{"kind": "restore-failed", "at": "2026-01-02T03:04:05Z", "reason": "the file was damaged"},
	})
	upgradeStepForTest = func(step string, _ querier) error {
		if step == stepWritten {
			return os.ErrDeadlineExceeded
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	if _, err := in.upgrade(); err == nil {
		t.Fatal("the upgrade went ahead")
	}
	for _, r := range records() {
		if r["msg"] == loggedNoticeDetail {
			t.Errorf("a notice of an upgrade that didn't happen is logged: %v", r)
		}
	}
}

// A picture sweep that couldn't run is kept as a fact (Settings › Backups and a notice say it in plain words), and its
// technical side is logged once, when it fails.
func TestASweepThatCouldntRunIsLoggedOnce(t *testing.T) {
	f := newBackupFixture(t)
	records := logRecords(t)
	mustExec(t, f.db, `ALTER TABLE picture_files RENAME TO picture_files_gone`)
	f.s.Sweep(context.Background())
	fact := f.s.Facts().Sweep
	if fact == nil || fact.Failed == "" {
		t.Fatalf("the sweep's fact: %+v", fact)
	}
	n := 0
	for _, r := range records() {
		if r["msg"] == "the picture sweep couldn't run; it tries again at the next clean-up" {
			if d, _ := r["detail"].(string); d == "" || r["component"] != "backup" {
				t.Errorf("logged without its technical side: %v", r)
			}
			n++
		}
	}
	if n != 1 {
		t.Errorf("the failed sweep is logged %d times, want once", n)
	}
}
