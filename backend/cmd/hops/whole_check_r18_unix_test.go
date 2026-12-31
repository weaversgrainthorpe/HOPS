//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// R18-2: a start that dealt with a waiting restore and was then refused. HOPS's log says what became of the restore; and when
// it was put in place, the page never says that the data is as it was.
func TestARefusedStartAfterARestoreSaysSo(t *testing.T) {
	const boxSays, leadSays = "HOPS has not changed its database, so nothing has changed since it stopped.", "HOPS didn't change your data"
	for _, c := range []struct {
		name            string
		backup, current string // the HOPS that last used the backup's data, and today's
		harm            func(t *testing.T, waiting string)
		log             string
		unchanged       bool
	}{
		{"put in place", "3.1.9", "3.2.0", func(*testing.T, string) {}, `msg="applied the staged restore"`, false},
		{"not put in place", "3.2.0", "3.1.9", func(t *testing.T, waiting string) {
			if err := os.WriteFile(waiting, []byte("not a database"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, `msg="the staged restore could not be applied; running on the current data"`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			port := freePort(t)
			dir := installed320(t, port)
			if err := safemode.RememberAddr(dir, port, settings.ListenLocal); err != nil {
				t.Fatal(err)
			}
			stageBackupOf(t, dir, c.backup, c.current)
			c.harm(t, restoreswap.PendingRestorePath(store.LiveDBPath(dir)))
			// The safety backup can't be made: something that isn't a folder is where the backups go.
			backups := filepath.Join(dir, store.BackupsFolder)
			if err := os.Rename(backups, backups+"-moved"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(backups, []byte("not a folder"), 0o600); err != nil {
				t.Fatal(err)
			}
			log := refusedStartServed(t, dir, port, func(address string) {
				page := signedInPage(t, address)
				if !strings.Contains(page, "that backup couldn't be made") || !strings.Contains(page, "Nothing was deleted.") {
					t.Fatalf("not the refusal meant:\n%s", page)
				}
				for _, says := range []string{boxSays, leadSays} {
					if strings.Contains(page, says) != c.unchanged {
						t.Errorf("the page says %q: %v, want %v", says, !c.unchanged, c.unchanged)
					}
				}
			})
			if n := strings.Count(log, c.log); n != 1 {
				t.Errorf("%d lines of the log have %s, want 1:\n%s", n, c.log, log)
			}
			if strings.Contains(refusalLine(t, log), leadSays) != c.unchanged {
				t.Errorf("the log on the data:\n%s", log)
			}
		})
	}
}

// stageBackupOf stages the restore of a backup of dir's data as backup last used it, and leaves today's as last used by current.
// The restored data's password is "admin", which signedInPage signs in with.
func stageBackupOf(t *testing.T, dir, backup, current string) {
	t.Helper()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	usedBy := func(release string) {
		if _, err := db.Exec(`UPDATE data_facts SET last_run_version = ?`, release); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	usedBy(backup)
	made, err := s.Make(context.Background(), store.BackupByYou, "")
	if err != nil {
		t.Fatal(err)
	}
	usedBy(current)
	if _, err := s.StageRestore(context.Background(), made.Backup.FileName, string(hash)); err != nil {
		t.Fatal(err)
	}
}
