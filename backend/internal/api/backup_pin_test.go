package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 187, on the backups table: a pin request with no "pinned" is refused saying what to send, and a backup name
// no backup has is "no longer there" (404). (Pin and unpin themselves: TestBackupsTablesCreatePinDelete.)
func TestPinAndUnpinABackup(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	name, _ := made["name"].(string)
	if code, resp := send(t, h, http.MethodPatch, "/api/backups/"+name, map[string]any{}, session, csrf); code != http.StatusBadRequest ||
		!strings.Contains(fmt_(resp["error"]), `{"pinned": true}`) {
		t.Fatalf("no pinned: %d %v", code, resp)
	}
	if code, _ := send(t, h, http.MethodPatch, "/api/backups/hops-backup-2099-01-01_00-00-00Z_manual.db.gz", map[string]any{"pinned": true},
		session, csrf); code != http.StatusNotFound {
		t.Fatalf("missing backup: %d", code)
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

// The list says how many backups Clean up now would delete, so the button shows only then (Task 187), on the
// backups table: none while every backup is within the number, the count once some aren't.
func TestListSaysWhatCleanUpNowWouldDelete(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session := loginTestUser(t, h)
	if n, ok := backupsListed(t, h, session)["cleanupDeletes"].(float64); !ok || n != 0 {
		t.Fatalf("nothing to delete: %v", backupsListed(t, h, session)["cleanupDeletes"])
	}
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 100} })
	for range 3 {
		if _, err := r.backups.Make(t.Context(), store.BackupBeforeSave, ""); err != nil {
			t.Fatal(err)
		}
	}
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 1} })
	if n, _ := backupsListed(t, h, session)["cleanupDeletes"].(float64); n != 2 {
		t.Fatalf("over the number: %v, want 2", backupsListed(t, h, session)["cleanupDeletes"])
	}
}
