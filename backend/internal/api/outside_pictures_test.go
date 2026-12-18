package api

import (
	"database/sql"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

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
	doc, err := migrateV2Doc(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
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

// outsideAddresses are the web-address forms a picture pointer could take: none is ever a HOPS picture (Ruling R1).
var outsideAddresses = []string{"http://pictures.example.com/a.png", "https://pictures.example.com/a.png",
	"//pictures.example.com/a.png"}

// outsidePlace puts address into one place of the wire dashboard d where a picture is named, and says the save's
// words for it.
type outsidePlace struct {
	what  string
	put   func(d map[string]any, address string)
	words string
}

var outsideSavePlaces = []outsidePlace{
	{"a tile's icon", func(d map[string]any, a string) { itemByID(d, "e1")["icon"] = a },
		`the tile "A" in the folder "Full" on the "Main" tab: its icon isn't one HOPS has or one of yours; choose another (click the tile's pencil, then Edit icon)`},
	{"a folder's icon", func(d map[string]any, a string) { itemByID(d, "g2")["icon"] = a },
		`the folder "Half1" on the "Main" tab: its icon isn't one HOPS has or one of yours; choose another (click the folder's pencil, then Edit icon)`},
	{"a tab's icon", func(d map[string]any, a string) { d["tabs"].([]any)[0].(map[string]any)["icon"] = a },
		`the "Main" tab: its icon isn't one HOPS has or one of yours; choose another (click the pencil next to the tab's name, then Edit icon)`},
	{"the dashboard's background", func(d map[string]any, a string) {
		d["background"] = map[string]any{"kind": "picture", "picture": a}
	}, `it isn't one of HOPS's backgrounds or one of yours; choose another (click Dashboard in the bar at the bottom, and choose a background)`},
	{"the dashboard's slideshow", func(d map[string]any, a string) {
		d["background"] = map[string]any{"kind": "slideshow", "images": []any{a}, "interval": 30}
	}, `one of its backgrounds isn't one of HOPS's or one of yours; choose another (click Dashboard in the bar at the bottom, and choose a background)`},
	{"a tab's background", func(d map[string]any, a string) {
		d["tabs"].([]any)[0].(map[string]any)["background"] = map[string]any{"kind": "picture", "picture": a}
	}, `the "Main" tab's background: it isn't one of HOPS's backgrounds or one of yours; choose another (click the pencil next to the tab's name, and choose a background)`},
	{"a folder's background", func(d map[string]any, a string) {
		itemByID(d, "g2")["folder"].(map[string]any)["background"] = map[string]any{"kind": "picture", "picture": a}
	}, `the folder "Half1" on the "Main" tab's background: it isn't one of HOPS's backgrounds or one of yours; choose another (click the folder's pencil, and choose a background)`},
}

// noOutsideAddressServed fails when any read HOPS serves (the index, and each dashboard, signed in and signed out)
// names a picture at a web address, or when a picture row holds one.
func noOutsideAddressServed(t *testing.T, h http.Handler, db *sql.DB, session string) {
	t.Helper()
	reads := []string{"/api/config"}
	for _, e := range tablesTrees(t, db) {
		reads = append(reads, "/api/config/dashboard/"+e.Dashboard.ID)
	}
	for _, path := range reads {
		for _, who := range []string{session, ""} {
			code, body, _ := getJSON(t, h, path, who)
			if code != http.StatusOK && !(who == "" && code == http.StatusNotFound) {
				t.Fatalf("read %s: %d %v", path, code, body)
			}
			b, _ := json.Marshal(body)
			if strings.Contains(string(b), "pictures.example.com") {
				t.Fatalf("read %s serves an outside address: %s", path, b)
			}
		}
	}
	for _, table := range []string{"icons", "backgrounds"} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM ` + table + ` WHERE builtin_key LIKE '%example.com%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%s holds %d outside addresses", table, n)
		}
	}
}

// Ruling R1 (no outside pictures, without exception): a dashboard save, PUT or Save as new, naming a picture at a web
// address (an icon of a tile, folder or tab, or a background of the dashboard, a tab or a folder) is refused in the
// save's words, saying what to do. Nothing is stored, no backup is made, and no read serves the address.
func TestTablesSaveRefusesOutsidePictures(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	for _, p := range outsideSavePlaces {
		for _, a := range outsideAddresses {
			d := wireOf(t, h, session, "d1")
			p.put(d, a)
			for _, how := range []struct {
				name, method, path string
				body               any
			}{
				{"PUT", http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"])},
				{"Save as new", http.MethodPost, "/api/dashboards", saveAsNewBody(d)},
			} {
				code, body := send(t, h, how.method, how.path, how.body, session, csrf)
				msg, _ := body["error"].(string)
				if code != http.StatusBadRequest || !strings.Contains(msg, p.words) || strings.Contains(msg, "example.com") {
					t.Errorf("%s with %s at %q: %d %v", how.name, p.what, a, code, body)
				}
			}
		}
	}
	assertNothingChanged(t, db, before, "a save naming an outside picture")
	if rows := backupRows(backupsListed(t, h, session)); len(rows) != 0 {
		t.Fatalf("a refused save made a backup: %v", rows)
	}
	noOutsideAddressServed(t, h, db, session)
}
