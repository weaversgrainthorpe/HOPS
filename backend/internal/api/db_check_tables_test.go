package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Check database on the new tables (phase 3.6d): Settings › Database reads the store's check, the start runs it,
// and what it found is said in plain words: problems (the owner's words), damage (the one red notice) and what
// couldn't be checked; never "no problems" for what wasn't checked.

// checkStatus is GET /api/backups/check.
func checkStatus(t *testing.T, h http.Handler, session string) (int, map[string]any) {
	t.Helper()
	code, body, _ := getJSON(t, h, "/api/backups/check", session)
	return code, body
}

// noticeTexts are the admin's notices (id → the notice).
func noticesByText(t *testing.T, h http.Handler, session string) []map[string]any {
	t.Helper()
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	var out []map[string]any
	for _, raw := range body["notices"].([]any) {
		out = append(out, raw.(map[string]any))
	}
	return out
}

func noticeStarting(ns []map[string]any, prefix string) map[string]any {
	for _, n := range ns {
		if strings.HasPrefix(fmt.Sprint(n["text"]), prefix) {
			return n
		}
	}
	return nil
}

func TestTheStartCheckAndCheckDatabaseReadTheNewTables(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	<-waitChecks(r)
	session := loginTestUser(t, h)
	code, body := checkStatus(t, h, session)
	last, _ := body["last"].(map[string]any)
	if code != http.StatusOK || last == nil || last["trigger"] != database.CheckAtStart || len(last["parts"].([]any)) != len(database.CheckParts) {
		t.Fatalf("%d %v: want the start check's result", code, body)
	}
	csrfSession, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/backups/check", nil, csrfSession, csrf))
	var started map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || w.Code != http.StatusOK || started["started"] != true {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	<-waitChecks(r)
	_, body = checkStatus(t, h, session)
	last, _ = body["last"].(map[string]any)
	if last["trigger"] != database.CheckByButton || last["full"] != true || len(last["parts"].([]any)) != len(database.CheckParts)+2 ||
		body["lastFullAt"] == nil {
		t.Fatalf("%v: want Check database's full result, with the outside pictures and the backups", body)
	}
}

// waitChecks is a channel closed once the running check (if any) has ended.
func waitChecks(r *Router) <-chan struct{} { return r.dbChecks().Done() }

func TestProblemsFoundAreOneNoticeInTheOwnersWordsUntilAChangePutsThemRight(t *testing.T) {
	// The fixture's link tiles with no address are problems (owner, 2026-11-29: kept, and found by the check).
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	<-waitChecks(r)
	found := r.dbChecks().Facts().Problems
	if found < 2 {
		t.Fatalf("the fixture's tiles with no address: %d problems", found)
	}
	session := loginTestUser(t, h)
	n := noticeStarting(noticesByText(t, h, session), "HOPS found ")
	want := databaseProblemsText(found, store.MomentMark)
	if n == nil || n["text"] != want || n["at"] == nil || n["sticky"] != true || n["level"] != "warning" {
		t.Fatalf("%v: want %q", n, want)
	}
	if got := databaseProblemsText(1, "x"); got != "HOPS found 1 problem in your saved data on x. HOPS changed nothing and keeps "+
		"making backups. To see the problem and what to do: Settings › Database." {
		t.Fatalf("one %q", got)
	}
	if got := databaseProblemsText(1234, "x"); got != "HOPS found 1,234 problems in your saved data on x. HOPS changed nothing "+
		"and keeps making backups. To see the problems and what to do: Settings › Database." {
		t.Fatalf("plural %q", got)
	}
	// Put right: the check after the next change finds none, and the notice goes.
	mustExecT(t, storeDB, `UPDATE link_tiles SET url = 'https://fixed.example.com' WHERE url IS NULL`)
	r.recheckTablesAfterChange()
	if n := noticeStarting(noticesByText(t, h, session), "HOPS found "); n != nil {
		t.Fatalf("the notice stayed: %v", n)
	}
}

func TestADamagedDatabaseIsOneRedNoticeForTheAdminOnly(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `DROP TABLE trusted_proxies`) // the fixture's tiles with no address are problems too
	r.SetUpgradeOutcome(UpgradeOutcome{})
	<-waitChecks(r)
	session := loginTestUser(t, h)
	ns := noticesByText(t, h, session)
	red := noticeStarting(ns, "HOPS's database is damaged.")
	if red == nil || red["level"] != "error" || red["sticky"] != true {
		t.Fatalf("%v", ns)
	}
	reds := 0
	for _, n := range ns {
		if n["level"] == "error" {
			reds++
		}
	}
	if reds != 1 {
		t.Fatalf("%d red notices: %v", reds, ns)
	}
	// "HOPS keeps making backups" would be untrue: no problems notice while the database is damaged.
	if n := noticeStarting(ns, "HOPS found "); n != nil {
		t.Fatalf("a problems notice beside the damage: %v", n)
	}
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", "")
	if strings.Contains(jsonText(t, body["notices"]), "damaged") {
		t.Fatalf("a visitor is told about the damage: %v", body["notices"])
	}
	_, st := checkStatus(t, h, session)
	if st["damaged"] == nil || st["cleanupHeld"] != true {
		t.Fatalf("status %v", st)
	}
}

// The database's record of damage can't be read: the page and the notices say so, never "no problems".
func TestAHealthRecordThatCantBeReadIsSaidNeverNoProblems(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	<-waitChecks(r)
	mustExecT(t, storeDB, `DROP TABLE db_health`)
	session := loginTestUser(t, h)
	code, body, _ := getJSON(t, h, "/api/backups/check", session)
	if code != http.StatusInternalServerError || body["error"] != healthUnreadText {
		t.Fatalf("%d %v", code, body)
	}
	if n := noticeStarting(noticesByText(t, h, session), "HOPS couldn't read its record of whether its database was found damaged"); n == nil ||
		n["sticky"] != true {
		t.Fatal("no notice says the record can't be read")
	}
}

// A check that couldn't run says which part and why, at its time, as a notice; never "no problems".
func TestACheckThatCouldntRunIsSaidWithWhichPart(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	<-waitChecks(r)
	r.dbChecks().SetNotUpgraded(true) // as SetUpgradeOutcome does after an upgrade at start that failed
	if _, err := r.dbChecks().Run(context.Background(), false, database.CheckAtStart); err != nil {
		t.Fatal(err)
	}
	session := loginTestUser(t, h)
	ns := noticesByText(t, h, session)
	n := noticeStarting(ns, "HOPS couldn't check its database when it started")
	if n == nil || !strings.Contains(fmt.Sprint(n["text"]), "the database file: HOPS couldn't bring your data to this version's form") ||
		n["at"] == nil {
		t.Fatalf("%v", ns)
	}
}
