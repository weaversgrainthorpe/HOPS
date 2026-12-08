package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Review R24-7 (fix round 26; R2, no dead fields): a clean-up that fails after a backup or a save leaves its technical
// cause in HOPS's log, once; the plain words stay on Settings › Backups. No stored technical words nothing reads.

func TestACleanupThatFailsAfterABackupIsLoggedOnce(t *testing.T) {
	logs := logRecords(t)
	f := newBackupFixture(t)
	ctx := context.Background()
	f.keep = 1
	first := f.make(t, backupStartup)
	f.s.SetHooks(BackupHooks{Remove: func(path string) error {
		if filepath.Base(path) == first.FileName {
			return fmt.Errorf("remove %s: %w", path, os.ErrPermission)
		}
		return os.Remove(path)
	}})
	if _, err := f.s.Make(ctx, backupStartup, ""); err != nil { // the backup is made; its clean-up can't delete the old one
		t.Fatal(err)
	}
	var found []map[string]any
	for _, r := range logs() {
		if r["backup"] == first.FileName && strings.Contains(fmt.Sprint(r["error"]), "permission denied") {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		t.Fatalf("logged %d times, want once: %v", len(found), logs())
	}
	if !strings.Contains(fmt.Sprint(found[0]["why"]), "isn't allowed to change its backups folder") {
		t.Fatalf("%v", found[0])
	}
}

// A clean-up that can't run at all (its plan can't be read) is logged once too, with its cause.
func TestACleanupThatCantRunIsLogged(t *testing.T) {
	logs := logRecords(t)
	f := newBackupFixture(t)
	if _, err := f.db.Exec(`DROP TABLE backups`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Rotate(context.Background()); err == nil {
		t.Fatal("the clean-up ran without its table")
	}
	n := 0
	for _, r := range logs() {
		if strings.Contains(fmt.Sprint(r["msg"]), "clean-up") && strings.Contains(fmt.Sprint(r["error"]), "backups") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("logged %d times, want once: %v", n, logs())
	}
}

// The technical words a clean-up's fact used to keep, which nothing read, are gone.
func TestRotationFactKeepsNoTechnicalWords(t *testing.T) {
	if _, ok := reflect.TypeOf(RotationFact{}).FieldByName("Detail"); ok {
		t.Fatal("RotationFact still has Detail: nothing reads it (its cause is logged when the clean-up fails)")
	}
}

// A notice keeps its technical words only when HOPS reads them later (review R24-7): the restore's own notices,
// raised in the staged file and logged once the restore is in place (logRestored). Every other kind logs its words as
// it is raised, so none is stored (it would travel into every backup, unread).
func TestANoticeKeepsItsTechnicalWordsOnlyWhenTheyAreReadLater(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	for _, c := range []struct {
		kind string
		kept bool
	}{{"restored-unchecked", false}, {"upgrade-not-recorded", false}, {"restore-facts-lost", true}, {"damaged-before-restore", true}} {
		if err := RaiseNotice(ctx, db, NewNotice{Kind: c.kind, At: 1_800_000_000_000, Detail: "disk I/O error"}); err != nil {
			t.Fatal(err)
		}
		var d sql.NullString
		if err := db.QueryRow(`SELECT detail FROM notices WHERE kind = ?`, c.kind).Scan(&d); err != nil {
			t.Fatal(err)
		}
		if d.Valid != c.kept {
			t.Errorf("%s: stored %q, want kept %v", c.kind, d.String, c.kept)
		}
	}
}
