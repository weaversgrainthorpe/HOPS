package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 195: outside pictures are copied in ONCE, when old data arrives, and never again by HOPS itself.
// Every site here is the test's own server on loopback (made-up hosts only; no network).

// picSite serves /sky.png and /moon.png (pictures), /gone.png (404), /page.html (a web page), and
// /slow.png (hangs until the test ends), counting each request.
type picSite struct {
	srv     *httptest.Server
	hits    atomic.Int64
	release chan struct{}
	once    sync.Once
}

func newPicSite(t *testing.T) *picSite {
	t.Helper()
	s := &picSite{release: make(chan struct{})}
	sky := solidPNG(t, color.RGBA{20, 90, 160, 255})
	moon := solidPNG(t, color.RGBA{200, 200, 40, 255})
	mux := http.NewServeMux()
	pic := func(b []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			s.hits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(b)
		}
	}
	mux.HandleFunc("/sky.png", pic(sky))
	mux.HandleFunc("/moon.png", pic(moon))
	mux.HandleFunc("/gone.png", func(w http.ResponseWriter, _ *http.Request) { s.hits.Add(1); http.NotFound(w, nil) })
	mux.HandleFunc("/page.html", func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html><html><body>hello</body></html>"))
	})
	mux.HandleFunc("/slow.png", func(w http.ResponseWriter, req *http.Request) {
		s.hits.Add(1)
		select {
		case <-req.Context().Done():
		case <-s.release:
		}
	})
	s.srv = httptest.NewServer(mux)
	t.Cleanup(func() { s.once.Do(func() { close(s.release) }); s.srv.Close() })
	return s
}

func (s *picSite) url(p string) string { return s.srv.URL + p }

// outsideDoc is a v3 document whose first dashboard holds outside pictures in every place an icon or a
// background can be: the dashboard's background (single), its first tab's slideshow and icon, its first
// tile's icon, its first folder's background and icon.
type outsidePlaces struct {
	dashBg, tabIcon, tileIcon, folderBg, folderIcon string
	slides                                          []string
}

func outsideDoc(t *testing.T, p outsidePlaces) string {
	t.Helper()
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	d := firstDash(doc)
	if p.dashBg != "" {
		d["background"] = configdoc.Obj{"type": "image", "value": p.dashBg, "opacity": 0.8}
	}
	tab := d["tabs"].([]any)[0].(configdoc.Obj)
	if p.tabIcon != "" {
		tab["iconUrl"] = p.tabIcon
	}
	if len(p.slides) > 0 {
		imgs := make([]any, len(p.slides))
		for i, s := range p.slides {
			imgs[i] = s
		}
		tab["background"] = configdoc.Obj{"type": "slideshow", "images": imgs, "interval": float64(30)}
	}
	tileDone, folderDone := false, false
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		switch {
		case !tileDone && n["kind"] == "tile" && p.tileIcon != "":
			n["iconUrl"] = p.tileIcon
			n["icon"] = "mdi:web" // a leftover name from old data
			tileDone = true
		case !folderDone && n["kind"] == "folder":
			if p.folderBg != "" {
				n["background"] = configdoc.Obj{"type": "image", "value": p.folderBg}
			}
			if p.folderIcon != "" {
				n["iconUrl"] = p.folderIcon
			}
			folderDone = true
		}
		return true
	})
	b, _ := json.Marshal(doc)
	return string(b)
}

func firstDash(doc configdoc.Obj) configdoc.Obj {
	return doc["dashboards"].([]any)[0].(configdoc.Obj)
}

// removedList is GET /api/pictures/removed's records.
func removedList(t *testing.T, c *apiClient) []map[string]any {
	t.Helper()
	code, resp := c.do("GET", "/api/pictures/removed", nil)
	if code != 200 {
		t.Fatalf("removed list: %d %v", code, resp)
	}
	var out []map[string]any
	for _, r := range resp["records"].([]any) {
		out = append(out, r.(map[string]any))
	}
	return out
}

// restartRouterInDir is restartRouter over the same data folder, also returning the *Router.
func restartRouterInDir(t *testing.T, db *sql.DB, dir string) (*Router, http.Handler) {
	t.Helper()
	migration, err := configdoc.MigrateOnStartup(db)
	if err != nil {
		t.Fatal(err)
	}
	svc := testLiveSettings(t, nil, nil)
	r, h := NewRouter(db, restartSignIns(t, svc), &config.Config{DataDir: dir}, svc, time.Now(), testOrchestrator(t, svc), migration)
	runOldStartPasses(r, migration)   // the tests of the old code's own areas (old_start_passes_test.go)
	r.importFetch = noOutsideFetch(t) // no test contacts anything outside this computer (import_fetch_guard_test.go)
	return r, h
}

// Every save refuses an outside picture, including one already stored (no "already stored" allowance)
// and every form an address can be written.
func TestOutsideSave_RefusedEvenWhenStored(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	doc := storedDoc(t, db)
	firstDash(doc)["iconUrl"] = "https://192.0.2.10/a.png" // put in by hand after the pass
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	id := firstDash(doc)["id"].(string)
	body := v3Body(t, c, id)
	code, resp := v3Put(c, id, body, body["revision"])
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "From address") {
		t.Errorf("save with a stored outside icon: %d %v", code, resp)
	}
	for _, form := range []string{"//192.0.2.10/a.png", `https:\\192.0.2.10\a.png`, "https:192.0.2.10/a.png"} {
		body := v3Body(t, c, id)
		delete(body, "iconUrl")
		body["background"] = map[string]any{"type": "image", "value": form}
		if code, resp := v3Put(c, id, body, body["revision"]); code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "The background of") {
			t.Errorf("background %q: %d %v", form, code, resp)
		}
	}
}

// The built-in Sample never holds an outside picture (the save checks include the rule).
func TestOutsideSave_SampleCheckIncludesTheRule(t *testing.T) {
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	firstDash(doc)["background"] = configdoc.Obj{"type": "image", "value": "//192.0.2.10/a.png"}
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	if err := saveChecksProblem(r.settings, doc); err == nil || !strings.Contains(err.Error(), "web address on another site") {
		t.Errorf("sample check: %v", err)
	}
}
