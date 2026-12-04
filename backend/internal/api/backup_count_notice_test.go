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

// §5: a saved number HOPS can't use (outside the range this HOPS allows): HOPS uses 100, says so as a notice
// and on Settings › Backups.
func TestBackupCountUnreadable_SaidAsANoticeAndOnTheBackupsPage(t *testing.T) {
	r, h := oldInstall(t, map[string]string{rawSettingPrefix + "backup_count": "2"}, 0)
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
