package api

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 155: a background that arrives as a web address is copied into HOPS by HOPS itself, through
// the From address fetcher. Every site here is the test's own server on loopback.

// bgSite serves /sky.png (a picture) and /gone.png (404 until fixed), counting each fetch.
type bgSite struct {
	srv   *httptest.Server
	hits  atomic.Int64
	mu    sync.Mutex
	fixed bool
}

func newBgSite(t *testing.T) *bgSite {
	t.Helper()
	s := &bgSite{}
	pic := solidPNG(t, color.RGBA{20, 90, 160, 255})
	mux := http.NewServeMux()
	mux.HandleFunc("/sky.png", func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	})
	mux.HandleFunc("/gone.png", func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		ok := s.fixed
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, nil)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(solidPNG(t, color.RGBA{200, 10, 10, 255}))
	})
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

func (s *bgSite) fix() { s.mu.Lock(); s.fixed = true; s.mu.Unlock() }

// refusedBg is an address the From address route refuses (link-local: cloud metadata); it is never
// connected to.
const refusedBg = "http://169.254.169.254/latest/meta-data/sky.png"

// backgroundFiles lists the files in the data folder's backgrounds folder.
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

// setWebBackgrounds gives the first dashboard a single-picture background and its first tab a
// slideshow, both web addresses.
func setWebBackgrounds(d configdoc.Obj, single string, slides ...string) {
	d["background"] = configdoc.Obj{"type": "image", "value": single}
	tabs, _ := d["tabs"].([]any)
	imgs := make([]any, len(slides))
	for i, s := range slides {
		imgs[i] = s
	}
	tabs[0].(configdoc.Obj)["background"] = configdoc.Obj{"type": "slideshow", "images": imgs}
}

func firstDash(doc configdoc.Obj) configdoc.Obj {
	return doc["dashboards"].([]any)[0].(configdoc.Obj)
}

func noticeText(t *testing.T, c *apiClient, id string) string {
	t.Helper()
	code, cfg := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatalf("config: %d", code)
	}
	ns, _ := cfg["notices"].([]any)
	for _, n := range ns {
		if m, _ := n.(map[string]any); m["id"] == id {
			return m["text"].(string)
		}
	}
	return ""
}

// Import: a web-address background is copied in; one that fails is listed per background in plain
// words and the import still succeeds; a refused address is listed and never fetched; the same
// address twice is one copy.
func TestBackgroundWebCopy_Import(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	sky, gone := site.srv.URL+"/sky.png", site.srv.URL+"/gone.png"

	var env map[string]any
	if err := json.Unmarshal(c.export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := configdoc.Obj(env["config"].(map[string]any))
	setWebBackgrounds(firstDash(cfg), sky, sky, gone, refusedBg)
	file, _ := json.Marshal(env)

	code, resp := c.importFile(file)
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	lines := fmt.Sprint(resp["notCarried"])
	for _, want := range []string{
		fmt.Sprintf(`Background for "Tab" (%s): couldn't copy it into HOPS (the site answered with an error (HTTP 404 Not Found)). It is still shown from that site; Try again on Settings › Backgrounds.`, gone),
		fmt.Sprintf(`Background for "Tab" (%s): couldn't copy it into HOPS (HOPS does not connect to that kind of address).`, refusedBg),
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("import result lacks\n  %s\ngot %s", want, lines)
		}
	}
	if strings.Contains(lines, sky+")") {
		t.Errorf("the copied background is listed as failed: %s", lines)
	}
	// One copy for the address used twice, fetched once.
	if files := backgroundFileNames(t, r); len(files) != 1 || !strings.HasPrefix(files[0], "addr-") {
		t.Fatalf("background files: %v", files)
	}
	if n := site.hits.Load(); n != 2 { // sky once, gone once; the refused one never
		t.Errorf("fetches: %d, want 2", n)
	}
	doc := storedDoc(t, db)
	dashes := doc["dashboards"].([]any)
	imp := dashes[len(dashes)-1].(configdoc.Obj)
	copyURL := "/backgrounds/" + backgroundFileNames(t, r)[0]
	if v := imp["background"].(configdoc.Obj)["value"]; v != copyURL {
		t.Errorf("dashboard background: %v, want %s", v, copyURL)
	}
	imgs := imp["tabs"].([]any)[0].(configdoc.Obj)["background"].(configdoc.Obj)["images"].([]any)
	if imgs[0] != copyURL || imgs[1] != gone || imgs[2] != refusedBg {
		t.Errorf("slideshow: %v", imgs)
	}
	// Remembered: the notice counts them, and Settings › Backgrounds lists them with why.
	if txt := noticeText(t, c, noticeBgCopy); !strings.Contains(txt, "2 backgrounds couldn't be copied (see Settings › Backgrounds") {
		t.Errorf("notice: %q", txt)
	}
	code, list := c.do("GET", "/api/backgrounds/web-addresses", nil)
	if code != 200 || !strings.Contains(fmt.Sprint(list["addresses"]), "HTTP 404 Not Found") {
		t.Errorf("web addresses: %d %v", code, list)
	}
	// The added copy is one of Your backgrounds, in Uploads, named after the address.
	_, bl := c.do("GET", "/api/backgrounds", nil)
	if s := fmt.Sprint(bl); !strings.Contains(s, "name:sky") || !strings.Contains(s, "category:uploaded") {
		t.Errorf("list: %s", s)
	}
}

// webDoc is a stored v3 document whose dashboard (named "First") has a web-address background and
// whose first tab has a slideshow of web addresses.
func webDoc(t *testing.T, single string, slides ...string) string {
	t.Helper()
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	setWebBackgrounds(firstDash(doc), single, slides...)
	b, _ := json.Marshal(doc)
	return string(b)
}

// The upgrade pass runs in NewRouter, before HOPS serves a page: by the time the router exists the
// stored dashboards already use the copies, the dashboard has a new revision, and the notice says
// what was copied and what couldn't be.
func TestBackgroundWebCopy_UpgradeRunsBeforeServing(t *testing.T) {
	site := newBgSite(t)
	sky, gone := site.srv.URL+"/sky.png", site.srv.URL+"/gone.png"
	stored := webDoc(t, sky, sky, gone)
	r, h, db := setupTestRouterCore(t, stored, nil, nil, t.TempDir())

	// No request has been served yet.
	d := firstDash(storedDoc(t, db))
	v, _ := d["background"].(configdoc.Obj)["value"].(string)
	if !strings.HasPrefix(v, "/backgrounds/addr-") {
		t.Fatalf("not copied before serving: %v", v)
	}
	imgs := d["tabs"].([]any)[0].(configdoc.Obj)["background"].(configdoc.Obj)["images"].([]any)
	if imgs[0] != v || imgs[1] != gone {
		t.Errorf("slideshow: %v", imgs)
	}
	if rev, _ := intRevision(d["revision"]); rev != 2 {
		t.Errorf("revision %d, want 2 (changed by the upgrade)", rev)
	}
	rec, err := loadBgCopyRecord(db)
	if err != nil || !rec.Done || rec.Copied != 1 || rec.Failed[gone].Reason != "the site answered with an error (HTTP 404 Not Found)" {
		t.Fatalf("record: %+v %v", rec, err)
	}
	c := newClient(t, h)
	want := "Copied 1 background into HOPS from other sites when HOPS was updated; 1 background couldn't be copied (see Settings › Backgrounds, which says why, with Try again). Until then it is still shown from its own site and won't show with no internet."
	if txt := noticeText(t, c, noticeBgCopy); txt != want {
		t.Errorf("notice:\n got %q\nwant %q", txt, want)
	}
	_ = r
}

// Marked done, the pass never runs again (the next start does nothing, fetches nothing), even for
// the one that failed: only Try again fetches it, and once it is copied the warning goes and the
// dismissible "copied" notice is left.
func TestBackgroundWebCopy_DoneOnceThenOnlyTryAgain(t *testing.T) {
	site := newBgSite(t)
	gone := site.srv.URL + "/gone.png"
	r, h, db := setupTestRouterCore(t, webDoc(t, site.srv.URL+"/sky.png", gone), nil, nil, t.TempDir())
	c := newClient(t, h)
	hits := site.hits.Load()
	rev, _ := intRevision(firstDash(storedDoc(t, db))["revision"])

	// The next start: nothing.
	if res := r.upgradeBackgroundCopy(); res.Ran || len(res.Copied)+len(res.Failed) != 0 || site.hits.Load() != hits {
		t.Fatalf("the pass ran again: %+v (fetches %d → %d)", res, hits, site.hits.Load())
	}
	if again, _ := intRevision(firstDash(storedDoc(t, db))["revision"]); again != rev {
		t.Errorf("revision changed: %d → %d", rev, again)
	}

	// Try again, the site fixed.
	site.fix()
	code, resp := c.do("POST", "/api/backgrounds/web-addresses", map[string]any{"urls": []string{gone}})
	copied, _ := resp["copied"].(map[string]any)
	if code != 200 || copied[gone] == nil {
		t.Fatalf("try again: %d %v", code, resp)
	}
	imgs := firstDash(storedDoc(t, db))["tabs"].([]any)[0].(configdoc.Obj)["background"].(configdoc.Obj)["images"].([]any)
	if imgs[0] != copied[gone] {
		t.Errorf("slideshow: %v", imgs)
	}
	if txt := noticeText(t, c, noticeBgCopy); txt != "" {
		t.Errorf("warning still shown: %q", txt)
	}
	if txt := noticeText(t, c, noticeBgCopyDone); txt != "Copied 1 background into HOPS from other sites when HOPS was updated: they are in Your backgrounds (Uploads) and now show with no internet." {
		t.Errorf("copied notice: %q", txt)
	}
	if code, _ := c.do("POST", "/api/notices/"+noticeBgCopyDone+"/dismiss", nil); code != 200 {
		t.Errorf("dismiss: %d", code)
	}
	if txt := noticeText(t, c, noticeBgCopyDone); txt != "" {
		t.Errorf("dismissed notice still shown: %q", txt)
	}
	if _, list := c.do("GET", "/api/backgrounds/web-addresses", nil); fmt.Sprint(list["addresses"]) != "[]" {
		t.Errorf("still listed: %v", list)
	}
}

// The time cap holds: a site that never answers can't hold the upgrade up past bgUpgradeBudget; it
// counts as failed, with why, and the pass is still marked done.
func TestBackgroundWebCopy_UpgradeTimeCap(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-req.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release); slow.Close() })
	old := bgUpgradeBudget
	bgUpgradeBudget = 300 * time.Millisecond
	t.Cleanup(func() { bgUpgradeBudget = old })

	start := time.Now()
	_, _, db := setupTestRouterCore(t, webDoc(t, slow.URL+"/a.png", slow.URL+"/b.png", slow.URL+"/c.png"), nil, nil, t.TempDir())
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the start took %v; the cap is %v", took, bgUpgradeBudget)
	}
	rec, err := loadBgCopyRecord(db)
	if err != nil || !rec.Done || len(rec.Failed) != 3 {
		t.Fatalf("record: %+v %v", rec, err)
	}
	for a, f := range rec.Failed {
		if f.Reason != bgOutOfTime {
			t.Errorf("%s: %q", a, f.Reason)
		}
	}
}

// A dashboard open in edit mode is left to its editor; Try again still gives its form the copy.
func TestBackgroundWebCopy_LeavesEditedDashboard(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	seed(t, db)
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	doc := storedDoc(t, db)
	setWebBackgrounds(firstDash(doc), sky, sky)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	id := firstDash(doc)["id"].(string)
	now := r.leases.now()
	r.leases.mu.Lock()
	r.leases.m[id] = &editLease{token: "t", session: "s", since: now, lastSeen: now, lastActive: now}
	r.leases.mu.Unlock()
	res, busy, err := r.tryAgainBackgroundCopy(context.Background(), []string{sky})
	if err != nil || busy || len(res.Copied) != 1 {
		t.Fatalf("try again: %+v %v %v", res, busy, err)
	}
	if v := firstDash(storedDoc(t, db))["background"].(configdoc.Obj)["value"]; v != sky {
		t.Errorf("an edited dashboard was changed: %v", v)
	}
}

func TestNameFromBackgroundAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://img.example.com/photos/Mountain%20Lake.jpg?w=2000": "Mountain Lake",
		"https://img.example.com/":                                  "img.example.com",
		"https://img.example.com":                                   "img.example.com",
	} {
		if got := nameFromBackgroundAddress(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
