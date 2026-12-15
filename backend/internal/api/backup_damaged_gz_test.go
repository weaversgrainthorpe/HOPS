package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 187 review F4, on the backups table: a compressed backup whose bytes are damaged, not yet marked by Check
// database, is refused on Restore and on Download as damaged (never a generic "see the logs"), is never staged, and
// is marked damaged in the list.
func TestDamagedCompressedBackupSaysSoOnRestoreAndDownload(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, made := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	name, _ := made["name"].(string)
	if code != http.StatusOK || name == "" {
		t.Fatalf("create: %d %v", code, made)
	}
	p := filepath.Join(r.config.DataDir, "backups", name)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw[:len(raw)/2], 0o600); err != nil { // cut short
		t.Fatal(err)
	}
	code, resp := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password"}, session, csrf)
	if want := "This backup is damaged and can't be restored, so nothing was restored. It is marked in the list on " +
		"Settings › Backups; delete it there."; code != http.StatusUnprocessableEntity || fmt.Sprint(resp["error"]) != want {
		t.Fatalf("restore: %d %v; want 422 %q", code, resp, want)
	}
	if r.backups.PendingRestore() {
		t.Fatal("a damaged backup was staged")
	}
	code, resp = send(t, h, http.MethodGet, "/api/backups/"+name, nil, session, csrf)
	if code != http.StatusUnprocessableEntity || !strings.HasPrefix(fmt.Sprint(resp["error"]), "This backup is damaged and can't be downloaded.") {
		t.Fatalf("download: %d %v; want 422 saying it is damaged", code, resp)
	}
	for _, b := range backupRows(backupsListed(t, h, session)) {
		if b["name"] == name {
			if b["damaged"] != true {
				t.Fatalf("not marked damaged in the list: %v", b)
			}
			return
		}
	}
	t.Fatalf("%s isn't listed", name)
}
