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
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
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
		fmt.Sprintf(`Background for "Tab" (%s): couldn't copy it into HOPS (the site answered with an error (HTTP 404 Not Found)). It shows only the colour behind it until a copy works; Retry on Settings › Backgrounds.`, gone),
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
	if txt := noticeText(t, c, noticePictureCopy); !strings.Contains(txt, "2 pictures couldn't be copied (backgrounds: 2, see Settings › Backgrounds), each with why and Retry.") {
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
	want := "Copied 1 picture into HOPS from other sites when HOPS was updated; 1 picture couldn't be copied (backgrounds: 1, see Settings › Backgrounds), each with why and Retry. Until then a background shows only the colour behind it: HOPS never loads a picture from another site."
	if txt := noticeText(t, c, noticePictureCopy); txt != want {
		t.Errorf("notice:\n got %q\nwant %q", txt, want)
	}
	_ = r
}

// Marked done, the pass never runs again (the next start does nothing, fetches nothing), even for
// the one that failed: only Retry fetches it, and once it is copied the warning goes and the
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

	// Retry, the site fixed.
	site.fix()
	code, resp := c.do("POST", "/api/backgrounds/web-addresses", map[string]any{"url": gone})
	copied, _ := resp["copied"].(map[string]any)
	if code != 200 || copied[gone] == nil {
		t.Fatalf("try again: %d %v", code, resp)
	}
	imgs := firstDash(storedDoc(t, db))["tabs"].([]any)[0].(configdoc.Obj)["background"].(configdoc.Obj)["images"].([]any)
	if imgs[0] != copied[gone] {
		t.Errorf("slideshow: %v", imgs)
	}
	if txt := noticeText(t, c, noticePictureCopy); txt != "" {
		t.Errorf("warning still shown: %q", txt)
	}
	if txt := noticeText(t, c, noticePictureCopyDone); txt != "Copied 1 picture into HOPS from other sites when HOPS was updated (backgrounds: 1): they are in Your backgrounds (Uploads) and now show with no internet." {
		t.Errorf("copied notice: %q", txt)
	}
	if code, _ := c.do("POST", "/api/notices/"+noticePictureCopyDone+"/dismiss", nil); code != 200 {
		t.Errorf("dismiss: %d", code)
	}
	if txt := noticeText(t, c, noticePictureCopyDone); txt != "" {
		t.Errorf("dismissed notice still shown: %q", txt)
	}
	if _, list := c.do("GET", "/api/backgrounds/web-addresses", nil); fmt.Sprint(list["addresses"]) != "[]" {
		t.Errorf("still listed: %v", list)
	}
}

// The time cap holds: a site that never answers can't hold the upgrade up past bgUpgradeBudget; it
// counts as failed, with why, and the pass is marked done (a hanging site is an answer: rulings).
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
	// A site that accepts the connection and hangs is an answer (failed), not "no network": done.
	if err != nil || !rec.Done || rec.NetworkDown || len(rec.Failed) != 3 {
		t.Fatalf("record: %+v %v", rec, err)
	}
	for a, f := range rec.Failed {
		if f.Reason != bgOutOfTime {
			t.Errorf("%s: %q", a, f.Reason)
		}
	}
}

// A dashboard open in edit mode is left to its editor; Retry still gives its form the copy.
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
	res, busy, err := r.tryAgainBackgroundCopy(context.Background(), sky)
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

// Fix round 1, I1: a dashboard the admin chose to skip is never fetched from, copied or listed.
func TestBackgroundWebCopy_ImportSkipsSkippedDashboards(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	skipped, added := v2Dash("s1", "Skipped one", "/skipped"), v2Dash("a1", "Added one", "/added")
	skipped["background"] = map[string]any{"type": "image", "value": site.srv.URL + "/gone.png"}
	added["background"] = map[string]any{"type": "image", "value": site.srv.URL + "/sky.png"}
	code, res := c.importFileWith(v2File(skipped, added), map[string]string{"choices": `["skip","add"]`, "targets": `["",""]`})
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	if n := site.hits.Load(); n != 1 {
		t.Errorf("fetches: %d, want 1 (the skipped dashboard's picture never fetched)", n)
	}
	if strings.Contains(fmt.Sprint(res["notCarried"]), "gone.png") {
		t.Errorf("the skipped dashboard's picture is listed: %v", res["notCarried"])
	}
	if rec, _ := loadBgCopyRecord(db); len(rec.Failed) != 0 {
		t.Errorf("recorded: %v", rec.Failed)
	}
}

// Fix round 1, I2: copying always fits in the server's reply time. With no time left (a 5 s reply
// time) nothing is fetched; each picture is listed with why, the import still succeeds, and Try
// again answers at once with the same reason (never a bare network error).
func TestBackgroundWebCopy_ReplyTimeTooShort(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	r.inUse[settings.KeyHTTPWriteTimeoutSeconds] = "5"
	site := newBgSite(t)
	d := v2Dash("a1", "Added one", "/added")
	d["background"] = map[string]any{"type": "image", "value": site.srv.URL + "/sky.png"}
	code, res := c.importFile(v2File(d))
	if code != 200 || res["success"] != true {
		t.Fatalf("import: %d %v", code, res)
	}
	if !strings.Contains(fmt.Sprint(res["notCarried"]), noReplyTime) || site.hits.Load() != 0 {
		t.Errorf("result %v, fetches %d", res["notCarried"], site.hits.Load())
	}
	code, tr := c.do("POST", "/api/backgrounds/web-addresses", map[string]any{"url": site.srv.URL + "/sky.png"})
	if failed, _ := tr["failed"].(map[string]any); code != 200 || failed[site.srv.URL+"/sky.png"] != noReplyTime {
		t.Errorf("try again: %d %v", code, tr)
	}
	if got := r.copyReplyBudget(); got != 0 {
		t.Errorf("budget %v", got)
	}
	r.inUse[settings.KeyHTTPWriteTimeoutSeconds] = "120"
	if got := r.copyReplyBudget(); got != copyReplyCap {
		t.Errorf("budget %v, want %v", got, copyReplyCap)
	}
	r.inUse[settings.KeyHTTPWriteTimeoutSeconds] = "25"
	if got := r.copyReplyBudget(); got != 15*time.Second {
		t.Errorf("budget %v, want 15s", got)
	}
}

// Fix round 1, I3: the preview says how many pictures will be copied in.
func TestBackgroundWebCopy_PreviewCounts(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	d := v2Dash("a1", "Added one", "/added")
	d["background"] = map[string]any{"type": "slideshow", "images": []any{"https://a.example.invalid/1.jpg", "https://a.example.invalid/2.jpg", "/presets/network-grid.jpg"}}
	code, prev := c.importFileWith(v2File(d), map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	if ci, _ := prev["copyIn"].(map[string]any); ci["backgrounds"] != float64(2) {
		t.Errorf("copyIn: %v", prev["copyIn"])
	}
}

// Fix round 1, M1: the copies an import made are removed if it isn't saved; a picture that was
// already one of Your backgrounds (created false) is never in that list.
func TestBackgroundWebCopy_RemoveCreated(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	site := newBgSite(t)
	first := r.copyBackgroundIn(context.Background(), site.srv.URL+"/sky.png")
	again := r.copyBackgroundIn(context.Background(), site.srv.URL+"/sky.png")
	if !first.Created || again.Created || again.URL != first.URL {
		t.Fatalf("first %+v again %+v", first, again)
	}
	r.removeCreatedBackgrounds([]string{first.URL})
	if files := backgroundFileNames(t, r); len(files) != 0 {
		t.Errorf("files left: %v", files)
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	for _, im := range data.Images {
		if im.URL == first.URL {
			t.Errorf("record left: %v", im)
		}
	}
}

// Fix round 1, M4: HOPS 2 data with a web-address background goes through the v2→v3 conversion and
// then the pass, before serving.
func TestBackgroundWebCopy_HOPS2DataUpgraded(t *testing.T) {
	site := newBgSite(t)
	d := v2Dash("old", "Old home", "/old")
	d["background"] = map[string]any{"type": "image", "value": site.srv.URL + "/sky.png"}
	_, _, db := setupTestRouterCore(t, string(v2File(d)), nil, nil, t.TempDir())
	v, _ := firstDash(storedDoc(t, db))["background"].(configdoc.Obj)["value"].(string)
	if !strings.HasPrefix(v, "/backgrounds/addr-") {
		t.Fatalf("HOPS 2 background not copied: %q", v)
	}
	if rec, _ := loadBgCopyRecord(db); !rec.Done || rec.Copied != 1 {
		t.Errorf("record %+v", rec)
	}
}

// Fix round 1, M4: a pass killed after it saved copies but before it committed isn't done; the rerun
// copies again with no duplicate (the same picture is the same background).
func TestBackgroundWebCopy_KilledPassRerunsWithoutDuplicates(t *testing.T) {
	site := newBgSite(t)
	r, _, db := setupTestRouterCore(t, webDoc(t, site.srv.URL+"/sky.png"), nil, nil, t.TempDir())
	// Undo the commit: the dashboards and the record as before the pass; the copy stays on disk,
	// as after a kill between the fetch and the commit.
	if err := configdoc.Save(db, func() configdoc.Obj {
		var d configdoc.Obj
		_ = json.Unmarshal([]byte(webDoc(t, site.srv.URL+"/sky.png")), &d)
		return d
	}()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", bgCopyMarker); err != nil {
		t.Fatal(err)
	}
	if res := r.upgradeBackgroundCopy(); !res.Ran || len(res.Copied) != 1 {
		t.Fatalf("rerun: %+v", res)
	}
	if files := backgroundFileNames(t, r); len(files) != 1 {
		t.Errorf("files: %v, want one copy", files)
	}
	data, _ := r.loadBackgroundData()
	n := 0
	for _, im := range data.Images {
		if strings.HasPrefix(im.ID, "addr-") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d records, want 1", n)
	}
}

// Fix round 1, M4: never more than bgCopyWorkers fetches at once.
func TestBackgroundWebCopy_FourAtATime(t *testing.T) {
	var now, peak atomic.Int64
	pic := solidPNG(t, color.Black)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := now.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		now.Add(-1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	}))
	t.Cleanup(srv.Close)
	var addrs []string
	for i := 0; i < 12; i++ {
		addrs = append(addrs, fmt.Sprintf("%s/p%d.png", srv.URL, i))
	}
	b := copyEach(context.Background(), addrs, func(ctx context.Context, a string) copyOutcome {
		resp, err := http.Get(a) // the test's own loopback server
		if err != nil {
			return copyOutcome{Reason: err.Error()}
		}
		resp.Body.Close()
		return copyOutcome{URL: "/x"}
	})
	if len(b.Copied) != 12 || peak.Load() > bgCopyWorkers || peak.Load() < 2 {
		t.Errorf("copied %d, peak %d (cap %d)", len(b.Copied), peak.Load(), bgCopyWorkers)
	}
}

// Fix round 1, M8: when nothing answered at all (no network at boot), the pass isn't marked done,
// the notice says the network wasn't reachable, and the next start runs it again.
func TestBackgroundWebCopy_NetworkDownNotDone(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	dead := closed.URL
	closed.Close() // nothing listens there now: connection refused
	r, h, db := setupTestRouterCore(t, webDoc(t, dead+"/a.png", dead+"/b.png"), nil, nil, t.TempDir())
	rec, _ := loadBgCopyRecord(db)
	if rec.Done || !rec.NetworkDown || len(rec.Failed) != 2 {
		t.Fatalf("record %+v", rec)
	}
	c := newClient(t, h)
	if txt := noticeText(t, c, noticePictureCopy); !strings.HasPrefix(txt, "When HOPS was updated it couldn't reach the network, so it couldn't copy 2 pictures from other sites into HOPS (backgrounds: 2, see Settings › Backgrounds). It tries again when it next starts (at up to 3 starts in all), or use Retry there.") {
		t.Errorf("notice: %q", txt)
	}
	if res := r.upgradeBackgroundCopy(); !res.Ran {
		t.Errorf("the next start didn't run it again: %+v", res)
	}
	// One real answer (an error page) is enough to mark it done.
	site := newBgSite(t)
	doc := storedDoc(t, db)
	setWebBackgrounds(firstDash(doc), site.srv.URL+"/gone.png", dead+"/b.png")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	r.upgradeBackgroundCopy()
	if rec, _ := loadBgCopyRecord(db); !rec.Done || rec.NetworkDown {
		t.Errorf("record %+v, want done", rec)
	}
}

// Rulings: a pass that reaches no network is tried at no more than 3 starts; then it is marked done,
// with each picture marked, and the notice says HOPS stopped trying by itself.
func TestBackgroundWebCopy_NetworkDownAtMostThreeStarts(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	dead := closed.URL
	closed.Close()
	r, h, db := setupTestRouterCore(t, webDoc(t, dead+"/a.png"), nil, nil, t.TempDir()) // start 1
	if res := r.upgradeBackgroundCopy(); !res.Ran {                                     // start 2
		t.Fatal("start 2 didn't run")
	}
	if rec, _ := loadBgCopyRecord(db); rec.Done || rec.Attempts != 2 {
		t.Fatalf("after 2 starts: %+v", rec)
	}
	r.upgradeBackgroundCopy() // start 3
	rec, _ := loadBgCopyRecord(db)
	if !rec.Done || !rec.NetworkDown || rec.Attempts != 3 || len(rec.Failed) != 1 {
		t.Fatalf("after 3 starts: %+v", rec)
	}
	if res := r.upgradeBackgroundCopy(); res.Ran { // start 4: nothing
		t.Errorf("start 4 ran: %+v", res)
	}
	if txt := noticeText(t, newClient(t, h), noticePictureCopy); !strings.HasPrefix(txt, "When HOPS was updated it couldn't reach the network at 3 starts, so it has stopped trying by itself: 1 picture couldn't be copied into HOPS (backgrounds: 1, see Settings › Backgrounds). Use Retry there once the network is up.") {
		t.Errorf("notice: %q", txt)
	}
}

// Fix round 2, M5: addresses not tried because the time ran out are not answers: with none tried at
// all the pass isn't marked done.
func TestBackgroundWebCopy_NotTriedIsNoAnswer(t *testing.T) {
	site := newBgSite(t)
	old := bgUpgradeBudget
	bgUpgradeBudget = time.Nanosecond
	t.Cleanup(func() { bgUpgradeBudget = old })
	_, _, db := setupTestRouterCore(t, webDoc(t, site.srv.URL+"/sky.png", site.srv.URL+"/gone.png"), nil, nil, t.TempDir())
	rec, _ := loadBgCopyRecord(db)
	if rec.Done || !rec.NetworkDown || rec.Attempts != 1 || site.hits.Load() != 0 {
		t.Fatalf("record %+v, fetches %d", rec, site.hits.Load())
	}
}

// Fix round 2, M5: after HOPS stopped trying by itself, a Retry that gets a real answer clears the
// "stopped trying" words.
func TestBackgroundWebCopy_GaveUpClearsAfterARealAnswer(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	dead := closed.URL
	closed.Close()
	r, h, db := setupTestRouterCore(t, webDoc(t, dead+"/a.png"), nil, nil, t.TempDir())
	r.upgradeBackgroundCopy()
	r.upgradeBackgroundCopy()
	c := newClient(t, h)
	if txt := noticeText(t, c, noticePictureCopy); !strings.Contains(txt, "stopped trying by itself") {
		t.Fatalf("notice: %q", txt)
	}
	site := newBgSite(t)
	if code, _ := c.do("POST", "/api/backgrounds/web-addresses", map[string]any{"url": site.srv.URL + "/gone.png"}); code != 200 {
		t.Fatal(code)
	}
	if rec, _ := loadBgCopyRecord(db); rec.NetworkDown {
		t.Errorf("record still says no network: %+v", rec)
	}
	if txt := noticeText(t, c, noticePictureCopy); strings.Contains(txt, "stopped trying") || !strings.Contains(txt, "1 picture couldn't be copied (backgrounds: 1") {
		t.Errorf("notice: %q", txt)
	}
}

// Fix round 2, M2: a damaged copy record is said, the page still lists every address (each with
// "why isn't known"), the upgrade doesn't run by itself, and a Retry writes a sound record.
func TestBackgroundWebCopy_DamagedRecord(t *testing.T) {
	site := newBgSite(t)
	r, h, db := setupTestRouterCore(t, webDoc(t, site.srv.URL+"/gone.png"), nil, nil, t.TempDir())
	if _, err := db.Exec("UPDATE once_markers SET state = '{not json' WHERE name = ?", bgCopyMarker); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, h)
	if txt := noticeText(t, c, noticePictureCopy); !strings.Contains(txt, "record of which backgrounds it couldn't copy into HOPS was damaged") {
		t.Errorf("notice: %q", txt)
	}
	code, list := c.do("GET", "/api/backgrounds/web-addresses", nil)
	if code != 200 || !strings.Contains(fmt.Sprint(list["addresses"]), damagedWhy) {
		t.Errorf("list: %d %v", code, list)
	}
	if res := r.upgradeBackgroundCopy(); res.Ran {
		t.Errorf("the pass ran by itself on a damaged record")
	}
	c.do("POST", "/api/backgrounds/web-addresses", map[string]any{"url": site.srv.URL + "/gone.png"})
	if _, err := loadBgCopyRecord(db); err != nil {
		t.Errorf("record still damaged: %v", err)
	}
}
