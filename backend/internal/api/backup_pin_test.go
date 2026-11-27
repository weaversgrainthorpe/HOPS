package api

import (
	"net/http"
	"strings"
	"testing"
	"time"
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

// Clean up now's preview carries the pictures that go with it (an empty list
// when none do, never missing).
func TestCleanupPreviewSaysWhichPicturesGo(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	backupsOf(t, c)
	code, prev := c.do("GET", "/api/backups/cleanup", nil)
	if code != 200 {
		t.Fatalf("%d %v", code, prev)
	}
	if p, ok := prev["pictures"].([]interface{}); !ok || len(p) != 0 {
		t.Fatalf("pictures: %#v", prev["pictures"])
	}
}

// Every kind of backup has its own words when it fails; a raw reason is never quoted (Task 187).
func TestBackupFailedWordsForEveryKind(t *testing.T) {
	for _, k := range []string{"startup", "pre-config-update", "pre-restore", "pre-factory-reset", "manual", "uploaded", "pre-v3-migration", "pre-3.2-upgrade", "my-reason"} {
		w := backupFailedWhat(k)
		if strings.Contains(w, `"`) || strings.Contains(w, k) && k != "manual" {
			t.Errorf("%s: %q quotes the raw reason", k, w)
		}
		if !strings.Contains(w, "failed") {
			t.Errorf("%s: %q", k, w)
		}
	}
}

// The list says how many backups Clean up now would delete, so the button shows only then (Task 187).
func TestListSaysWhatCleanUpNowWouldDelete(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	dir, _, _ := backupsOf(t, c)
	_, list := c.do("GET", "/api/backups", nil)
	if list["cleanupDeletes"] != float64(0) {
		t.Fatalf("nothing to delete: %v", list["cleanupDeletes"])
	}
	if code, r := c.do("PUT", "/api/settings/backup.count", map[string]string{"value": "3"}); code != 200 {
		t.Fatalf("backup.count: %d %v", code, r)
	}
	writeStartupBackups(t, dir, 5, time.Hour)
	_, list = c.do("GET", "/api/backups", nil)
	if n, _ := list["cleanupDeletes"].(float64); n < 2 {
		t.Fatalf("over the number: %v", list["cleanupDeletes"])
	}
}
