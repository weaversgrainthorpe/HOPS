package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b10: POST /api/config/reset on the tables (store.BackupService.FactoryReset): a pinned safety backup first,
// every dashboard goes and Sample 3.2 and Admin tools 3.2 come back; refused while any dashboard is being edited, the
// refusal naming the dashboard as the tables have it; the Also affected line names it from the tables too.

func TestResetTablesPutsBackTheSample(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	settings := tableCount(t, db, `SELECT count(*) FROM settings`)
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	if code != http.StatusOK || resp["success"] != true || resp["resetWarning"] != nil {
		t.Fatalf("reset: %d %v", code, resp)
	}
	if got := indexNames(t, r); !slices.Equal(got, []string{"Sample 3.2", "Admin tools 3.2"}) {
		t.Fatalf("after the reset: %v", got)
	}
	listed, err := store.ListBackups(t.Context(), db)
	if err != nil || len(listed) == 0 || listed[0].Reason != store.BackupBeforeReset || !listed[0].Pinned {
		t.Fatalf("the safety backup: %+v %v", listed, err)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM settings`); n != settings {
		t.Fatalf("settings rows %d → %d", settings, n)
	}
}

// renameInTables names the dashboard d1 "Lab" in the tables only: the old copy still calls it "Home".
func renameInTables(t *testing.T, r *Router) {
	t.Helper()
	if _, err := r.storeDB.Exec(`UPDATE dashboards SET name = 'Lab' WHERE id = 'd1'`); err != nil {
		t.Fatal(err)
	}
}

func TestResetTablesRefusedWhileEditedNamesTheTablesDashboard(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	renameInTables(t, r)
	editor, csrf := loginTestUserWithCSRF(t, h)
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/d1/edit-lease", map[string]any{"token": ""}, editor, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	c := newClient(t, h)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	if code != http.StatusConflict || resp["editLease"] != true ||
		!strings.HasPrefix(errText(resp), `Nothing was reset: "Lab" is being edited in another browser`) {
		t.Fatalf("reset while edited: %d %v", code, resp)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused reset changed something or made a backup")
	}
}

func TestAlsoAffectedNamesTheTablesDashboard(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	renameInTables(t, r)
	editor, csrf := loginTestUserWithCSRF(t, h)
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/d1/edit-lease", map[string]any{"token": ""}, editor, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	c := newClient(t, h)
	code, resp := c.do(http.MethodGet, "/api/also-affected", nil)
	editing, _ := resp["editing"].([]any)
	if code != http.StatusOK || len(editing) != 1 || editing[0].(map[string]any)["dashboardName"] != "Lab" {
		t.Fatalf("also affected: %d %v", code, resp)
	}
}

// A reset over a damaged database keeps a copy of it aside, then makes new secret keys and signs everyone out, as the
// old code did (USER_GUIDE "HOPS found a problem in its database"), and the answer says so first.
func TestResetTablesOverDamagedRenewsKeysAndSaysSo(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO db_health (id, last_full_check_at, last_full_check, damaged_at, damaged_found_by, damage_detail)
  VALUES (1, 50, 'damaged', 55, 'full-check', 'page 7')
  ON CONFLICT (id) DO UPDATE SET last_full_check = 'damaged', damaged_at = 55, damaged_found_by = 'full-check', damage_detail = 'page 7'`); err != nil {
		t.Fatal(err)
	}
	if countKeysAndSignIns(t, db) == 0 {
		t.Fatal("setup: there must be a sign-in")
	}
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	warn, _ := resp["resetWarning"].(string)
	if code != http.StatusOK || !strings.HasPrefix(warn, "Factory reset done. Everyone was signed out and HOPS made new secret keys, "+
		"because the old database was damaged") {
		t.Fatalf("reset over a damaged database: %d %v", code, resp)
	}
	if n := countKeysAndSignIns(t, db); n != 0 {
		t.Fatalf("keys and sign-ins left: %d", n)
	}
	if got := indexNames(t, r); !slices.Equal(got, []string{"Sample 3.2", "Admin tools 3.2"}) {
		t.Fatalf("after the reset: %v", got)
	}
	// The kept copy is a notice of the data in use (the store's), never only the old manager's.
	stored, err := store.ListNotices(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	var kept bool
	for _, n := range stored {
		kept = kept || (n.Kind == "damaged-copy-kept" && strings.HasPrefix(n.Words, "HOPS kept a copy of the damaged database"))
	}
	if !kept {
		t.Fatalf("no notice of the kept copy: %+v", stored)
	}
	// Review B, M5: the lasting notice says the keys' part too, still after a reload (signed in again).
	words := keptCopyNoticeAfterReload(t, newClient(t, h))
	if !strings.Contains(words, "HOPS then made new secret keys, so the ones in the copy no longer work") ||
		!strings.Contains(words, "get a new one on Settings › HOPS helpers (Manage › Update the helper on that computer's row)") || strings.Contains(words, "don't share it") {
		t.Fatalf("the kept copy's notice after a reload: %q", words)
	}
}

// Review B, M5: when HOPS couldn't make new keys after keeping the damaged copy, the lasting notice (not only the
// reset's answer) says the copy still holds keys that work, what they would let someone do, and not to share it, still
// after a reload.
func TestResetTablesOverDamagedKeysNotRenewedIsSaidInTheNotice(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO db_health (id, last_full_check_at, last_full_check, damaged_at, damaged_found_by, damage_detail)
  VALUES (1, 50, 'damaged', 55, 'full-check', 'page 7')
  ON CONFLICT (id) DO UPDATE SET last_full_check = 'damaged', damaged_at = 55, damaged_found_by = 'full-check', damage_detail = 'page 7'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER no_sign_out BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	// What the keys allow, said the same way in both (w312b): the helper-update key lets anyone with the copy make
	// update commands this HOPS accepts, so download the HOPS helper without signing in.
	const allow = "still holds keys that work, which would let anyone who has it download the HOPS helper from this HOPS " +
		"without signing in: don't share it."
	if warn, _ := resp["resetWarning"].(string); code != http.StatusOK ||
		!strings.Contains(warn, "couldn't make new secret keys and sign everyone out, so that copy "+allow) {
		t.Fatalf("reset over a damaged database, keys not renewed: %d %v", code, resp)
	}
	words := keptCopyNoticeAfterReload(t, c)
	if !strings.Contains(words, "couldn't make new secret keys after it, so the copy "+allow) ||
		!strings.Contains(words, "It is on Settings › Backups") {
		t.Fatalf("the kept copy's notice after a reload: %q", words)
	}
}

// Task 6.3: a copy made while the damaged database couldn't be held still may not be whole. The lasting notice says so,
// still after a reload; a whole copy's notice doesn't.
func TestAKeptDamagedCopyThatMayNotBeWholeIsSaidInItsNotice(t *testing.T) {
	const said = "The copy may not be whole, because the database couldn't be held still while it was copied. It is on Settings › Backups"
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	for _, renewed := range []bool{true, false} {
		if err := store.RaiseNotice(t.Context(), db, damagedCopyNotice(&store.FactoryResetDone{}, renewed)); err != nil {
			t.Fatal(err)
		}
		if words := keptCopyNoticeAfterReload(t, c); !strings.Contains(words, said) {
			t.Errorf("keys renewed %v: %q", renewed, words)
		}
		if _, err := db.Exec(`DELETE FROM notices`); err != nil {
			t.Fatal(err)
		}
		if n := store.Shown(damagedCopyNotice(&store.FactoryResetDone{DamagedCopyWhole: true}, renewed)); strings.Contains(n.Words, "whole") {
			t.Errorf("a whole copy, keys renewed %v: %q", renewed, n.Words)
		}
	}
}

// keptCopyNoticeAfterReload is the kept damaged copy's notice as the page shows it at its second load.
func keptCopyNoticeAfterReload(t *testing.T, c *apiClient) string {
	t.Helper()
	var words string
	for range 2 {
		code, cfg := c.do(http.MethodGet, "/api/config", nil)
		if code != http.StatusOK {
			t.Fatalf("GET /api/config: %d %v", code, cfg)
		}
		words = ""
		for _, n := range noticesOf(t, cfg) {
			if text, _ := n["text"].(string); strings.HasPrefix(text, "HOPS kept a copy of the damaged database") {
				words = text
			}
		}
	}
	if words == "" {
		t.Fatal("no notice of the kept copy after a reload")
	}
	return words
}

// A factory reset whose safety backup can't be made is refused in plain words, the reason said (the disk is full,
// never the system's "no space left"), and nothing is reset; with the backup working again it runs (was
// TestFactoryResetRefusedWithoutSafetyBackup, on the old copy; phase 3.9 b12r).
func TestResetTablesRefusedWithoutSafetyBackup(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := tablesDump(t, db)
	r.backups.SetHooks(store.BackupHooks{Create: func(string) error {
		return fmt.Errorf("simulated disk full: %w", syscall.ENOSPC)
	}})
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	msg, _ := resp["error"].(string)
	t.Logf("FACTORY RESET refusal (no safety backup): %s", msg)
	if code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't make the safety backup before the factory reset, so nothing was reset") ||
		!strings.Contains(msg, "the disk is full") || strings.Contains(msg, "no space left") || strings.Contains(msg, "simulated") {
		t.Fatalf("got %d %q", code, msg)
	}
	if tablesDump(t, db) != before {
		t.Fatal("the dashboards were reset without a safety backup")
	}
	r.backups.SetHooks(store.BackupHooks{})
	if code, resp := c.do(http.MethodPost, "/api/config/reset", nil); code != http.StatusOK {
		t.Fatalf("reset with a working backup: %d %v", code, resp)
	}
}

// Restart HOPS applies the restore the tables staged (hops.db.restore-pending), which
// replaces every dashboard, so it is refused while a dashboard is being edited; with none waiting a lease never stops
// it. It looked at the old copy's staged restore, which the tables never make.
func TestRestartRefusedWhileTheTablesRestoreWaitsAndALeaseIsLive(t *testing.T) {
	old := restartDelay.Load()
	restartDelay.Store(int64(time.Hour)) // never actually shut the test router down
	t.Cleanup(func() { restartDelay.Store(old) })
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	renameInTables(t, r)
	c := newClient(t, h)
	_, made := c.do(http.MethodPost, "/api/backups", nil)
	name, _ := made["name"].(string)
	if code, resp := c.do(http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}); code != http.StatusOK {
		t.Fatalf("restore: %d %v", code, resp)
	}
	if !r.backups.PendingRestore() {
		t.Fatal("setup: no restore waits")
	}
	editor, csrf := loginTestUserWithCSRF(t, h)
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/d1/edit-lease", map[string]any{"token": ""}, editor, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	b := newClient(t, h)
	code, resp := b.do(http.MethodPost, "/api/restart", nil)
	if code != http.StatusConflict || resp["editLease"] != true ||
		!strings.HasPrefix(errText(resp), `Not restarted, so the waiting restore wasn't applied: "Lab" is being edited in another browser`) {
		t.Fatalf("restart while a restore waits and a dashboard is edited: %d %v", code, resp)
	}
	if err := r.backups.DiscardPendingRestore(); err != nil {
		t.Fatal(err)
	}
	if code, resp := b.do(http.MethodPost, "/api/restart", nil); code != http.StatusOK {
		t.Fatalf("restart with no restore waiting: %d %v", code, resp)
	}
}
