package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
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

// hostPort is the site's "127.0.0.1:port": no stored value may still hold it after the pass (R1).
func (s *picSite) hostPort() string { return strings.TrimPrefix(s.srv.URL, "http://") }

// closedAddr is a loopback address nothing listens on: a refused connection (no network to it).
func closedAddr(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()
	return u
}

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

func firstTileOf(doc configdoc.Obj) configdoc.Obj {
	var out configdoc.Obj
	configdoc.Walk(configdoc.Obj{"dashboards": []any{firstDash(doc)}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if out == nil && n["kind"] == "tile" {
			out = n
		}
		return true
	})
	return out
}

func firstFolderOf(doc configdoc.Obj) configdoc.Obj {
	var out configdoc.Obj
	configdoc.Walk(configdoc.Obj{"dashboards": []any{firstDash(doc)}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if out == nil && n["kind"] == "folder" {
			out = n
		}
		return true
	})
	return out
}

func outsideNotice(t *testing.T, c *apiClient, id string) map[string]any {
	t.Helper()
	code, cfg := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatalf("config: %d", code)
	}
	ns, _ := cfg["notices"].([]any)
	for _, n := range ns {
		if m, _ := n.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

func noticesWithPrefix(t *testing.T, c *apiClient, prefix string) []map[string]any {
	t.Helper()
	_, cfg := c.do("GET", "/api/config", nil)
	ns, _ := cfg["notices"].([]any)
	var out []map[string]any
	for _, n := range ns {
		if m, _ := n.(map[string]any); strings.HasPrefix(fmt.Sprint(m["id"]), prefix) {
			out = append(out, m)
		}
	}
	return out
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

func rowsOf(rec map[string]any) []map[string]any {
	var out []map[string]any
	for _, r := range rec["rows"].([]any) {
		out = append(out, r.(map[string]any))
	}
	return out
}

func rowFor(t *testing.T, rec map[string]any, addr string) map[string]any {
	t.Helper()
	for _, r := range rowsOf(rec) {
		if r["address"] == addr {
			return r
		}
	}
	t.Fatalf("no row for %s in %v", addr, rec["rows"])
	return nil
}

// noStoredValueHolds fails if any stored dashboard, database icon or backgrounds.json still holds s (R1).
func noStoredValueHolds(t *testing.T, r *Router, db *sql.DB, s string) {
	t.Helper()
	if strings.Contains(storedDocJSON(t, db), s) {
		t.Errorf("the dashboards still hold %s: %s", s, storedDocJSON(t, db))
	}
	for _, q := range []string{
		"SELECT COUNT(*) FROM icons WHERE image_url LIKE ?",
		"SELECT COUNT(*) FROM icon_categories WHERE icon LIKE ?",
	} {
		var n int
		if err := db.QueryRow(q, "%"+s+"%").Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d %v", q, n, err)
		}
	}
	r.bgMu.Lock()
	data, err := r.loadBackgroundData()
	r.bgMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(data)
	if strings.Contains(string(b), s) {
		t.Errorf("the backgrounds list still holds %s: %s", s, b)
	}
}

// The forms an outside picture can be written in (G1) are all outside; HOPS's own are not.
func TestOutsidePicture_EveryForm(t *testing.T) {
	outside := []string{
		"http://192.0.2.1/a.png", "HTTPS://example.com/a.png", "//example.com/a.png", `https:\\example.com\a.png`,
		"https:example.com/a.png", " \thttps://example.com/a.png", "/\\example.com/a.png", "ftp://example.com/a.png",
		"javascript:alert(1)", "data:text/html,hi",
	}
	for _, s := range outside {
		if !store.IsOutsidePicture(s) {
			t.Errorf("%q: not seen as outside", s)
		}
	}
	// A HOPS path, absolute or relative, isn't outside (an internal address is a HOPS database matter).
	for _, s := range []string{"", "/icons/a.png", "/backgrounds/b.jpg", "/api/icons/dashboard/x.svg", "/presets/p.webp", "data:image/png;base64,AAAA", "icons/old-relative.png"} {
		if store.IsOutsidePicture(s) {
			t.Errorf("%q: seen as outside", s)
		}
	}
	for _, s := range []string{"https://example.com/a.png", "//example.com/a.png", "https:example.com/a.png", "https:example", "ftp://example.com/a.png"} {
		if !store.IsOutsideIconName(s) {
			t.Errorf("icon name %q: not seen as outside", s)
		}
	}
	for _, s := range []string{"", "mdi:server", "si:proxmox", "/icons/a.png", "fa-solid:house"} {
		if store.IsOutsideIconName(s) {
			t.Errorf("icon name %q: seen as outside", s)
		}
	}
	for in, want := range map[string]string{
		"//example.com/a.png":         "http://example.com/a.png",
		`https:\\example.com\a.png`:   "https://example.com/a.png",
		"https:example.com/a.png":     "https://example.com/a.png",
		"HTTP://example.com/a.png":    "http://example.com/a.png",
		" http://example.com/a\n.png": "http://example.com/a.png",
	} {
		if got, ok := store.FetchableAddr(in); !ok || got != want {
			t.Errorf("store.FetchableAddr(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, s := range []string{"ftp://example.com/a.png", "javascript:alert(1)", "data:text/html,hi", "example.com/a.png", "https://"} {
		if _, ok := store.FetchableAddr(s); ok {
			t.Errorf("store.FetchableAddr(%q): ok", s)
		}
	}
}

// The upgrade: before HOPS serves a page, each outside picture is copied in once or removed; nothing
// outside is stored anywhere afterwards (R1); a removed one is listed with why and where; the notice
// links to the list; the leftover icon name goes with a removed picture (owner, Q3).
func TestOutsidePass_UpgradeCopiesOrRemovesEverywhere(t *testing.T) {
	site := newPicSite(t)
	sky, gone, page := site.url("/sky.png"), site.url("/gone.png"), site.url("/page.html")
	g1 := "//" + site.hostPort() + "/moon.png"      // written without a scheme
	g2 := `http:\\` + site.hostPort() + `\gone.png` // backslashes
	stored := outsideDoc(t, outsidePlaces{
		dashBg: gone, tabIcon: sky, tileIcon: page, folderBg: g1, folderIcon: g2, slides: []string{sky, gone},
	})
	r, h, db := setupTestRouterCore(t, stored, nil, nil, t.TempDir())
	c := newClient(t, h)

	doc := storedDoc(t, db)
	d := firstDash(doc)
	bg := d["background"].(configdoc.Obj)
	if bg["inherit"] != true || bg["value"] != nil || bg["type"] != nil || bg["opacity"] != 0.8 {
		t.Errorf("dashboard background: %v (want what's behind it, its opacity kept)", bg)
	}
	tab := d["tabs"].([]any)[0].(configdoc.Obj)
	tabIcon, _ := tab["iconUrl"].(string)
	if !strings.HasPrefix(tabIcon, "/icons/") {
		t.Errorf("tab icon %q: want the copy in Your icons", tabIcon)
	}
	slides := tab["background"].(configdoc.Obj)["images"].([]any)
	if len(slides) != 1 || !strings.HasPrefix(fmt.Sprint(slides[0]), "/backgrounds/") || tab["background"].(configdoc.Obj)["type"] != "slideshow" {
		t.Errorf("slideshow %v: want the copy only, still a slideshow", tab["background"])
	}
	tile := firstTileOf(doc)
	if _, has := tile["iconUrl"]; has {
		t.Errorf("tile icon kept: %v", tile["iconUrl"])
	}
	if _, has := tile["icon"]; has {
		t.Errorf("the tile's leftover icon name was kept: %v (owner: HOPS's plain icon)", tile["icon"])
	}
	f := firstFolderOf(doc)
	if v, _ := f["background"].(configdoc.Obj)["value"].(string); !strings.HasPrefix(v, "/backgrounds/") {
		t.Errorf("folder background %v: want the copy (from //host)", f["background"])
	}
	if _, has := f["iconUrl"]; has {
		t.Errorf("folder icon kept: %v", f["iconUrl"])
	}
	if rev, _ := intRevision(d["revision"]); rev != 2 {
		t.Errorf("revision %d, want 2", rev)
	}
	noStoredValueHolds(t, r, db, site.hostPort())

	recs := removedList(t, c)
	if len(recs) != 1 {
		t.Fatalf("records: %v", recs)
	}
	rec := recs[0]
	if rec["event"] != "upgrade" || rec["removed"] != float64(3) || rec["copiedIcons"] != float64(1) || rec["copiedBackgrounds"] != float64(2) {
		t.Errorf("record: %v", rec)
	}
	if !strings.HasSuffix(fmt.Sprint(rec["at"]), "Z") {
		t.Errorf("at %v: want UTC with a Z", rec["at"])
	}
	if row := rowFor(t, rec, gone); row["why"] != "The site said this picture isn't there" || row["reason"] != whyMissing || row["picture"] != "background" {
		t.Errorf("gone: %v", row)
	}
	if row := rowFor(t, rec, page); !strings.HasPrefix(fmt.Sprint(row["why"]), "That address isn't a picture") || row["reason"] != whyNotPicture {
		t.Errorf("page: %v", row)
	} else if uses, _ := row["iconUses"].([]any); len(uses) != 1 || uses[0].(map[string]any)["kind"] != "tile" {
		t.Errorf("page's places: %v", row["iconUses"])
	}
	if row := rowFor(t, rec, g2); row["reason"] != whyMissing {
		t.Errorf("backslash form: %v (want fetched once, as written, and said)", row)
	}

	n := noticesWithPrefix(t, c, noticeRemovedPrefix)
	if len(n) != 1 {
		t.Fatalf("notices: %v", n)
	}
	link, _ := n[0]["link"].(map[string]any)
	if link["href"] != removedListHref || n[0]["level"] != "warning" || n[0]["sticky"] == true {
		t.Errorf("notice: %v", n[0])
	}
	txt := fmt.Sprint(n[0]["text"])
	for _, w := range []string{"When HOPS was updated", "copied 3 pictures", "Your icons › Uploads", "Your backgrounds › Uploads", "removed 3 pictures", "See which, where they were used and why:"} {
		if !strings.Contains(txt, w) {
			t.Errorf("notice text %q: want %q", txt, w)
		}
	}
	// Dismissible once read; the list stays.
	if code, _ := c.do("POST", "/api/notices/"+fmt.Sprint(n[0]["id"])+"/dismiss", nil); code != 200 {
		t.Errorf("dismiss: %d", code)
	}
	if len(noticesWithPrefix(t, c, noticeRemovedPrefix)) != 0 {
		t.Error("dismissed notice still shown")
	}
	if len(removedList(t, c)) != 1 {
		t.Error("the list went with the notice")
	}
}

// Never again by itself: a second start makes no request and changes nothing, however the first went.
func TestOutsidePass_SecondStartFetchesNothing(t *testing.T) {
	site := newPicSite(t)
	_, _, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/gone.png"), tabIcon: site.url("/sky.png")}), nil, nil, t.TempDir())
	hits := site.hits.Load()
	before := storedDocJSON(t, db)
	// Put an outside picture back by hand: the next start must leave it to Check database.
	doc := storedDoc(t, db)
	firstDash(doc)["iconUrl"] = site.url("/moon.png")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	restartRouter(t, db)
	if site.hits.Load() != hits {
		t.Fatalf("a later start fetched: %d → %d", hits, site.hits.Load())
	}
	if firstDash(storedDoc(t, db))["iconUrl"] != site.url("/moon.png") {
		t.Error("a later start changed the data")
	}
	_ = before
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM removed_pictures").Scan(&n); err != nil || n != 1 {
		t.Errorf("records after the second start: %d %v", n, err)
	}
}

// No network: each picture is removed with "Couldn't reach the site", and nothing is tried later.
func TestOutsidePass_NoNetworkRemovesAndNeverRetries(t *testing.T) {
	dead := closedAddr(t)
	_, h, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: dead + "/a.png", tileIcon: dead + "/b.png"}), nil, nil, t.TempDir())
	c := newClient(t, h)
	rec := removedList(t, c)[0]
	for _, a := range []string{dead + "/a.png", dead + "/b.png"} {
		if row := rowFor(t, rec, a); row["reason"] != whyUnreached || !strings.HasPrefix(fmt.Sprint(row["why"]), "Couldn't reach the site") {
			t.Errorf("%s: %v", a, row)
		}
	}
	if s, err := outsidePassState(db); err != nil || s != database.OutsidePicturesDone {
		t.Errorf("marker %q %v: want done (one try, even with no network)", s, err)
	}
}

// Out of time: what isn't copied by then is removed with "Ran out of time"; the start is bounded.
func TestOutsidePass_OutOfTime(t *testing.T) {
	site := newPicSite(t)
	oldBg, oldIcon := outsideBgBudget, outsideIconBudget
	outsideBgBudget, outsideIconBudget = 300*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { outsideBgBudget, outsideIconBudget = oldBg, oldIcon })
	start := time.Now()
	_, h, _ := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/slow.png"), tileIcon: site.url("/slow.png?b"), slides: []string{site.url("/slow.png?c")}}), nil, nil, t.TempDir())
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the start took %v", took)
	}
	rec := removedList(t, newClient(t, h))[0]
	if rec["removed"] != float64(3) {
		t.Fatalf("record: %v", rec)
	}
	for _, row := range rowsOf(rec) {
		if row["reason"] != whyTimeout || row["why"] != whyOutOfTime {
			t.Errorf("row: %v", row)
		}
	}
}

// Each fetch failure is said as what it is (R2).
func TestOutsidePass_ReasonsAreDistinct(t *testing.T) {
	cases := []struct {
		err  error
		kind string
		want string
	}{
		{&discovery.ImageFetchError{Status: 404, Reason: "x"}, whyMissing, "The site said this picture isn't there"},
		{&discovery.ImageFetchError{Status: 410, Reason: "x"}, whyMissing, "The site said this picture isn't there"},
		{&discovery.ImageFetchError{Status: 500, Reason: "the site answered with an error (HTTP 500 Internal Server Error)"}, whySiteError, "The site answered with an error instead of the picture"},
		{&discovery.ImageFetchError{NotPicture: true, Reason: "it is a web page, not a picture"}, whyNotPicture, "That address isn't a picture: it is a web page, not a picture"},
		{&discovery.ImageFetchError{TooLarge: true}, whyTooBig, "It is bigger than the largest icon file allowed (1 MB)"},
		{&discovery.ImageFetchError{Unreached: true, Reason: "the connection was refused"}, whyUnreached, "Couldn't reach the site: the connection was refused"},
	}
	for _, c := range cases {
		o := fetchFailure(c.err, uploadIcon.largest, 1<<20)
		if o.Kind != c.kind || o.Reason != c.want {
			t.Errorf("%+v: %q %q, want %q %q", c.err, o.Kind, o.Reason, c.kind, c.want)
		}
	}
}

// Zero found: no record, no notice, marked done.
func TestOutsidePass_NothingFoundSaysNothing(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if len(removedList(t, c)) != 0 || len(noticesWithPrefix(t, c, noticeRemovedPrefix)) != 0 {
		t.Error("a record or notice with nothing found")
	}
	if s, _ := outsidePassState(db); s != database.OutsidePicturesDone {
		t.Errorf("marker %q", s)
	}
}

// A restore: the restored data goes through the pass whatever its own marker says.
func TestOutsidePass_AfterRestore(t *testing.T) {
	site := newPicSite(t)
	_, _, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	doc := storedDoc(t, db)
	if len(doc["dashboards"].([]any)) == 0 {
		seed(t, db)
		doc = storedDoc(t, db)
	}
	firstDash(doc)["iconUrl"] = site.url("/gone.png")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	if err := database.MarkOutsidePicturesAfterRestore(db); err != nil {
		t.Fatal(err)
	}
	h := restartRouter(t, db)
	if _, has := firstDash(storedDoc(t, db))["iconUrl"]; has {
		t.Error("not removed after the restore")
	}
	recs := removedList(t, newClient(t, h))
	if len(recs) != 1 || recs[0]["event"] != "restore" {
		t.Fatalf("records: %v", recs)
	}
	n := noticesWithPrefix(t, newClient(t, h), noticeRemovedPrefix)
	if len(n) != 1 || !strings.Contains(fmt.Sprint(n[0]["text"]), "When a backup was restored") {
		t.Errorf("notice: %v", n)
	}
}

// All or nothing: a write that fails changes nothing (no copy kept, the backgrounds list as it was),
// says so in a notice, and the next start runs the pass again (the one re-run).
func TestOutsidePass_FailedWriteChangesNothing(t *testing.T) {
	site := newPicSite(t)
	stored := outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png"), tileIcon: site.url("/moon.png")})
	outsidePassBeforeCommit = func() error { return errors.New("disk full") }
	dir := t.TempDir()
	r, h, db := setupTestRouterCore(t, stored, nil, nil, dir)
	outsidePassBeforeCommit = nil
	if firstDash(storedDoc(t, db))["background"].(configdoc.Obj)["value"] != site.url("/sky.png") {
		t.Error("the dashboards changed")
	}
	if names := backgroundFileNames(t, r); len(names) != 0 {
		t.Errorf("copies kept: %v", names)
	}
	var icons int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url LIKE '/icons/addr-%'").Scan(&icons); err != nil || icons != 0 {
		t.Errorf("icon copies kept: %d %v", icons, err)
	}
	r.bgMu.Lock()
	data, _ := r.loadBackgroundData()
	r.bgMu.Unlock()
	for _, im := range data.Images {
		if strings.HasPrefix(im.URL, "/backgrounds/addr-") {
			t.Errorf("the backgrounds list kept a copy: %v", im)
		}
	}
	c := newClient(t, h)
	n := outsideNotice(t, c, noticeOutsideFailed)
	if n == nil || !strings.Contains(fmt.Sprint(n["text"]), "Nothing was changed") || n["sticky"] != true {
		t.Errorf("notice: %v", n)
	}
	if s, _ := outsidePassState(db); s != "tried-1:upgrade" {
		t.Errorf("marker %q: want the first try recorded, not done", s)
	}
	restartRouter(t, db)
	if v, _ := firstDash(storedDoc(t, db))["background"].(configdoc.Obj)["value"].(string); !strings.HasPrefix(v, "/backgrounds/") {
		t.Errorf("the next start didn't run it again: %v", v)
	}
}

// The icon library, the backgrounds list and the categories are covered too (G2, R1).
func TestOutsidePass_KeptOutsideTheDashboards(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	gone, sky := site.url("/gone.png"), site.url("/sky.png")
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('old-1', 'Old', '', ?, ?, 0)`, database.UploadsCategoryID, gone); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('c1', 'Mine', ?, 5, 0)`, "//"+site.hostPort()+"/gone.png"); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Lock()
	data, _ := r.loadBackgroundData()
	data.Images = append(data.Images, BackgroundImage{ID: "old", Name: "Old one", URL: gone, Category: uploadedBackgroundCategoryID, Source: "uploaded"})
	data.Categories = append(data.Categories, BackgroundCategory{ID: "mine", Name: "Mine", Icon: sky})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Unlock()
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", database.OutsidePicturesMarker); err != nil {
		t.Fatal(err)
	}
	r2, h := restartRouterInDir(t, db, dir)
	noStoredValueHolds(t, r2, db, site.hostPort())
	rec := removedList(t, newClient(t, h))[0]
	var lib, list bool
	for _, row := range rowsOf(rec) {
		if row["address"] != gone {
			continue
		}
		if uses, _ := row["iconUses"].([]any); len(uses) == 1 && uses[0].(map[string]any)["kind"] == useIconLibrary {
			lib = true
		}
		if uses, _ := row["backgroundUses"].([]any); len(uses) == 1 && uses[0].(map[string]any)["kind"] == useBackgroundLst {
			list = true
		}
	}
	if !lib || !list {
		t.Errorf("the icon library's and the backgrounds list's rows: %v", rec["rows"])
	}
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

// backgroundFileNames lists the files in the data folder's backgrounds folder.
func backgroundFileNames(t *testing.T, r *Router) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(r.config.DataDir, "backgrounds"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// An import: each outside picture, in any form (a //host icon was refused outright before), is copied
// in once or removed and listed, in the result right away and in the import's record, named by its file;
// passwords and keys never show in the list (R17). On the tables since phase 3.9 b12y: a HOPS 2 dashboard's own
// iconUrl isn't kept (nothing showed it; b12u), so the copied-in picture is a tile's; the //host address is tried as
// https first (answered "couldn't reach" here: httpsUnreachedFetch), then as http from the test's own server.
func TestOutsideImport_CopiesOrRemovesAndLists(t *testing.T) {
	site := newPicSite(t)
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	var asked []string
	r.importFetch = httpsUnreachedFetch(t, site, &asked)
	c := newClient(t, h)
	d := v2Dash("a1", "Added one", "/added")
	tab := d["tabs"].([]interface{})[0].(map[string]interface{})
	tab["iconUrl"] = "//" + site.hostPort() + "/gone.png"
	entries := tab["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})
	secret := "http://user:hunter2@" + site.hostPort() + "/gone.png?token=abc123"
	entries[0].(map[string]interface{})["iconUrl"] = secret
	entries[1].(map[string]interface{})["iconUrl"] = site.url("/sky.png")
	code, resp := c.importFile(v2File(d))
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	if !slices.Contains(asked, "https://"+site.hostPort()+"/gone.png") || !slices.Contains(asked, site.url("/gone.png")) {
		t.Errorf("the //host address wasn't tried as https, then http: %v", asked)
	}
	lines := fmt.Sprint(resp["notCarried"], resp["changes"])
	if !strings.Contains(lines, "(the website said it isn't there)") || !strings.Contains(lines, removedListPlace) {
		t.Errorf("result lines: %s", lines)
	}
	if strings.Contains(lines, "hunter2") || strings.Contains(lines, "abc123") {
		t.Errorf("a secret in the result: %s", lines)
	}
	if dump := tablesDump(t, storeDB); strings.Contains(dump, site.hostPort()) {
		t.Errorf("an outside picture stored: %s", dump)
	}
	recs := removedList(t, c)
	if len(recs) != 1 || recs[0]["event"] != "import" || recs[0]["file"] != "import.dat" || recs[0]["removed"] != float64(2) || recs[0]["copiedIcons"] != float64(1) {
		t.Fatalf("records: %v", recs)
	}
	b, _ := json.Marshal(recs)
	if strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "abc123") {
		t.Errorf("a secret in the list: %s", b)
	}
	n := keptNotices(t, c)
	if len(n) != 1 || !strings.Contains(fmt.Sprint(n[0]["text"]), `when "import.dat" was imported`) {
		t.Errorf("notice: %v", n)
	}
	// Deleting the list is the admin's choice; its notice goes with it.
	id := fmt.Sprint(recs[0]["id"])
	if code, _ := c.do("DELETE", "/api/pictures/removed/"+id, nil); code != 200 {
		t.Errorf("delete: %d", code)
	}
	if len(removedList(t, c)) != 0 || len(keptNotices(t, c)) != 0 {
		t.Errorf("still listed after delete: %v", keptNotices(t, c))
	}
	if code, _ := c.do("DELETE", "/api/pictures/removed/"+id, nil); code != 404 {
		t.Errorf("delete again: %d, want 404", code)
	}
}

// keptNotices are the stored notices saying some pictures couldn't be kept.
func keptNotices(t *testing.T, c *apiClient) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, n := range noticesWithPrefix(t, c, storedNoticePrefix) {
		if strings.Contains(fmt.Sprint(n["text"]), "couldn't be kept") {
			out = append(out, n)
		}
	}
	return out
}

// httpsUnreachedFetch answers every https address on the test's own site "couldn't reach" (contacting nothing), and
// fetches the rest through localSiteFetch (the test's own server on 127.0.0.1 only), recording each address asked.
func httpsUnreachedFetch(t *testing.T, site *picSite, asked *[]string) store.Fetch {
	t.Helper()
	local := localSiteFetch(t, site.srv, nil)
	return func(ctx context.Context, address string, w io.Writer) error {
		*asked = append(*asked, address)
		if strings.HasPrefix(address, "https://"+site.hostPort()+"/") {
			return &store.FetchFailed{Reason: "unreached", Detail: "no https in this test"}
		}
		return local(ctx, address, w)
	}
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

// Check database: outside pictures put in by hand are listed (its own part), and Remove them removes
// exactly those listed (by key, nothing fetched), with a record of its own; then "none found".
func TestOutsideCheck_FindsAndRemoves(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	doc := storedDoc(t, db)
	firstDash(doc)["iconUrl"] = "https://192.0.2.10/a.png"
	firstDash(doc)["background"] = configdoc.Obj{"type": "image", "value": "//192.0.2.10/b.png"}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	listed, total, err := r.checkOutsideForDatabase(context.Background())
	if err != nil || total != 2 || len(listed) != 2 {
		t.Fatalf("found: %v %d %v", listed, total, err)
	}
	var keys []string
	for _, l := range listed {
		keys = append(keys, l.(removedPicture).Key)
	}
	code, resp := c.do("POST", "/api/pictures/outside/remove", map[string]any{"keys": keys})
	if code != 200 || resp["removed"] != float64(2) {
		t.Fatalf("remove: %d %v", code, resp)
	}
	if strings.Contains(storedDocJSON(t, db), "192.0.2.10") {
		t.Error("still stored")
	}
	recs := removedList(t, c)
	if len(recs) != 1 || recs[0]["event"] != "check" || rowsOf(recs[0])[0]["reason"] != whyByCheck {
		t.Errorf("record: %v", recs)
	}
	if len(noticesWithPrefix(t, c, noticeRemovedPrefix)) != 0 {
		t.Error("a notice for the admin's own Remove them")
	}
	if _, total, err := r.checkOutsideForDatabase(context.Background()); err != nil || total != 0 {
		t.Errorf("after: %d %v", total, err)
	}
	// A key no longer there is counted, never a surprise.
	if code, resp := c.do("POST", "/api/pictures/outside/remove", map[string]any{"keys": keys}); code != 200 || resp["gone"] != float64(2) || resp["removed"] != float64(0) {
		t.Errorf("again: %d %v", code, resp)
	}
}

// Check database runs the outside-pictures part: "none found" is ok with nothing listed; it can't
// look, it is "couldn't check", never "none found".
func TestOutsideCheck_PartStates(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	if _, done := r.backupManager.StartCheck(r.db, true, database.CheckByButton); done != nil {
		<-done
	}
	last := r.backupManager.CheckStatus().Last
	var part *database.CheckPart
	for i := range last.Parts {
		if last.Parts[i].Part == database.PartOutside {
			part = &last.Parts[i]
		}
	}
	if part == nil || part.State != database.PartOK || len(part.Outside) != 0 {
		t.Fatalf("part: %+v", part)
	}
	r.backupManager.SetOutsideChecker(func(context.Context) ([]any, int, error) { return nil, 0, errors.New("disk read failed") })
	if _, done := r.backupManager.StartCheck(r.db, true, database.CheckByButton); done != nil {
		<-done
	}
	for _, p := range r.backupManager.CheckStatus().Last.Parts {
		if p.Part == database.PartOutside && (p.State != database.PartCouldnt || !strings.HasPrefix(p.Reason, "HOPS couldn't look for them")) {
			t.Errorf("couldn't check: %+v", p)
		}
	}
}

// Phase 3.12 b3c: on the tables, Check database's "Remove them" has nothing to remove (the tables hold only HOPS's
// own pictures, so the check never lists one from another site): the old route is refused in plain words, and the
// old copy of the data is never read or written by it.
func TestOutsideRemoveOnTheTablesIsRefusedAndLeavesTheOldCopy(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	const site = "https://pictures.example.com/a.png"
	if _, err := r.db.Exec(`UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', ?)`, site); err != nil {
		t.Fatal(err)
	}
	before := storedDocJSON(t, r.db)
	c := newClient(t, h)
	code, resp := c.do(http.MethodPost, "/api/pictures/outside/remove", map[string]any{"keys": []string{outsideKey("icon", site)}})
	if code != http.StatusConflict || errText(resp) != outsideNoneOnTables {
		t.Fatalf("Remove them on the tables: %d %v", code, resp)
	}
	if storedDocJSON(t, r.db) != before {
		t.Fatal("Remove them changed the old copy")
	}
}
