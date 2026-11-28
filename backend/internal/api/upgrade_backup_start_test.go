package api

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 199, review 1, I1: when the upgrade's safety backup failed, the start changes no data: the one-time
// copy of outside pictures doesn't run (its marker stays as it was), and the upgrade's notice says so. The
// first start whose backup is made runs it. I2: every notice then has its own id.
func TestUpgradeBackupFailed_NoOutsidePassUntilABackupIsMade(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	_, _, db := setupTestRouterInDir(t, dir)
	seed(t, db)
	gone := site.url("/gone.png")
	putBackOutside(t, db, gone)
	// Data from before the pass (an upgrade).
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", database.OutsidePicturesMarker); err != nil {
		t.Fatal(err)
	}
	bm := database.SharedBackupManager(filepath.Join(dir, "hops.db"))
	bm.SetFailureHooks(database.FailureHooks{Create: func(string) error { return errors.New("no space left on device") }})
	t.Cleanup(func() { bm.SetFailureHooks(database.FailureHooks{}) })
	const reason = "pre-upgrade-to-3.2.1"
	if _, err := bm.CreateBackupWithDB(db, reason); err == nil {
		t.Fatal("the backup was made")
	}
	// The start-up backup fails in the same second (the same full disk).
	if _, err := bm.CreateBackupWithDB(db, "startup"); err == nil {
		t.Fatal("the start-up backup was made")
	}
	hits := site.hits.Load()
	_, h := restartRouterInDir(t, db, dir)
	if site.hits.Load() != hits {
		t.Error("the pass fetched without the upgrade's backup")
	}
	if v := firstDash(storedDoc(t, db))["background"].(configdoc.Obj)["value"]; v != gone {
		t.Errorf("the pass changed the data without the upgrade's backup: %v", v)
	}
	if s, _ := outsidePassState(db); s != "" {
		t.Errorf("marker %q, want untouched", s)
	}
	c := newClient(t, h)
	ns := noticesWithPrefix(t, c, noticeBackupPrefix+database.ProblemUpgradeBackupFailed)
	if len(ns) != 1 || !strings.Contains(fmt.Sprint(ns[0]["text"]), "so HOPS didn't copy in or remove pictures from other sites either; it does once a backup is made") {
		t.Fatalf("upgrade notice: %v", ns)
	}
	// I2: every notice id is its own (the page lists them by id).
	_, cfg := c.do("GET", "/api/config", nil)
	seen := map[string]bool{}
	for _, n := range cfg["notices"].([]any) {
		id := fmt.Sprint(n.(map[string]any)["id"])
		if seen[id] {
			t.Errorf("notice id %q twice", id)
		}
		seen[id] = true
	}

	// The next start whose backup is made runs the pass.
	bm.SetFailureHooks(database.FailureHooks{})
	if _, err := bm.CreateBackupWithDB(db, reason); err != nil {
		t.Fatal(err)
	}
	_, h = restartRouterInDir(t, db, dir)
	if _, has := firstDash(storedDoc(t, db))["background"]; has {
		if v := firstDash(storedDoc(t, db))["background"].(configdoc.Obj)["value"]; v == gone {
			t.Error("the pass didn't run once the backup was made")
		}
	}
	if s, _ := outsidePassState(db); s != database.OutsidePicturesDone {
		t.Errorf("marker %q, want done", s)
	}
	if ns := noticesWithPrefix(t, newClient(t, h), noticeBackupPrefix+database.ProblemUpgradeBackupFailed); len(ns) != 0 {
		t.Errorf("upgrade notice after a good backup: %v", ns)
	}
}
