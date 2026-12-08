//go:build dev

package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Owner's ruling R24-1 (2026-12-08, "b"): a restore chosen on Settings › Backups while an upgrade has failed is put in
// place at the next start, before HOPS tries the upgrade again; if the restored data fails too, the failed page shows
// again with its own reason.

// makeBackupIn makes a backup ("by you") of dir's data as it is now, and gives its name.
func makeBackupIn(t *testing.T, dir string) string {
	t.Helper()
	db, err := database.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	m, err := s.Make(context.Background(), store.BackupByYou, "")
	if err != nil {
		t.Fatal(err)
	}
	return m.Backup.FileName
}

func setLastRun(t *testing.T, dir, v string) {
	t.Helper()
	db, err := database.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE data_facts SET last_run_version = ?`, v); err != nil {
		t.Fatal(err)
	}
}

func lastRunIn(t *testing.T, db *sql.DB) string {
	t.Helper()
	var v string
	if err := db.QueryRow(`SELECT last_run_version FROM data_facts`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// failedStart is a start whose upgrade fails (data a newer HOPS last used), its store closed again, as when HOPS
// restarts after the Restore click.
func failedStart(t *testing.T, dir string) {
	t.Helper()
	setLastRun(t, dir, "9.0.0")
	sw := runSwitch(t, dir, "3.2.0")
	if !sw.Outcome.Failed {
		t.Fatalf("the upgrade didn't fail: %+v", sw.Outcome)
	}
	_ = sw.Store.Close() // HOPS restarts after the click
}

// A good backup, staged while the upgrade had failed: the next start puts it in place first, then the upgrade runs on
// it and goes ahead.
func TestARestoreStagedWhileTheUpgradeFailedIsAppliedBeforeTheUpgrade(t *testing.T) {
	dir := switchedInstall(t)
	good := makeBackupIn(t, dir) // made while this HOPS (3.2.0) used the data
	failedStart(t, dir)
	stageIn(t, dir, func(*store.BackupService) string { return good })
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() {
		t.Fatalf("not applied: %+v %v %+v", r, r.Err, unsafe)
	}
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("the upgrade after the restore: %+v %+v", sw.Unsafe, sw.Outcome)
	}
	if got := lastRunIn(t, sw.Store); got != "3.2.0" {
		t.Fatalf("the restored data's record: %q", got)
	}
}

// A backup whose data fails the upgrade too (an older release's data, whose safety backup before the upgrade can't
// be made): put in place, then the failed page shows again with the upgrade's own reason for the restored data; never
// a pass, never the earlier failure's words standing in.
func TestARestoredBackupThatAlsoFailsShowsTheFailedPageAgain(t *testing.T) {
	dir := switchedInstall(t)
	setLastRun(t, dir, "3.1.9")
	older := makeBackupIn(t, dir) // data an older release (3.1.9) last used
	failedStart(t, dir)           // today's data: a newer HOPS's (9.0.0)
	stageIn(t, dir, func(*store.BackupService) string { return older })
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() {
		t.Fatalf("not applied: %+v %v %+v", r, r.Err, unsafe)
	}
	// The safety backup before using the restored data can't be made: something that isn't a folder is in the way.
	backups := filepath.Join(dir, "backups")
	if err := os.Rename(backups, backups+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backups, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	sw := runSwitch(t, dir, "3.2.0")
	if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "newer than the HOPS that last used this data (3.1.9)") ||
		strings.Contains(sw.Outcome.Plain, "9.0.0") {
		t.Fatalf("the restored data's own failure: %+v", sw.Outcome)
	}
}

// A restore stopped while it was being got ready (before the staged file was put in place) is not applied at all: the
// next start finds nothing staged, and the failed page shows as before.
func TestARestoreStoppedWhileBeingGotReadyIsNotApplied(t *testing.T) {
	dir := switchedInstall(t)
	failedStart(t, dir)
	pending := database.PendingRestorePath(store.LiveDBPath(dir))
	if err := os.WriteFile(pending+".tmp", []byte("half a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || r.applied() {
		t.Fatalf("applied a restore that was never staged: %+v %v %+v", r, r.Err, unsafe)
	}
	sw := runSwitch(t, dir, "3.2.0")
	if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "newer HOPS (9.0.0)") {
		t.Fatalf("%+v", sw.Outcome)
	}
}

// In this preview build, dashboards in no form any HOPS wrote end on the "can't start" page (the switch refuses
// them), where nothing is served: its words never send the admin to a Settings page.
func TestThePreviewsRefusalOfUnknownDataNamesNoSettingsPage(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT); INSERT INTO config VALUES (1, 'not json')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe == nil {
		t.Fatalf("not refused: %+v", sw.Outcome)
	}
	shown := sw.Unsafe.Lead + " " + sw.Unsafe.What + " " + strings.Join(sw.Unsafe.Steps, " ")
	if strings.Contains(shown, "Settings ›") || strings.Contains(shown, "Restore") {
		t.Fatalf("the page points at what it can't do: %q", shown)
	}
}
