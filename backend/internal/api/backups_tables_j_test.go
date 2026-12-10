package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6e-h J4 and the shortened wordings (owner, 2026-12-10): a leftover backup file's Delete and a backup's
// Download that fail say one lead ("Couldn't delete the file: …", "Couldn't download the backup: …"), never two
// stacked, with why and the row's button, never "try again".
func TestBackupsTablesLeftoverAndDownloadFailuresSayOneLead(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	const check = "Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)"

	const stray = "hops-backup-2026-11-20_10-00-00Z-by-you.db.gz"
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "backups", stray), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.backups.SetHooks(store.BackupHooks{Remove: func(string) error { return &fs.PathError{Op: "remove", Path: stray, Err: syscall.EACCES} }})
	code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "backup-file", "name": stray}, session, csrf)
	r.backups.SetHooks(store.BackupHooks{})
	if want := "Couldn't delete the file: HOPS wasn't allowed to delete it, so the file is still there. " + check +
		", then click the bin button (Delete) on its row again."; code != http.StatusInternalServerError || b["error"] != want {
		t.Fatalf("a leftover backup file's refused Delete: %d %q\nwant %q", code, b["error"], want)
	}

	if os.Geteuid() == 0 {
		t.Log("running as root: a file HOPS may not read can't be made")
		return
	}
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name, _ := made["name"].(string)
	if name == "" {
		t.Fatalf("no backup made: %v", made)
	}
	file := filepath.Join(r.config.DataDir, "backups", name)
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/"+name, nil, session, csrf))
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if want := "Couldn't download the backup: HOPS isn't allowed to read its file. " + check +
		", then click the down-arrow button (Download) on its row again."; w.Code != http.StatusInternalServerError || got["error"] != want {
		t.Fatalf("a backup HOPS may not read: %d %q\nwant %q", w.Code, got["error"], want)
	}
}
