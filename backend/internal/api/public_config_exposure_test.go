package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// viewerConfigKeys is every top-level part a signed-out GET /api/config may carry (store.WireConfig): the
// dashboards a viewer may see and how to draw them. Nothing about settings, backups, discovery or the admin's
// notices.
var viewerConfigKeys = map[string]bool{"format": true, "dashboards": true, "configRevision": true, "signedOutButtons": true,
	"dateStyle": true, "timeZone": true, "partyCycle": true, "signedOutView": true, "allAdminOnly": true, "missing": true}

// Task 5.A4b §3: with a backup made, a sticky admin notice standing (a failed start-up backup) and the admin signed
// in elsewhere, a signed-out GET /api/config carries only the viewer's parts: no notices, no waiting restart
// port, no backup's name, no data folder, no settings or discovery parts. The admin's own read of the same moment
// carries the notice, so the test sees what it hides.
func TestSignedOutConfigCarriesOnlyTheViewersParts(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, made := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("backup: %d %v", code, made)
	}
	r.backups.SetHooks(store.BackupHooks{Create: func(reason string) error {
		if reason == store.BackupStartup {
			return fmt.Errorf("simulated disk full: %w", syscall.ENOSPC)
		}
		return nil
	}})
	if _, err := r.backups.Make(t.Context(), store.BackupStartup, ""); err == nil {
		t.Fatal("the start-up backup didn't fail")
	}
	if backupFailedNotice(t, h, session) == nil {
		t.Fatal("the admin has no notice: the test would pass over nothing")
	}
	list, err := r.backups.List(t.Context())
	if err != nil || len(list.Backups) == 0 {
		t.Fatalf("backups: %v %v", list, err)
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard=", "/api/config/dashboard/d1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &top); err != nil {
			t.Fatal(err)
		}
		var extra []string
		for k := range top {
			if !viewerConfigKeys[k] && !(path == "/api/config/dashboard/d1" && (k == "dashboard" || k == "revision")) {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		if len(extra) > 0 {
			t.Errorf("%s: a signed-out answer carries %v", path, extra)
		}
		body := w.Body.String()
		for _, never := range []string{"when HOPS started", "notices", "restartPortWaiting", r.config.DataDir, "hops-backup-", list.Backups[0].FileName,
			"settings", "discovery", "backups"} {
			if strings.Contains(body, never) {
				t.Errorf("%s: a signed-out answer carries %q", path, never)
			}
		}
	}
}
