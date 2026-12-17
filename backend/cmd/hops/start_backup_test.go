package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// backupsMade is every backup listed in the data folder, by why it was made.
func backupsMade(t *testing.T, s *store.BackupService) map[string]int {
	t.Helper()
	list, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, b := range list.Backups {
		out[b.Reason]++
	}
	return out
}

// The start-up backup, as main chooses it (chooseStartBackup), with the start each comes after: a restart from
// Settings › Global settings › Restart HOPS makes none, even after an upgrade; after an upgrade the safety backup made
// at this start is the start's backup; any other start makes a start-up backup (was cmd/hops upgrade_backup_test.go
// and startup_backups_test.go's start-up cases).
func TestStartUpBackupChoice(t *testing.T) {
	t.Run("an ordinary start makes a start-up backup", func(t *testing.T) {
		dir := t.TempDir()
		st := runStart(t, dir, "3.2.0")
		backups := store.SharedBackups(st.Store, dir)
		if got := chooseStartBackup(false, backups); got != startBackupMake {
			t.Fatalf("got %v, want a start-up backup", got)
		}
		makeStartBackup(backups)
		if made := backupsMade(t, backups); made[store.BackupStartup] != 1 || len(made) != 1 {
			t.Fatalf("backups %v, want one start-up backup", made)
		}
	})
	t.Run("after an upgrade the safety backup is the start's backup", func(t *testing.T) {
		dir := filepath.Dir(olderData(t, ""))
		st := runStart(t, dir, "3.2.0")
		backups := store.SharedBackups(st.Store, dir)
		if got := chooseStartBackup(false, backups); got != startBackupUpgrade {
			t.Fatalf("got %v, want the safety backup to stand for the start's", got)
		}
		if made := backupsMade(t, backups); made[store.BackupBeforeUpgrade] != 1 || made[store.BackupStartup] != 0 {
			t.Fatalf("backups %v, want only the one safety backup", made)
		}
	})
	// f1 ruling 3: a start whose upgrade uses again the safety backup a stopped earlier try made makes no start-up
	// backup beside it either: one upgrade start, one backup.
	t.Run("after an upgrade that uses a stopped try's safety backup again, that backup is the start's", func(t *testing.T) {
		path := olderData(t, "")
		dir := filepath.Dir(path)
		db, err := sqlitefile.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, existing, err := store.OldSafetyBackup(db, path, upgradeReason("3.2.0")); err != nil || existing {
			t.Fatalf("the stopped try's safety backup: existing %v, %v", existing, err)
		}
		_ = db.Close()
		before := safetyBackups(t, dir)
		st := runStart(t, dir, "3.2.0")
		if after := safetyBackups(t, dir); len(after) != len(before) {
			t.Fatalf("safety backups %v, then %v: the stopped try's wasn't used again", before, after)
		}
		backups := store.SharedBackups(st.Store, dir)
		if got := chooseStartBackup(false, backups); got != startBackupUpgrade {
			t.Fatalf("got %v, want the safety backup used again to stand for the start's", got)
		}
	})
	t.Run("Restart HOPS makes none, even after an upgrade", func(t *testing.T) {
		for _, older := range []bool{false, true} {
			dir := t.TempDir()
			if older {
				dir = filepath.Dir(olderData(t, ""))
			}
			st := runStart(t, dir, "3.2.0")
			if got := chooseStartBackup(true, store.SharedBackups(st.Store, dir)); got != startBackupNone {
				t.Fatalf("older %v: got %v, want no backup", older, got)
			}
		}
	})
}

// Until the settings are read, the start's backups delete nothing (the backup service's clean-ups wait; the router
// sets Number of backups kept and ends the wait once the settings are open): an install that keeps more backups than
// HOPS's built-in number loses none at an upgrade or a start (was startup_backups_test.go's
// TestStartup_NoCleanupBeforeTheSettingsAreRead).
func TestStartUpBackupsDeleteNothingBeforeTheSettingsAreRead(t *testing.T) {
	dir := t.TempDir()
	st := runStart(t, dir, "3.2.0")
	backups := store.SharedBackups(st.Store, dir)
	backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 1} }) // as if the number kept were 1
	for range 3 {
		makeStartBackup(backups)
	}
	if made := backupsMade(t, backups); made[store.BackupStartup] != 3 {
		t.Fatalf("backups %v: a clean-up ran before the settings were read", made)
	}
}
