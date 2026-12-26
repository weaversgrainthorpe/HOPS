package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Task 5.B1b, W3: a computer whose helper told HOPS it was uninstalled is said so everywhere (the list, its scripts,
// a tile's run and its dot), never "check it is switched on"; its next hello, or a new pairing, takes that back.
func TestUninstalledHelperIsSaidAsUninstalled(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	listed := func() bool {
		t.Helper()
		var l []struct {
			UninstalledAt *time.Time `json:"uninstalledAt"`
		}
		w := g.admin("GET", "/api/helpers", "")
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || len(l) != 1 {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		return l[0].UninstalledAt != nil
	}
	uninstall := func() {
		t.Helper()
		g.rt.helperReg.Kick(f.id) // its service stopped: the link is gone
		if g.rt.helperReg.Online(f.id) {
			t.Fatal("still linked")
		}
		req := httptest.NewRequest("POST", "/api/helpers/unpair", nil)
		req.Header.Set("Authorization", f.auth())
		if w := g.do(req); w.Code != http.StatusConflict {
			t.Fatalf("unpair: %d %s", w.Code, w.Body)
		}
	}
	if listed() {
		t.Fatal("uninstalled before it said so")
	}
	uninstall()
	if !listed() {
		t.Error("the list doesn't say it was uninstalled")
	}
	code, m := g.actions(f.id)
	if p := actionsProblem(t, code, m); p != "The HOPS helper was uninstalled from \"pgdev\", so it has no scripts to run. Choose another computer, or add that one again (Settings › HOPS helpers › Add a computer) and choose it here." {
		t.Errorf("its scripts: %q", p)
	}
	g.wantCode(g.startRun(false, "t1"), 409, "helper-uninstalled", visitorCantRun) // Task 6.1, R5-8
	g.wantCode(g.startRun(true, "t1"), 409, "helper-uninstalled", "The HOPS helper was uninstalled from \"pgdev\", so its scripts can't run. "+uninstalledNext)
	h, err := tableComputers{g.rt}.Computer(f.id)
	if err != nil || !h.Uninstalled {
		t.Errorf("the runs' computer: %+v %v", h, err)
	}

	// It connects again (the same pairing put back): it is an ordinary computer.
	f.link(1)
	if listed() {
		t.Error("connected again, and still said to be uninstalled")
	}
	// Paired again after an uninstall: the same.
	uninstall()
	pairing := g.mintCode()
	if w := g.pair(pairing, f.repair(pairing)); w.Code != http.StatusOK {
		t.Fatalf("re-pair: %d %s", w.Code, w.Body)
	}
	if listed() {
		t.Error("paired again, and still said to be uninstalled")
	}
	if strings.Contains(g.admin("GET", "/api/helpers", "").Body.String(), "uninstalledAt") {
		t.Error("the list sends an empty uninstalledAt")
	}
}
