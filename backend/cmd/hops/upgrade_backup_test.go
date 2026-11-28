package main

import (
	"compress/gzip"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 199 (owner, 2026-11-27: "change hops so it does do a safety backup
// before an upgrade"): at start, when this HOPS is newer than the one that
// last ran on the data, a pinned safety backup "Before the upgrade to X" is
// taken before anything is migrated or converted.

// olderData is a data folder as an older HOPS left it: no record of the
// version that ran, and without a table this HOPS adds (so a backup taken
// after the migrations would show it). It returns hops.db's path.
func olderData(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	db, err := database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"DROP TABLE last_run_version", "DROP TABLE removed_pictures"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if config != "" {
		if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", config); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	return dbPath
}

// openAsAtStart opens the data as main does before the migrations (Open), with
// the start's backup manager.
func openAsAtStart(t *testing.T, dbPath string) (*sql.DB, *database.BackupManager) {
	t.Helper()
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bm := database.NewBackupManager(dbPath)
	bm.SetCleanupWait(farFuture())
	return db, bm
}

// farFuture holds every clean-up, as main does until the settings are read.
func farFuture() time.Time { return time.Now().AddDate(100, 0, 0) }

func listed(t *testing.T, bm *database.BackupManager) []database.BackupInfo {
	t.Helper()
	list, err := bm.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// backupHasTable says whether the (compressed) backup at path holds table.
func backupHasTable(t *testing.T, path, table string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(t.TempDir(), "plain.db")
	out, err := os.Create(plain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, zr); err != nil {
		t.Fatal(err)
	}
	out.Close()
	bdb, err := sql.Open("sqlite", plain)
	if err != nil {
		t.Fatal(err)
	}
	defer bdb.Close()
	var n int
	if err := bdb.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestUpgradeBackup_OlderDataGetsOnePinnedBackupBeforeAnyMigration(t *testing.T) {
	dbPath := olderData(t, "")
	db, bm := openAsAtStart(t, dbPath)

	up := takeUpgradeBackup(bm, db, "3.2.1")
	if up.Err != nil || !up.Taken || up.Reason != "pre-upgrade-to-3.2.1" {
		t.Fatalf("got %+v, want a backup before the upgrade to 3.2.1", up)
	}
	list := listed(t, bm)
	if len(list) != 1 || list[0].Kind != "pre-upgrade-to-3.2.1" || !list[0].Pinned {
		t.Fatalf("backups %+v, want one pinned pre-upgrade-to-3.2.1", list)
	}
	// Taken before the migrations: it holds the data as the older HOPS left it.
	if backupHasTable(t, list[0].Path, "removed_pictures") {
		t.Fatal("the safety backup was taken after the migrations")
	}
	if err := database.Migrate(db, dbPath); err != nil {
		t.Fatal(err)
	}
	// The record: written after the start, so the next start of the same HOPS makes none.
	recordVersionRan(bm, db, up, "3.2.1")
	if v, found, err := database.ReadVersionRan(db); err != nil || !found || v != "3.2.1" {
		t.Fatalf("recorded %q %v %v", v, found, err)
	}
	again := takeUpgradeBackup(bm, db, "3.2.1")
	if again.Taken || again.Err != nil || again.Reason != "" {
		t.Fatalf("the same version again: %+v, want no backup", again)
	}
	if n := len(listed(t, bm)); n != 1 {
		t.Fatalf("%d backups after a restart of the same version, want 1", n)
	}
	if ps := bm.Problems(); len(ps) != 0 {
		t.Fatalf("problems after a good upgrade: %+v", ps)
	}
}

func TestUpgradeBackup_SameOlderOrFreshMakesNone(t *testing.T) {
	// A fresh install: nothing to protect.
	fresh := filepath.Join(t.TempDir(), "hops.db")
	db, bm := openAsAtStart(t, fresh)
	if up := takeUpgradeBackup(bm, db, "3.2.1"); up.Taken || up.Err != nil || up.Reason != "" {
		t.Fatalf("fresh install: %+v", up)
	}
	if err := database.Migrate(db, fresh); err != nil {
		t.Fatal(err)
	}
	recordVersionRan(bm, db, upgradeBackup{}, "3.2.1")
	if v, _, _ := database.ReadVersionRan(db); v != "3.2.1" {
		t.Fatalf("a fresh install recorded %q", v)
	}
	// Same version, then an older HOPS (a downgrade): no backup, and the older one is recorded.
	for _, running := range []string{"3.2.1", "3.2.0"} {
		if up := takeUpgradeBackup(bm, db, running); up.Taken || up.Err != nil {
			t.Fatalf("%s on 3.2.1's data: %+v", running, up)
		}
		recordVersionRan(bm, db, upgradeBackup{}, running)
	}
	if v, _, _ := database.ReadVersionRan(db); v != "3.2.0" {
		t.Fatalf("after the downgrade the record says %q", v)
	}
	if n := len(listed(t, bm)); n != 0 {
		t.Fatalf("%d backups, want none", n)
	}
	// Back up to 3.2.1: an upgrade again.
	if up := takeUpgradeBackup(bm, db, "3.2.1"); !up.Taken {
		t.Fatalf("3.2.0 → 3.2.1: %+v", up)
	}
}

// The last-run version can't be read: treated as unknown, a backup is taken
// (never skipped silently) and a notice says so.
func TestUpgradeBackup_UnknownVersionTakesOneAndSaysSo(t *testing.T) {
	for name, setup := range map[string]string{
		"not a version": "CREATE TABLE last_run_version (id INTEGER PRIMARY KEY CHECK (id = 1), version TEXT NOT NULL); INSERT INTO last_run_version VALUES (1, 'banana')",
		"unreadable":    "CREATE TABLE last_run_version (id INTEGER PRIMARY KEY, other TEXT)",
	} {
		t.Run(name, func(t *testing.T) {
			dbPath := olderData(t, "")
			db, bm := openAsAtStart(t, dbPath)
			if _, err := db.Exec(setup); err != nil {
				t.Fatal(err)
			}
			up := takeUpgradeBackup(bm, db, "3.2.1")
			if !up.Taken || up.Err != nil {
				t.Fatalf("got %+v, want a backup", up)
			}
			var note *database.BackupProblem
			for _, p := range bm.Problems() {
				if p.Kind == database.ProblemVersionNote {
					p := p
					note = &p
				}
			}
			// N2 (review 1): it names what it couldn't read, and which value wasn't a version.
			want := map[string]string{"not a version": `the version it recorded, "banana", isn't a HOPS version`, "unreadable": "couldn't read which HOPS last used this data"}[name]
			if note == nil || !strings.Contains(note.Reason, want) || !strings.Contains(note.Reason, "made a safety backup") {
				t.Fatalf("no notice saying why: %+v", bm.Problems())
			}
			if !bm.DismissProblem(database.ProblemVersionNote) {
				t.Fatal("the notice can't be dismissed")
			}
		})
	}
}

// The backup can't be made: the conversions are refused, a sticky notice says
// why (not cleared by a later backup at this start), nothing is recorded, so
// the next start tries again.
func TestUpgradeBackup_FailureRefusesConversionsAndStays(t *testing.T) {
	dbPath := olderData(t, "")
	db, bm := openAsAtStart(t, dbPath)
	bm.SetFailureHooks(database.FailureHooks{Create: func(reason string) error {
		if reason == "pre-upgrade-to-3.2.1" {
			return errors.New("no space left on device")
		}
		return nil
	}})
	up := takeUpgradeBackup(bm, db, "3.2.1")
	if up.Taken || up.Err == nil {
		t.Fatalf("got %+v, want a failure", up)
	}
	if err := preMigrationBackupFunc(bm, db, up, "3.2.1")(up.Reason); err == nil {
		t.Fatal("a conversion would go ahead without its backup")
	}
	if err := database.Migrate(db, dbPath); err != nil {
		t.Fatal(err)
	}
	recordVersionRan(bm, db, up, "3.2.1")
	if _, found, _ := database.ReadVersionRan(db); found {
		t.Fatal("the upgrade was recorded although its backup failed: the next start would not try again")
	}
	// A later backup at this start (the start-up one) doesn't hide it.
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	var failed *database.BackupProblem
	for _, p := range bm.Problems() {
		// I2 (review 1): its own kind, so its notice never shares an id with the start-up backup's.
		if p.Kind == database.ProblemUpgradeBackupFailed && p.Trigger == "pre-upgrade-to-3.2.1" {
			p := p
			failed = &p
		}
	}
	if failed == nil || !strings.Contains(failed.Reason, "disk is full") {
		t.Fatalf("the failed upgrade backup isn't said: %+v", bm.Problems())
	}
	if bm.DismissProblem(database.ProblemUpgradeBackupFailed) {
		t.Fatal("the failure notice could be dismissed")
	}
	// The next start tries again.
	bm.SetFailureHooks(database.FailureHooks{})
	if again := takeUpgradeBackup(bm, db, "3.2.1"); !again.Taken {
		t.Fatalf("the next start: %+v, want the backup", again)
	}
}

// One upgrade never makes two backups: when the data needs a conversion (HOPS
// 2, or the 3.0/3.1 layout), the upgrade backup has that conversion's name and
// stands for it.
func TestUpgradeBackup_MergedWithTheConversionBackup(t *testing.T) {
	cases := map[string]struct {
		config string
		reason string
	}{
		// One name (owner, 2026-11-28): every upgrade backup is "Before the upgrade to <version>".
		"HOPS 2 data":      {`{"dashboards":[]}`, "pre-upgrade-to-3.2.1"},
		"3.0/3.1 layout":   {`{"schemaVersion":3,"layoutVersion":2,"dashboards":[]}`, "pre-upgrade-to-3.2.1"},
		"this HOPS's form": {"", "pre-upgrade-to-3.2.1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dbPath := olderData(t, c.config)
			db, bm := openAsAtStart(t, dbPath)
			up := takeUpgradeBackup(bm, db, "3.2.1")
			if !up.Taken || up.Reason != c.reason {
				t.Fatalf("got %+v, want %s", up, c.reason)
			}
			if err := database.Migrate(db, dbPath); err != nil {
				t.Fatal(err)
			}
			_, backedUp, err := configdoc.MigrateWithBackup(db, preMigrationBackupFunc(bm, db, up, "3.2.1"))
			if err != nil {
				t.Fatal(err)
			}
			if c.config != "" && !backedUp {
				t.Fatal("the conversion didn't count the upgrade backup as its own")
			}
			list := listed(t, bm)
			if len(list) != 1 || list[0].Kind != c.reason || !list[0].Pinned {
				t.Fatalf("backups %+v, want exactly one pinned %s", list, c.reason)
			}
		})
	}
}

// The version can't be recorded: said, as the next start makes another backup.
func TestRecordVersionRan_FailureIsSaid(t *testing.T) {
	dbPath := olderData(t, "")
	db, bm := openAsAtStart(t, dbPath)
	up := takeUpgradeBackup(bm, db, "3.2.1")
	// No Migrate: the table isn't there, so the write fails.
	recordVersionRan(bm, db, up, "3.2.1")
	found := false
	for _, p := range bm.Problems() {
		if p.Kind == database.ProblemVersionNote && strings.Contains(p.Reason, "makes another safety backup") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a failed record isn't said: %+v", bm.Problems())
	}
}

// Task 199, round 2 (owner, 2026-11-28: "Release number changes only (Recommended)"): a backup only when
// the release number changes; dev and test builds of the same release don't add one. The name carries the
// release number; the full version that ran is still recorded.
func TestUpgradeBackup_ReleaseNumberChangesOnly(t *testing.T) {
	dbPath := olderData(t, "")
	db, bm := openAsAtStart(t, dbPath)
	if err := database.Migrate(db, dbPath); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		running string
		reason  string // "" none
	}{
		{"3.1.0", "pre-upgrade-to-3.1.0"}, // no record: older data
		{"3.2.0-rc1", "pre-upgrade-to-3.2.0"},
		{"3.2.0-dev.123.ffffffff", ""},
		{"3.2.0-dev.124.0aaaaaaa", ""},
		{"3.2.0", ""},
		{"3.2.1", "pre-upgrade-to-3.2.1"},
	}
	for _, st := range steps {
		up := takeUpgradeBackup(bm, db, st.running)
		if up.Err != nil || up.Reason != st.reason || up.Taken != (st.reason != "") {
			t.Fatalf("%s: %+v, want reason %q", st.running, up, st.reason)
		}
		recordVersionRan(bm, db, up, st.running)
		if v, _, _ := database.ReadVersionRan(db); v != st.running {
			t.Fatalf("%s: recorded %q, want the full version", st.running, v)
		}
	}
	if n := len(listed(t, bm)); n != 3 {
		t.Fatalf("%d backups, want 3 (one per release)", n)
	}
}

// Review 1, M1: an existing copy reused is not a backup made at this start, so the start-up backup isn't
// skipped for it.
func TestUpgradeBackup_ReusedCopyIsNotMade(t *testing.T) {
	dbPath := olderData(t, "")
	db, bm := openAsAtStart(t, dbPath)
	first := takeUpgradeBackup(bm, db, "3.2.1")
	if !first.Taken || !first.Made {
		t.Fatalf("first: %+v, want made", first)
	}
	// The record wasn't written (say its write failed): the next start finds the same copy.
	again := takeUpgradeBackup(bm, db, "3.2.1")
	if !again.Taken || again.Made {
		t.Fatalf("again: %+v, want taken (reused) but not made", again)
	}
	if n := len(listed(t, bm)); n != 1 {
		t.Fatalf("%d backups, want the one reused", n)
	}
}

// Review 1, N2: a running version HOPS can't read is named as such, never blamed on the record.
func TestUpgradeBackup_UnreadableRunningVersionIsNamed(t *testing.T) {
	dbPath := olderData(t, "")
	db, bm := openAsAtStart(t, dbPath)
	if err := database.Migrate(db, dbPath); err != nil {
		t.Fatal(err)
	}
	if err := database.RecordVersionRan(db, "3.2.0"); err != nil {
		t.Fatal(err)
	}
	if up := takeUpgradeBackup(bm, db, "banana"); !up.Taken {
		t.Fatalf("%+v, want a backup", up)
	}
	found := false
	for _, p := range bm.Problems() {
		if p.Kind == database.ProblemVersionNote {
			found = strings.Contains(p.Reason, `its own version, "banana", isn't a HOPS version`) && !strings.Contains(p.Reason, `"3.2.0"`)
		}
	}
	if !found {
		t.Fatalf("notes: %+v", bm.Problems())
	}
}
