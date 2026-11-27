package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 187 review F4: a compressed backup whose bytes are damaged, not yet
// marked by Check database, is refused on Restore and on Download as damaged
// (never a generic "see the logs"), and is marked damaged in the list.
func TestDamagedCompressedBackupSaysSoOnRestoreAndDownload(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	dir, bm, name := backupsOf(t, c)
	p := filepath.Join(dir, name)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw[:len(raw)/2], 0o600); err != nil { // cut short
		t.Fatal(err)
	}
	code, resp := c.do("POST", "/api/backups/"+name, map[string]string{"password": "a-new-password"})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(resp["error"]), "damaged") {
		t.Fatalf("restore: %d %v; want 422 saying it is damaged", code, resp)
	}
	if bm.PendingRestore() {
		t.Fatal("a damaged backup was staged")
	}
	code, resp = c.do("GET", "/api/backups/"+name, nil)
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(resp["error"]), "damaged") {
		t.Fatalf("download: %d %v; want 422 saying it is damaged", code, resp)
	}
	_, list := c.do("GET", "/api/backups", nil)
	for _, b := range list["backups"].([]interface{}) {
		m := b.(map[string]interface{})
		if m["name"] == name {
			if m["damaged"] != true {
				t.Fatalf("not marked damaged in the list: %v", m)
			}
			return
		}
	}
	t.Fatalf("%s isn't listed", name)
}
