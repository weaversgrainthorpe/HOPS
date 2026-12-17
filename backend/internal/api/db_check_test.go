package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A manual backup is refused while the database is damaged, with what to do in the dialog's words, and nothing is
// made; the one red notice says the damage (TestADamagedDatabaseIsOneRedNoticeForTheAdminOnly).
func TestDatabaseCheck_ManualBackupRefusedWhileDamaged(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `DROP TABLE trusted_proxies`) // damage the check at start finds
	laterStart(r)
	<-waitChecks(r)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tableCount(t, storeDB, `SELECT count(*) FROM backups`)
	code, body := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	if code != http.StatusConflict || fmt_(body["error"]) != damagedBackupText() {
		t.Fatalf("want the refusal: %d %v", code, body)
	}
	if n := tableCount(t, storeDB, `SELECT count(*) FROM backups`); n != before {
		t.Fatalf("a backup was made of the damaged database: %d rows, were %d", n, before)
	}
}

// Review M2: after a factory reset over a damaged database, the live keys and sign-ins
// are replaced, and the router's loaded keys dropped. They are the store's (hops.db's server_secrets and
// sessions), never the old copy's.
func TestRenewKeysAfterDamagedCopy(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	loginTestUser(t, h) // a sign-in, and the CSRF key it makes
	db := signInDB(t)
	if _, err := db.Exec(`INSERT INTO server_secrets (name, value, created_at) VALUES ('helper_update_hmac', randomblob(32), 1)`); err != nil {
		t.Fatal(err)
	}
	if n := countKeysAndSignIns(t, db); n != 3 {
		t.Fatalf("setup: want two keys and a sign-in in the store, got %d", n)
	}
	r.csrfKey, r.helperKey = []byte("old"), []byte("old")
	r.renewKeysAfterDamagedCopy()
	if n := countKeysAndSignIns(t, db); n != 0 {
		t.Fatalf("keys and sign-ins must be gone: %d", n)
	}
	if r.csrfKey != nil || r.helperKey != nil {
		t.Fatal("the loaded keys must be dropped")
	}
}

func countKeysAndSignIns(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM server_secrets) + (SELECT COUNT(*) FROM sessions)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Re-review R2: a factory reset over a damaged database renews the keys and signs everyone
// out only once the reset has succeeded, and its answer says so; a refused reset changes nothing.
// On the tables (phase 3.9 b12u).
func TestFactoryResetOverDamaged_RenewsAfterSuccessAndSaysSo(t *testing.T) {
	_, h, _, db, session, csrf := damagedResetRigTables(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/config/reset", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", w.Code, w.Body.String())
	}
	var ans map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &ans); err != nil {
		t.Fatal(err)
	}
	warn, _ := ans["resetWarning"].(string)
	if !strings.HasPrefix(warn, "Factory reset done. Everyone was signed out and HOPS made new secret keys, because the old database was damaged") ||
		!strings.Contains(warn, "Sign in again") || ans["dashboards"] == nil ||
		!strings.HasSuffix(warn, "an update command for a helper copied before now no longer works: get a new one on Settings › HOPS helpers (Manage › Update the helper on that computer's row).") {
		t.Fatalf("the answer must carry the sample and the sign-out warning: %v", warn)
	}
	if n := countKeysAndSignIns(t, db); n != 0 {
		t.Fatalf("keys and sign-ins must be renewed after the reset: %d", n)
	}
	if sessionWorks(t, h, session) {
		t.Fatal("the sign-in from before the reset still works: everyone must be signed out")
	}
}

// On the tables (phase 3.9 b12u): the dashboards are what a reset writes.
func TestFactoryResetOverDamaged_RefusedChangesNothing(t *testing.T) {
	_, h, _, storeDB, session, csrf := damagedResetRigTables(t)
	before := countKeysAndSignIns(t, storeDB)
	if before == 0 {
		t.Fatal("setup: there must be keys and a sign-in")
	}
	// The reset itself fails (the Sample dashboards can't be written).
	if _, err := storeDB.Exec(`CREATE TRIGGER t169_no_reset_ins BEFORE INSERT ON dashboards BEGIN SELECT RAISE(ABORT, 'test: no reset'); END`); err != nil {
		t.Fatal(err)
	}
	dashboards := tablesDump(t, storeDB)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/config/reset", nil, session, csrf))
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "nothing was changed") {
		t.Fatalf("the reset must fail and say nothing was changed: %d %s", w.Code, w.Body.String())
	}
	if after := countKeysAndSignIns(t, storeDB); after != before {
		t.Fatalf("a refused reset must change nothing (keys and sign-ins %d → %d)", before, after)
	}
	if !sessionWorks(t, h, session) {
		t.Fatal("a refused reset signed the admin out")
	}
	if tablesDump(t, storeDB) != dashboards {
		t.Fatal("a refused reset changed the dashboards")
	}
}
