package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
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

// Review 2 (R2-2, R2-3): the refusal says "damaged and can't be restored" (or
// downloaded) once, and says it is marked only when it was.
func TestDamagedRefusalWords(t *testing.T) {
	marked := &database.DamagedBackupError{Marked: true, Err: errors.New("x")}
	if got := damagedRefusal("restored", marked); got != "This backup is damaged and can't be restored, so nothing was restored. It is marked in the list on Settings › Backups; delete it there." {
		t.Errorf("restore, marked: %q", got)
	}
	unmarked := &database.DamagedBackupError{MarkErr: syscall.ENOSPC, Err: errors.New("x")}
	if got := damagedRefusal("downloaded", unmarked); got != "This backup is damaged and can't be downloaded. HOPS couldn't mark it in the list (the disk is full); delete it on Settings › Backups." {
		t.Errorf("download, not marked: %q", got)
	}
}
