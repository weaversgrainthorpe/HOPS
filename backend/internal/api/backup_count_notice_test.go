package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Number of backups kept (Task 172 §5): a saved number HOPS can't use.

func noticeByID(ns []notice, id string) *notice {
	for _, n := range ns {
		if n.ID == id {
			n := n
			return &n
		}
	}
	return nil
}

// §5: a saved number HOPS can't use (outside the range this HOPS allows): HOPS uses 100, says so as a notice
// and on Settings › Backups.
func TestBackupCountUnreadable_SaidAsANoticeAndOnTheBackupsPage(t *testing.T) {
	r, h, _ := tablesInstallRows(t, "v2_basic.v31.json", nil, map[string]string{rawSettingPrefix + "backup_count": "2"})
	n := noticeByID(r.backupNotices(true), "backup-count-unreadable")
	// Review 3.6c list r7, R7-5: the same words as any other setting HOPS can't use (settings_unusable_notice.go).
	if want := `HOPS can't use the saved value of "Number of backups kept", so it uses its default, 100. Open Settings › ` +
		`Global settings › Backups, choose a number and click Save.`; n == nil || !n.Sticky || n.Text != want {
		t.Fatalf("the unreadable notice: %+v\nwant text %q", n, want)
	}
	t.Logf("NOTICE Number of backups kept can't be used: %s", n.Text)
	session, _ := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups", nil, session, ""))
	// Review 3.6c list r8 leftovers (round 9, item 1; tenet 12): the page says the same fact in the notice's own words,
	// sent from the one place that writes them, never its own copy.
	const fact = `HOPS can't use the saved value of "Number of backups kept", so it uses its default, 100.`
	if !strings.HasPrefix(n.Text, fact+" ") ||
		// Review 3.6c list r10, R10-9 (tenet 12: one fact, one field): unusable alone, on this path too.
		!strings.Contains(w.Body.String(), `"retention":{"count":100,"unusable":"HOPS can't use the saved value of \"Number of backups kept\", so it uses its default, 100."}`) ||
		strings.Contains(w.Body.String(), `"unreadable"`) {
		t.Fatalf("the Backups page is told: %s", w.Body.String())
	}
}

// Round 9, item 1, on the backups table: the list's retention carries the notice's own words when the number can't
// be used, and nothing when it can.
func TestBackupsTablesUnusableNumberIsSaidInTheNoticesWords(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session := loginTestUser(t, h)
	ret, _ := backupsListed(t, h, session)["retention"].(map[string]any)
	if ret == nil || ret["unusable"] != nil || ret["unreadable"] != nil {
		t.Fatalf("a usable number: %v", ret)
	}
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 100, Unusable: true} })
	ret, _ = backupsListed(t, h, session)["retention"].(map[string]any)
	if want := `HOPS can't use the saved value of "Number of backups kept", so it uses its default, 100.`; ret == nil ||
		ret["unusable"] != want || ret["unreadable"] != nil { // review 3.6c list r9, R9-11: one fact, one field (unusable)
		t.Fatalf("an unusable number: %v", ret)
	}
}
