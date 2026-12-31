package api

import (
	"fmt"
	"net/http"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The backup before a save is made before HOPS knows whether the save is accepted, so a notice about one that failed
// never says the save went through: here it was refused (the dashboard had changed), and the notice stays.
func TestABackupNoticeNeverSaysThatTheSaveWentThrough(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	index, _ := store.Index(t.Context(), db)
	d := wireOf(t, h, session, index[0].ID)
	older := d["revision"]
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/"+index[0].ID, saveBody(d, older), session, csrf); code != http.StatusOK {
		t.Fatalf("the save in another tab: %d %v", code, body)
	}
	r.backups.SetHooks(store.BackupHooks{Create: func(string) error { return fmt.Errorf("simulated disk full: %w", syscall.ENOSPC) }})
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/"+index[0].ID, saveBody(d, older), session, csrf); code != http.StatusConflict {
		t.Fatalf("a save of a dashboard changed since: %d %v, want 409", code, body)
	}
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	list, _ := body["notices"].([]any)
	said := ""
	for _, raw := range list {
		n, _ := raw.(map[string]any)
		if text := fmt.Sprint(n["text"]); strings.HasPrefix(text, "The safety backup before a save failed") {
			said = text
		}
	}
	if said == "" {
		t.Fatalf("no notice of the backup that failed: %v", list)
	}
	texts := map[string]string{"failed": said}
	for _, kind := range []string{dbcheck.ProblemBackupFailed, dbcheck.ProblemBackupSkippedBusy, dbcheck.ProblemBackupRefused} {
		texts[kind] = backupProblemWords(store.BackupProblem{Kind: kind, Trigger: store.BackupBeforeSave,
			At: "2026-10-25T09:00:00Z", Reason: "another backup was still being made after 10 seconds"}).Text
	}
	for kind, text := range texts {
		for _, claim := range []string{"was saved", "saved anyway", "went ahead"} {
			if strings.Contains(text, claim) {
				t.Errorf("%s: the notice says a save went through, which nobody checked: %s", kind, text)
			}
		}
	}
}
