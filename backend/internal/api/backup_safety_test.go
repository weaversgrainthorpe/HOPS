package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Backups never fail silently, on the backups table: a failed automatic backup is a visible admin notice until a
// backup works, a name that isn't a backup's is refused on every action, and a restore without a usable new admin
// password is refused saying why. (The safety backup before a restore: TestBackupsTablesRestoreIsRefusedWhenTheSafetyBackupFails;
// a clean-up that can't delete: TestBackupsTablesCleanupFailureIsSaid; the backup before a change: TestTablesPictureWritesSayNoBackup.)

// restoreBody is a restore's request: the new admin password (Task 187).
var restoreBody = map[string]interface{}{"password": "restored-pass"}

// backupFailedNotice is the signed-in admin's notice of a backup that failed, or nil.
func backupFailedNotice(t *testing.T, h http.Handler, session string) map[string]any {
	t.Helper()
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	list, _ := body["notices"].([]any)
	for _, raw := range list {
		if n, ok := raw.(map[string]any); ok && strings.HasPrefix(fmt.Sprint(n["id"]), "backup-backup-failed") {
			return n
		}
	}
	return nil
}

// A backup at start that failed is a sticky warning for the admin, with its reason in plain words and its time; a
// visitor never sees it, it can't be dismissed, and it goes once a backup works.
func TestStartupBackupFailureNotice(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	r.backups.SetHooks(store.BackupHooks{Create: func(reason string) error {
		if reason == store.BackupStartup {
			return fmt.Errorf("simulated disk full: %w", syscall.ENOSPC)
		}
		return nil
	}})
	if _, err := r.backups.Make(t.Context(), store.BackupStartup, ""); err == nil {
		t.Fatal("the start-up backup didn't fail")
	}
	n := backupFailedNotice(t, h, session)
	if n == nil {
		t.Fatal("no notice for the failed start-up backup")
	}
	text := fmt.Sprint(n["text"])
	if !strings.Contains(text, "when HOPS started") || !strings.Contains(text, "the disk is full") || strings.Contains(text, "simulated") ||
		n["level"] != "warning" || n["sticky"] != true {
		t.Fatalf("the notice lacks what, why or its level: %v", n)
	}
	// Never shown to a visitor (GET /api/config is public).
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if strings.Contains(w.Body.String(), "when HOPS started") {
		t.Fatal("the backup notice reached a visitor")
	}
	// It can't be dismissed (it stays until a backup works)…
	if code, _ := send(t, h, http.MethodPost, "/api/notices/"+fmt.Sprint(n["id"])+"/dismiss", nil, session, csrf); code == http.StatusOK {
		t.Fatal("a backup-failure notice was dismissed")
	}
	if backupFailedNotice(t, h, session) == nil {
		t.Fatal("the notice went without a backup that worked")
	}
	// …and goes once one does.
	r.backups.SetHooks(store.BackupHooks{})
	if code, b := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, b)
	}
	if n := backupFailedNotice(t, h, session); n != nil {
		t.Fatalf("the notice stayed after a backup that worked: %v", n)
	}
}

// A name that isn't a backup's (another file, a path) is refused on restore, pin and delete; one shaped like a
// backup's that no backup has is "no longer there".
func TestBackupNamesValidatedOnRestoreAndDelete(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, b := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, b)
	}
	for _, p := range []string{
		"/api/backups/hops.db",
		"/api/backups/..%2Fhops.db",
		"/api/backups/hops-backup-x%2F..%2F..%2Fhops.db",
		"/api/backups/hops-backup-..%5C..%5Cx.db",
		"/api/backups/.hops-backup-x.db",
	} {
		for _, m := range []string{http.MethodPost, http.MethodPatch, http.MethodDelete} {
			var body any = restoreBody
			if m == http.MethodPatch {
				body = map[string]bool{"pinned": true}
			}
			code, resp := send(t, h, m, p, body, session, csrf)
			if code != http.StatusBadRequest && code != http.StatusNotFound && code != http.StatusMovedPermanently {
				t.Errorf("%s %s: %d %v", m, p, code, resp)
			}
		}
	}
	if code, _ := send(t, h, http.MethodPost, "/api/backups/hops-backup-2099-01-01_00-00-00Z_manual.db.gz", restoreBody, session, csrf); code != http.StatusNotFound {
		t.Errorf("missing backup: %d", code)
	}
}

// A restore without a usable new admin password is refused, saying why, and nothing is staged (Task 187).
func TestRestoreNeedsANewPassword(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	name, _ := made["name"].(string)
	for _, body := range []any{nil, map[string]any{"password": "short"}, map[string]any{"password": strings.Repeat("😀", 19)}} {
		code, resp := send(t, h, http.MethodPost, "/api/backups/"+name, body, session, csrf)
		// The owner's words for the rule (2026-11-28): the 72 is bytes, so fewer fit with accents or emoji.
		if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(resp["error"]), "new admin password of 8 to 72 characters (fewer if it has accents or emoji)") {
			t.Errorf("body %v: %d %v; want 400 naming the new admin password", body, code, resp)
		}
		if r.backups.PendingRestore() {
			t.Fatalf("body %v: a restore was staged", body)
		}
	}
}

// With no backups open (a start that couldn't use its data), Settings › Backups is told so in plain words (503),
// never a bare "Internal server error"; Check database says its own.
func TestNoBackupsOpenIsSaid(t *testing.T) {
	r, h, _ := setupOldHarnessForB5eInDir(t, t.TempDir())
	if r.backups != nil {
		t.Fatal("setup: this router has backups open")
	}
	c := newClient(t, h)
	for _, p := range []string{"/api/backups", "/api/backups/hops-backup-2099-01-01_00-00-00Z_manual.db.gz"} {
		if code, resp := c.do(http.MethodGet, p, nil); code != http.StatusServiceUnavailable || resp["error"] != noBackupsText {
			t.Errorf("GET %s: %d %v", p, code, resp)
		}
	}
	if code, resp := c.do(http.MethodGet, "/api/backups/check", nil); code != http.StatusServiceUnavailable ||
		!strings.HasPrefix(fmt.Sprint(resp["error"]), "HOPS has no database to check.") {
		t.Errorf("GET check: %d %v", code, resp)
	}
}
