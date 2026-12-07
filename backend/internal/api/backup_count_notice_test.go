package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Number of backups kept (Task 172 §5): a saved number HOPS can't use, and the start-up hold on the clean-ups.

// oldInstall starts a router on a data folder with n automatic backups and
// an older HOPS's backup settings.
func oldInstall(t *testing.T, rows map[string]string, n int) (*Router, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, "backups", fmt.Sprintf("hops-backup-2026-01-01_00-00-%02d_startup.db", i))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Hour).Add(time.Duration(i) * time.Second)
		os.Chtimes(p, mt, mt)
	}
	r, h, _ := setupTestRouterCore(t, "", nil, rows, dir)
	return r, h
}

func noticeByID(ns []notice, id string) *notice {
	for _, n := range ns {
		if n.ID == id {
			n := n
			return &n
		}
	}
	return nil
}

// §5: a saved number HOPS can't use (outside the range this HOPS allows): HOPS uses 100, says so as a notice
// and on Settings › Backups.
func TestBackupCountUnreadable_SaidAsANoticeAndOnTheBackupsPage(t *testing.T) {
	r, h := oldInstall(t, map[string]string{rawSettingPrefix + "backup_count": "2"}, 0)
	n := noticeByID(r.backupNotices(true), "backup-count-unreadable")
	// Review 3.6c list r7, R7-5: the same words as any other setting HOPS can't use (settings_unusable_notice.go).
	if want := `HOPS can't use the saved value of "Number of backups kept", so it uses its default, 100. Open Settings › ` +
		`Global settings › Backups, choose a number and click Save.`; n == nil || !n.Sticky || n.Text != want {
		t.Fatalf("the unreadable notice: %+v\nwant text %q", n, want)
	}
	t.Logf("NOTICE Number of backups kept can't be used: %s", n.Text)
	if p := r.backupManager.Retention(); p.Count != database.DefaultKeptBackups || p.Unusable == "" {
		t.Fatalf("retention: %+v", p)
	}
	session, _ := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups", nil, session, ""))
	// Review 3.6c list r8 leftovers (round 9, item 1; tenet 12): the page says the same fact in the notice's own words,
	// sent from the one place that writes them, never its own copy.
	const fact = `HOPS can't use the saved value of "Number of backups kept", so it uses its default, 100.`
	if !strings.HasPrefix(n.Text, fact+" ") ||
		// Review 3.6c list r10, R10-9 (tenet 12: one fact, one field): unusable alone, on this path too.
		!strings.Contains(w.Body.String(), `"retention":{"count":100,"unusable":"HOPS can't use the saved value of \"Number of backups kept\", so it uses its default, 100."}`) ||
		strings.Contains(w.Body.String(), `"unreadable"`) {
		t.Fatalf("the Backups page is told: %s", w.Body.String())
	}
}

// Round 9, item 1, on the backups table: the list's retention carries the notice's own words when the number can't
// be used, and nothing when it can.
func TestBackupsTablesUnusableNumberIsSaidInTheNoticesWords(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session := loginTestUser(t, h)
	ret, _ := backupsListed(t, h, session)["retention"].(map[string]any)
	if ret == nil || ret["unusable"] != nil || ret["unreadable"] != nil {
		t.Fatalf("a usable number: %v", ret)
	}
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 100, Unusable: true} })
	ret, _ = backupsListed(t, h, session)["retention"].(map[string]any)
	if want := `HOPS can't use the saved value of "Number of backups kept", so it uses its default, 100.`; ret == nil ||
		ret["unusable"] != want || ret["unreadable"] != nil { // review 3.6c list r9, R9-11: one fact, one field (unusable)
		t.Fatalf("an unusable number: %v", ret)
	}
}

// A normal start lets the automatic clean-ups go: start-up holds them until the settings are read
// (cmd/hops openBackupManager), and the router releases that hold. On a new install nothing waits, and
// Settings › Backups says nothing about a wait.
func TestBackupCleanups_ANewInstallDoesNotWait(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	// As cmd/hops does before its first backups: every clean-up held.
	cfg := &config.Config{DataDir: dir}
	held := database.SharedBackupManager(cfg.DBPath())
	held.SetCleanupWait(time.Now().AddDate(100, 0, 0))
	if held.CleanupWait().IsZero() {
		t.Fatal("the test's own hold didn't take")
	}
	r, _, _ := setupTestRouterCore(t, "", nil, nil, dir)
	if r.backupManager != held {
		t.Fatal("the router's backup manager isn't start-up's")
	}
	if w := r.backupManager.CleanupWait(); !w.IsZero() {
		t.Fatalf("the clean-ups still wait until %s after a normal start", w)
	}
	if p := r.backupManager.Retention(); p.CleanupWaitUntil != "" {
		t.Fatalf("Settings › Backups is told of a wait: %+v", p)
	}
}
