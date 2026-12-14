package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b10: POST /api/config/reset on the tables (store.BackupService.FactoryReset): a pinned safety backup first,
// every dashboard goes and Sample 3.2 and Admin tools 3.2 come back; refused while any dashboard is being edited, the
// refusal naming the dashboard as the tables have it; the Also affected line names it from the tables too.

func TestResetTablesPutsBackTheSample(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	oldDoc := storedDocJSON(t, r.db)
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
	if storedDocJSON(t, r.db) != oldDoc {
		t.Fatal("the reset wrote the old copy")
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
	if countKeysAndSignIns(t, r.db) == 0 {
		t.Fatal("setup: there must be a sign-in")
	}
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	warn, _ := resp["resetWarning"].(string)
	if code != http.StatusOK || !strings.HasPrefix(warn, "Factory reset done. Everyone was signed out and HOPS made new secret keys, "+
		"because the old database was damaged") {
		t.Fatalf("reset over a damaged database: %d %v", code, resp)
	}
	if n := countKeysAndSignIns(t, r.db); n != 0 {
		t.Fatalf("keys and sign-ins left: %d", n)
	}
	if got := indexNames(t, r); !slices.Equal(got, []string{"Sample 3.2", "Admin tools 3.2"}) {
		t.Fatalf("after the reset: %v", got)
	}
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
