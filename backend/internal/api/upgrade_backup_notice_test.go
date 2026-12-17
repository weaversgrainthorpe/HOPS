package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review B, I1: the safety backup before an upgrade couldn't be made, so the start is refused. Settings › Backups
// (which a refused start still opens) lists it, so the page can say what to do; Restart HOPS is refused, so no words
// may point at it; and the notices (GET /api/config) aren't served, so the backup notices carry no copy of it.
func TestUpgradeBackupFailedStartListsItAndRefusesRestart(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	r.backups.SetHooks(store.BackupHooks{BeforeRecord: func() error { return errors.New("disk I/O error") }})
	if _, _, err := r.backups.MakeUnlessCurrent(context.Background(), store.BackupBeforeUpgrade, "3.2.1"); err == nil {
		t.Fatal("the safety backup was made despite the hook")
	}
	r.backups.SetHooks(store.BackupHooks{})
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: "The safety backup couldn't be made"})

	// Its reason in the start-up page's form (review 3.12 W12): the backup's own words would say "then try again"
	// and point at Settings › Logs, which a refused start can't open.
	if p := problemOf(backupsListed(t, h, session), dbcheck.ProblemUpgradeBackupFailed); p == nil ||
		p["reason"] != "HOPS's log has the technical reason (the Installation & Deployment Guide, Logs, says where it is)" {
		t.Fatalf("Settings › Backups doesn't list the failed safety backup with its reason: %v", p)
	}
	code, body := send(t, h, http.MethodPost, "/api/restart", nil, session, csrf)
	if code != http.StatusServiceUnavailable || body["error"] != "migration_failed" {
		t.Fatalf("restart while the start is refused: %d %v", code, body)
	}
	if code, _ := send(t, h, http.MethodGet, "/api/config", nil, session, ""); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/config while the start is refused: %d", code)
	}
	for _, n := range r.backupNotices(true) {
		if strings.HasPrefix(n.ID, noticeBackupPrefix+dbcheck.ProblemUpgradeBackupFailed) {
			t.Errorf("a notice nothing can show: %v", n)
		}
	}
}

func TestBackupRefusedBeforeUpgradeNamesIt(t *testing.T) {
	if got := backupRefusedWhat(store.BackupBeforeUpgrade); got != "The safety backup before the upgrade" {
		t.Errorf("refused: %q", got)
	}
}
