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

// A backup's download and its way back, on the backups table. (Download, Add a backup from a file and their
// refusals: TestBackupsTablesDownloadAndAddFromAFile; the daily clean-up: TestBackupsTablesDailyCleanup; a staged
// restore and its Cancel: TestBackupsTablesRestoreIsStagedAndCanBeCancelled; an interrupted restore's notice:
// notices_tables_test.go.)

// downloadedThenDeleted is a new backup's downloaded archive, the backup itself then deleted, so the archive can be
// added back as a backup HOPS doesn't already have.
func downloadedThenDeleted(t *testing.T, h http.Handler, session, csrf string) []byte {
	t.Helper()
	code, made := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	name, _ := made["name"].(string)
	if code != http.StatusOK || name == "" {
		t.Fatalf("create: %d %v", code, made)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/"+name, nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("download: %d %s", w.Code, w.Body.String())
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/"+name, nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, b)
	}
	return w.Body.Bytes()
}

// A GET /api/config carrying admin notices is never cached (and varies with the sign-in); one with none may be.
func TestConfigWithAdminNoticesNotCached(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	// The install's own notices (its upgrade note) dismissed first, so the admin has none.
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	list, _ := body["notices"].([]any)
	for _, raw := range list {
		n, _ := raw.(map[string]any)
		if code, b := send(t, h, http.MethodPost, "/api/notices/"+fmt.Sprint(n["id"])+"/dismiss", nil, session, csrf); code != http.StatusOK {
			t.Fatalf("dismiss %v: %d %v", n["id"], code, b)
		}
	}
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/config", nil, session, ""))
		return w
	}
	if w := get(); w.Header().Get("Cache-Control") == "private, no-store" {
		t.Fatalf("no-store without admin notices (the offline copy would be lost for nothing): %s", w.Body.String())
	}
	r.backups.SetHooks(store.BackupHooks{Create: func(string) error { return fmt.Errorf("simulated disk full: %w", syscall.ENOSPC) }})
	if _, err := r.backups.Make(t.Context(), store.BackupStartup, ""); err == nil {
		t.Fatal("the start-up backup didn't fail")
	}
	if w := get(); w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Header().Get("Vary"), "Cookie") {
		t.Fatalf("admin notices cacheable: %q / %q", w.Header().Get("Cache-Control"), w.Header().Get("Vary"))
	}
}
