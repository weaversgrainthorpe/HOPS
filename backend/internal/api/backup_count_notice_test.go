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

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Task 172 §3.4 and §5: the move from 3.0/3.1's three backup settings to one number.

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

func TestBackupCountMove_NoticeSaysWhatGoesAndTheFirstCleanupWaits(t *testing.T) {
	r, h := oldInstall(t, map[string]string{"backup.keep_count": "10", "backup.keep_days": "30", "backup.max_count": "5"}, 8)
	if got := r.settings.GetInt(settings.KeyBackupCount); got != 5 {
		t.Fatalf("a changed \"Never keep more than\" is kept: %d", got)
	}
	wait := r.backupManager.CleanupWait()
	if d := time.Until(wait); d < 23*time.Hour || d > 25*time.Hour {
		t.Fatalf("the first automatic clean-up waits a day after the move: %v", wait)
	}
	// The Backups page is told the clean-ups wait, and until when (review #7).
	if got := r.backupManager.Retention().CleanupWaitUntil; got != wait.UTC().Format(time.RFC3339) || !strings.HasSuffix(got, "Z") {
		t.Fatalf("retention's cleanupWaitUntil = %q, want %s", got, wait.UTC().Format(time.RFC3339))
	}
	n := noticeByID(r.backupNotices(true), noticeBackupCountMoved)
	if n == nil || n.Sticky || n.Level != "warning" ||
		!strings.Contains(n.Text, "Backups: HOPS now keeps one number, Number of backups kept (5)") ||
		!strings.Contains(n.Text, "Change it in Settings › Global settings › Backups.") ||
		!strings.Contains(n.Text, "the first clean-up will delete your 3 oldest automatic backups; each backup HOPS makes before then adds one more.") ||
		// Review F18: pinning is the direct way to keep them.
		!strings.Contains(n.Text, "to keep them, pin them in Settings › Backups, raise Number of backups kept, or download them there first.") ||
		n.At == "" || !strings.Contains(n.Text, n.AtText) || n.Link == nil || n.Link.Href != "/settings/global#backups" {
		t.Fatalf("the move notice: %+v", n)
	}
	if n := noticeByID(r.backupNotices(false), noticeBackupCountMoved); n != nil {
		t.Fatal("only a signed-in admin sees it")
	}
	// Nothing goes before the wait is over.
	if err := r.backupManager.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.backupManager.ListBackups(); len(list) != 8 {
		t.Fatalf("the first clean-up must wait: %d backups", len(list))
	}
	// Raising the number before then keeps them: the notice says so at once.
	if err := r.settings.Set(settings.KeyBackupCount, "50"); err != nil {
		t.Fatal(err)
	}
	if n := noticeByID(r.backupNotices(true), noticeBackupCountMoved); n == nil || strings.Contains(n.Text, "will delete") {
		t.Fatalf("with 50, nothing will go: %+v", n)
	}
	// Dismissible, and gone once dismissed.
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/notices/"+noticeBackupCountMoved+"/dismiss", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body.String())
	}
	if n := noticeByID(r.backupNotices(true), noticeBackupCountMoved); n != nil {
		t.Fatalf("dismissed: %+v", n)
	}
}

func TestBackupCountMove_OldDefaultsLoseNothing(t *testing.T) {
	r, _ := oldInstall(t, map[string]string{"backup.keep_count": "10", "backup.keep_days": "0", "backup.max_count": "100"}, 10)
	if got := r.settings.GetInt(settings.KeyBackupCount); got != 100 {
		t.Fatalf("the old defaults become 100: %d", got)
	}
	n := noticeByID(r.backupNotices(true), noticeBackupCountMoved)
	if n == nil || strings.Contains(n.Text, "will delete") || strings.Contains(n.Text, "couldn't read") {
		t.Fatalf("on the old defaults nothing goes: %+v", n)
	}
}

func TestBackupCountMove_UnreadableOldValueUses100AndSaysSo(t *testing.T) {
	r, _ := oldInstall(t, map[string]string{"backup.keep_count": "10", "backup.max_count": "lots"}, 2)
	n := noticeByID(r.backupNotices(true), noticeBackupCountMoved)
	if r.settings.GetInt(settings.KeyBackupCount) != 100 || n == nil ||
		!strings.Contains(n.Text, "HOPS couldn't read your old \"Never keep more than\", so it uses 100.") {
		t.Fatalf("an unreadable old value: %d %+v", r.settings.GetInt(settings.KeyBackupCount), n)
	}
}

func TestBackupCountMove_NewInstallHasNoNoticeAndNoWait(t *testing.T) {
	r, _ := oldInstall(t, nil, 0)
	if n := noticeByID(r.backupNotices(true), noticeBackupCountMoved); n != nil {
		t.Fatalf("a new install has no move notice: %+v", n)
	}
	if !r.backupManager.CleanupWait().IsZero() || r.backupManager.Retention().CleanupWaitUntil != "" {
		t.Fatal("a new install's clean-ups don't wait")
	}
}

// §5: a saved number that can't be read: HOPS uses 100, says so as a notice and on Settings › Backups.
func TestBackupCountUnreadable_SaidAsANoticeAndOnTheBackupsPage(t *testing.T) {
	r, h := oldInstall(t, map[string]string{settings.KeyBackupCount: "lots"}, 0)
	n := noticeByID(r.backupNotices(true), "backup-count-unreadable")
	if n == nil || !n.Sticky || !strings.HasPrefix(n.Text, "Couldn't read Number of backups kept, so HOPS uses 100.") {
		t.Fatalf("the unreadable notice: %+v", n)
	}
	if p := r.backupManager.Retention(); p.Count != database.DefaultKeptBackups || !p.Unreadable {
		t.Fatalf("retention: %+v", p)
	}
	session, _ := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups", nil, session, ""))
	if !strings.Contains(w.Body.String(), `"retention":{"count":100,"unreadable":true}`) {
		t.Fatalf("the Backups page is told: %s", w.Body.String())
	}
}
