package status

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 7.30: a tile's address may hold a key (http://192.168.1.20/api?apikey=…). When that address sends the check on to
// another site, the other site is told nothing of it: no request of a redirect carries a Referer header. Every kind of
// check, each still judged by where it ended.
func TestCheckEntry_RedirectPassesNoRefererOn(t *testing.T) {
	var mu sync.Mutex
	var asked int
	var referers []string
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked++
		if v, ok := r.Header["Referer"]; ok {
			referers = append(referers, r.Method+" "+r.URL.Path+": "+v[0])
		}
		if r.URL.Path == "/first" { // a second hop, so that every hop is looked at
			http.Redirect(w, r, "/last?token=made-up-too", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("all is well"))
	}))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api" || r.URL.RawQuery != "" { // Task 8.47: a check leaves the key out for the tile's own site too
			t.Errorf("the tile's own site was asked %s, want /api without its key", r.URL)
		}
		http.Redirect(w, r, second.URL+"/first", http.StatusFound)
	}))
	defer first.Close()

	c := newBareChecker(t)
	for name, e := range map[string]Entry{
		"the usual check":           {},
		"a page that must contain":  {Rules: configdoc.StatusRules{MustContain: "all is well"}},
		"the Inside HOPS check too": {FrameOrigin: "http://hops.example.lan:8080"},
	} {
		t.Run(name, func(t *testing.T) {
			mu.Lock()
			asked, referers = 0, nil
			mu.Unlock()
			e.ID, e.URL, e.TimeoutSeconds = "k", first.URL+"/api?apikey=made-up", 2
			res := c.checkEntry(e)
			if res.status != "up" {
				t.Errorf("status %q, want up", res.status)
			}
			mu.Lock()
			defer mu.Unlock()
			if asked < 2 {
				t.Fatalf("the second site was asked %d times, want both hops", asked)
			}
			if len(referers) != 0 {
				t.Errorf("the second site was told where the check came from: %q", referers)
			}
		})
	}
}
