package status

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// closedAddress is a loopback address with nothing listening (a port taken, then let go).
func closedAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := l.Addr().String()
	_ = l.Close()
	return "http://" + a
}

// W2 (Task 5.A8b): a tile whose address sends visitors on to a place that doesn't answer says so, naming that place
// with its port, as Discovery › Diagnostics does; never "the site didn't answer" of the tile's own address, which did.
func TestCheckEntry_RedirectToADownPlaceNamesIt(t *testing.T) {
	down := closedAddress(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, down+"/login", http.StatusFound)
	}))
	defer srv.Close()
	c := newBareChecker(t)
	res := c.checkEntry(Entry{ID: "r", URL: srv.URL, TimeoutSeconds: 2})
	if res.status != "down" || res.sentTo != down {
		t.Fatalf("redirect to %s: status=%q sentTo=%q, want down / %s", down, res.status, res.sentTo, down)
	}
	f := factOf(res)
	if f.Outcome != store.OutcomeRefused || f.SentTo != down {
		t.Fatalf("fact %+v, want refused at %s", f, down)
	}
	port := down[strings.LastIndex(down, ":")+1:]
	want := "the site sends visitors to " + down + " (port " + port + "), which didn't answer (nothing is listening at " +
		"that address); check that the service at that address is running"
	if got := f.AdminWords(store.CheckedTile{TimeoutSeconds: 2}); got != want {
		t.Errorf("admin words\n got %q\nwant %q", got, want)
	}
	if got := f.ViewerWords(store.CheckedTile{}); got != "the site sends visitors to another address, which didn't answer" {
		t.Errorf("viewer words %q", got)
	}
	if got := f.DeadLinksWords(store.CheckedTile{}); !strings.HasPrefix(got, "Offline: the site sends visitors to "+down) {
		t.Errorf("Check all links words %q", got)
	}
}

// A redirect to a place that answers is up, with nothing kept of where it went.
func TestCheckEntry_RedirectToAnUpPlaceKeepsNoTarget(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer up.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, up.URL+"/login", http.StatusFound)
	}))
	defer srv.Close()
	c := newBareChecker(t)
	res := c.checkEntry(Entry{ID: "r", URL: srv.URL, TimeoutSeconds: 2})
	if res.status != "up" || res.sentTo != "" || factOf(res).SentTo != "" {
		t.Fatalf("redirect to an up place: status=%q sentTo=%q, want up and none", res.status, res.sentTo)
	}
}

// A tile's own address that doesn't answer keeps its words: no redirect, no target.
func TestCheckEntry_DirectDownAddressKeepsItsWords(t *testing.T) {
	down := closedAddress(t)
	c := newBareChecker(t)
	res := c.checkEntry(Entry{ID: "d", URL: down, TimeoutSeconds: 2})
	f := factOf(res)
	if res.status != "down" || f.SentTo != "" || f.Outcome != store.OutcomeRefused {
		t.Fatalf("direct down: status=%q fact %+v", res.status, f)
	}
	if got := f.AdminWords(store.CheckedTile{}); !strings.HasPrefix(got, "the site didn't answer, as nothing is listening") {
		t.Errorf("admin words %q", got)
	}
}

// Where a redirect sent the check is kept with the result and read back, so the dot's reason survives a restart.
func TestSaveBatch_KeepsWhereARedirectSentTheCheck(t *testing.T) {
	c, db, _ := newTestChecker(t, oneTileConfig("http://192.0.2.1"))
	e, err := c.entriesToCheck()
	if err != nil || len(e) != 1 {
		t.Fatalf("entries %+v, %v", e, err)
	}
	if err := c.saveBatch([]probed{{entry: e[0], at: time.Now(),
		res: statusCheckResult{entryID: "on", status: "down", cause: causeRefused, sentTo: "http://127.0.0.1:8999"}}}); err != nil {
		t.Fatal(err)
	}
	var to string
	if err := db.QueryRow(`SELECT sent_to FROM tile_status WHERE item_id = 'on'`).Scan(&to); err != nil || to != "http://127.0.0.1:8999" {
		t.Fatalf("sent_to %q, %v", to, err)
	}
}

func TestSentToWords_GivesThePort(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:8999": "http://127.0.0.1:8999 (port 8999)",
		"http://nas.lan":        "http://nas.lan (port 80)",
		"https://nas.lan":       "https://nas.lan (port 443)",
	} {
		if got := SentToWords(in); got != want {
			t.Errorf("SentToWords(%q) = %q, want %q", in, got, want)
		}
	}
}
