package api

import (
	"net/http"
	"strings"
	"testing"
)

// Task 187: PATCH /api/backups/{name} {"pinned": bool} pins or unpins a backup,
// and the list says which are pinned.
func TestPinAndUnpinABackup(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	_, _, name := backupsOf(t, c) // a manual backup: it starts pinned
	pinnedOf := func() interface{} {
		_, resp := c.do("GET", "/api/backups", nil)
		for _, b := range resp["backups"].([]interface{}) {
			m := b.(map[string]interface{})
			if m["name"] == name {
				if m["kind"] != "manual" {
					t.Errorf("kind = %v, want manual", m["kind"])
				}
				return m["pinned"]
			}
		}
		t.Fatalf("%s isn't listed", name)
		return nil
	}
	if p := pinnedOf(); p != true {
		t.Fatalf("a backup you made starts pinned: %v", p)
	}
	if code, resp := c.do("PATCH", "/api/backups/"+name, map[string]bool{"pinned": false}); code != 200 {
		t.Fatalf("unpin: %d %v", code, resp)
	}
	if p := pinnedOf(); p != false {
		t.Fatalf("after unpinning: %v", p)
	}
	if code, resp := c.do("PATCH", "/api/backups/"+name, map[string]bool{"pinned": true}); code != 200 {
		t.Fatalf("pin: %d %v", code, resp)
	}
	if p := pinnedOf(); p != true {
		t.Fatalf("after pinning: %v", p)
	}
	// A body without "pinned" is refused, saying why; a missing backup is a 404.
	if code, resp := c.do("PATCH", "/api/backups/"+name, map[string]string{}); code != http.StatusBadRequest || !strings.Contains(resp["error"].(string), "pin") {
		t.Fatalf("no pinned: %d %v", code, resp)
	}
	if code, _ := c.do("PATCH", "/api/backups/hops-backup-2099-01-01_00-00-00Z_manual.db", map[string]bool{"pinned": true}); code != http.StatusNotFound {
		t.Fatalf("missing backup: %d", code)
	}
}
