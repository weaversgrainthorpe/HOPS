package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 169: HOPS's own data, checked from the stored document: a duplicated
// internal name, a background that isn't there and a tile with no address are
// each said, in plain words, at their place (by name, with the ids Locate and
// Edit… need). Nothing is changed.
func TestDatabaseCheck_StoredDataProblems(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	var dash, tab configdoc.Obj
	var tile configdoc.Obj
	configdoc.Walk(doc, func(d, tb configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" && tile == nil {
			dash, tab, tile = d, tb, n
		}
		return true
	})
	if tile == nil {
		t.Fatal("the test document has no tile")
	}
	// A dangling background on the tab, and a second tile with the first one's id
	// and no address, in the same container.
	tab["background"] = configdoc.Obj{"type": "image", "image": "/backgrounds/gone.png"}
	dup := configdoc.Obj{}
	for k, v := range tile {
		dup[k] = v
	}
	delete(dup, "url")
	dup["name"] = "Copy with no address"
	if p, ok := dup["placement"].(configdoc.Obj); ok {
		dup["placement"] = configdoc.Obj{"x": p["x"], "y": 999, "w": p["w"], "h": p["h"]}
	}
	parent := findContainerOf(tab, tile["id"].(string))
	if parent == nil {
		t.Fatal("no container")
	}
	parent["children"] = append(parent["children"].([]any), dup)
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", string(raw)); err != nil {
		t.Fatal(err)
	}

	res := r.backupManager.CheckDatabase(context.Background(), db, true, database.CheckByButton)
	if res.Outcome != database.CheckProblems || !res.DataChecked {
		t.Fatalf("want problems in the data: %+v", res)
	}
	var sawDup, sawBg, sawNoAddr bool
	for _, f := range res.Findings {
		t.Logf("%s: %s (%s)", f.Kind, f.Text, func() string {
			if u, ok := f.Place.(*iconUse); ok {
				return placeWords(*u)
			}
			return "no place"
		}())
		u, _ := f.Place.(*iconUse)
		switch {
		case strings.Contains(f.Text, "same internal name"):
			sawDup = u != nil && u.Kind == "tile" && u.Name == "Copy with no address" && u.Dashboard == dashboardLabel(dash) &&
				strings.Contains(f.Text, tile["name"].(string))
		case strings.Contains(f.Text, "Its background is an uploaded picture (gone.png) that is no longer in HOPS"):
			sawBg = u != nil && u.Kind == "tab" && u.TabID == tab["id"]
		case strings.Contains(f.Text, "This tile has no address"):
			sawNoAddr = u != nil && u.Kind == "tile" && u.TabID != "" && u.DashboardPath != ""
		}
	}
	if !sawDup || !sawBg || !sawNoAddr {
		t.Fatalf("dup=%v background=%v no-address=%v: %+v", sawDup, sawBg, sawNoAddr, res.Findings)
	}
	// Nothing was fixed.
	var after string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after); err != nil || after != string(raw) {
		t.Fatal("the check changed the stored document")
	}

	// The notice: amber, counted, says backups still run and where the list is.
	r.backupManager.RecordCheck(res)
	session, _ := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/config", nil, session, ""))
	var cfg struct {
		Notices []notice `json:"notices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range cfg.Notices {
		if strings.HasPrefix(n.ID, "backup-"+database.ProblemDatabaseProblems) {
			found = n.Level == "warning" && strings.Contains(n.Text, "Settings › Backups › Check database lists them") &&
				strings.Contains(n.Text, "Backups are still made")
		}
	}
	if !found {
		t.Fatalf("want the amber problems notice: %+v", cfg.Notices)
	}
}

func findContainerOf(tab configdoc.Obj, id string) configdoc.Obj {
	var walk func(c configdoc.Obj) configdoc.Obj
	walk = func(c configdoc.Obj) configdoc.Obj {
		ch, _ := c["children"].([]any)
		for _, x := range ch {
			n, _ := x.(configdoc.Obj)
			if n["id"] == id {
				return c
			}
			if content, ok := n["content"].(configdoc.Obj); ok {
				if got := walk(content); got != nil {
					return got
				}
			}
		}
		return nil
	}
	root, _ := tab["root"].(configdoc.Obj)
	return walk(root)
}

// Check database: POST starts the full check (a second click while it runs
// starts none), GET says the last one; both need a signed-in admin.
func TestDatabaseCheck_Endpoint(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/backups/check", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", w.Code)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/backups/check", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("POST: %d %s", w.Code, w.Body.String())
	}
	var started struct {
		Started bool                 `json:"started"`
		Status  database.CheckStatus `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if !started.Started && !started.Status.Running {
		t.Fatalf("the click starts a check (or one already runs): %+v", started)
	}
	// Wait for it, then read the result.
	var st database.CheckStatus
	for i := 0; i < 200; i++ {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest("GET", "/api/backups/check", nil, session, ""))
		st = database.CheckStatus{}
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if !st.Running && st.Last != nil && st.Last.Trigger == database.CheckByButton {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.Last == nil || st.Last.Trigger != database.CheckByButton || !st.Last.Full || st.Last.Outcome == "" {
		t.Fatalf("last check: %+v", st)
	}
	if !strings.Contains(w.Body.String(), `"checkedAt":"`) || st.Last.CheckedAt.Location() != time.UTC {
		t.Fatalf("times are sent in UTC (ending Z): %s", w.Body.String())
	}
}

// A manual backup is refused while the database is damaged, with the reason
// and what to do in the dialog's words; the red notice says it too.
func TestDatabaseCheck_ManualBackupRefusedWhileDamaged(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	// Damage found by Check database (integrity_check): a quick check that passes doesn't clear it.
	r.backupManager.RecordCheck(database.CheckResult{Outcome: database.CheckDamaged, Physical: "damaged", Full: true,
		DamagedReason: "part of the database file can't be read correctly", CheckedAt: time.Now().UTC(), Count: 1,
		Findings: []database.CheckFinding{{Kind: database.FindingDamaged, Text: "Part of the database file can't be read correctly."}}})
	t.Cleanup(func() {
		r.backupManager.RecordCheck(database.CheckResult{Outcome: database.CheckOK, Physical: "sound", Full: true, CheckedAt: time.Now().UTC()})
	})
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/backups", strings.NewReader(`{"reason":"manual"}`), session, csrf))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "No backup was made: HOPS's database is damaged") {
		t.Fatalf("want the refusal: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/config", nil, session, ""))
	var cfg struct {
		Notices []notice `json:"notices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	var red, refused bool
	for _, n := range cfg.Notices {
		if strings.HasPrefix(n.ID, "backup-"+database.ProblemDatabaseDamaged) {
			red = n.Level == "error" && n.Sticky && strings.Contains(n.Text, "Restore a recent backup: Settings › Backups, pick one from before") &&
				n.At != "" && strings.Contains(n.Text, n.AtText)
		}
		if strings.HasPrefix(n.ID, "backup-"+database.ProblemBackupRefused) {
			refused = strings.Contains(n.Text, "The backup you asked for wasn't made")
		}
	}
	if !red || !refused {
		t.Fatalf("red=%v refused=%v: %+v", red, refused, cfg.Notices)
	}
}
