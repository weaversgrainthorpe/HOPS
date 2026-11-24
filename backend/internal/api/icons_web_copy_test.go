package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 156: an icon that arrives as a web address is copied into Your icons by HOPS itself, through
// the icon From address fetcher. Every site here is the test's own server on loopback (newBgSite:
// /sky.png a picture, /gone.png a 404 until fixed).

// setWebIcons gives the first dashboard's first tab and first tile web-address icons.
func setWebIcons(d configdoc.Obj, tabIcon, tileIcon string) {
	d["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"] = tabIcon
	done := false
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if !done && n["kind"] == "tile" {
			n["iconUrl"] = tileIcon
			done = true
		}
		return true
	})
}

func firstTileIcon(doc configdoc.Obj) string {
	var out string
	configdoc.Walk(configdoc.Obj{"dashboards": []any{firstDash(doc)}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if out == "" && n["kind"] == "tile" {
			out, _ = n["iconUrl"].(string)
		}
		return true
	})
	return out
}

func webIconDoc(t *testing.T, tabIcon, tileIcon string) string {
	t.Helper()
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	setWebIcons(firstDash(doc), tabIcon, tileIcon)
	b, _ := json.Marshal(doc)
	return string(b)
}

// Import: copied into Your icons (Uploads, named after the address); a failed fetch is a line and
// the import succeeds; a refused address is reported and never fetched; the same address twice is
// one copy and one fetch.
func TestIconWebCopy_Import(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	gone := site.srv.URL + "/gone.png"

	var env map[string]any
	if err := json.Unmarshal(c.export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := configdoc.Obj(env["config"].(map[string]any))
	d := firstDash(cfg)
	setWebIcons(d, sky, sky)
	d["iconUrl"] = gone
	file, _ := json.Marshal(env)
	code, resp := c.importFile(file)
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	lines := fmt.Sprint(resp["notCarried"])
	for _, want := range []string{
		fmt.Sprintf("(%s): couldn't copy it into HOPS (the site answered with an error (HTTP 404 Not Found)). It is still shown from that site; Try again on Settings › Icons.", gone),
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("result lacks %q\ngot %s", want, lines)
		}
	}
	if n := site.hits.Load(); n != 2 {
		t.Errorf("fetches: %d, want 2 (sky once, gone once, the refused one never)", n)
	}
	doc := storedDoc(t, db)
	dashes := doc["dashboards"].([]any)
	imp := dashes[len(dashes)-1].(configdoc.Obj)
	tabIcon, _ := imp["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string)
	if !strings.HasPrefix(tabIcon, "/icons/addr-") || firstTileIcon(configdoc.Obj{"dashboards": []any{imp}}) != tabIcon {
		t.Errorf("tab %q / tile %q: want one copy in Your icons", tabIcon, firstTileIcon(configdoc.Obj{"dashboards": []any{imp}}))
	}
	var name, cat string
	if err := db.QueryRow("SELECT name, category_id FROM icons WHERE image_url = ?", tabIcon).Scan(&name, &cat); err != nil || name != "sky" || cat != "uploads" {
		t.Errorf("icon row: %q %q %v", name, cat, err)
	}
	if txt := noticeText(t, c, noticeIconCopy); !strings.Contains(txt, "1 icon couldn't be copied (see Settings › Icons") {
		t.Errorf("notice: %q", txt)
	}
}

// The upgrade pass runs before serving, is marked done and never runs again; its notice has both
// counts; Try again copies a failed one.
func TestIconWebCopy_UpgradeOnceAndTryAgain(t *testing.T) {
	site := newBgSite(t)
	sky, gone := site.srv.URL+"/sky.png", site.srv.URL+"/gone.png"
	r, h, db := setupTestRouterCore(t, webIconDoc(t, sky, gone), nil, nil, t.TempDir())

	doc := storedDoc(t, db)
	tab, _ := firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string)
	if !strings.HasPrefix(tab, "/icons/addr-") || firstTileIcon(doc) != gone {
		t.Fatalf("before serving: tab %q, tile %q", tab, firstTileIcon(doc))
	}
	if rev, _ := intRevision(firstDash(doc)["revision"]); rev != 2 {
		t.Errorf("revision %d, want 2", rev)
	}
	c := newClient(t, h)
	want := "Copied 1 icon into HOPS from other sites when HOPS was updated; 1 icon couldn't be copied (see Settings › Icons, which says why, with Try again). Until then it is still shown from its own site and won't show with no internet."
	if txt := noticeText(t, c, noticeIconCopy); txt != want {
		t.Errorf("notice:\n got %q\nwant %q", txt, want)
	}
	hits := site.hits.Load()
	if res := r.upgradeIconCopy(); res.Ran || site.hits.Load() != hits {
		t.Fatalf("ran again: %+v", res)
	}
	site.fix()
	code, resp := c.do("POST", "/api/icons/web-addresses", map[string]any{"url": gone})
	copied, _ := resp["copied"].(map[string]any)
	if code != 200 || copied[gone] == nil {
		t.Fatalf("try again: %d %v", code, resp)
	}
	if got := firstTileIcon(storedDoc(t, db)); got != copied[gone] {
		t.Errorf("tile icon %q, want %v", got, copied[gone])
	}
	if txt := noticeText(t, c, noticeIconCopy); txt != "" {
		t.Errorf("warning still shown: %q", txt)
	}
	if txt := noticeText(t, c, noticeIconCopyDone); !strings.HasPrefix(txt, "Copied 1 icon into HOPS from other sites") {
		t.Errorf("copied notice: %q", txt)
	}
	if _, list := c.do("GET", "/api/icons/web-addresses", nil); fmt.Sprint(list["addresses"]) != "[]" {
		t.Errorf("still listed: %v", list)
	}
}

// The icons' own time cap holds against a site that never answers.
func TestIconWebCopy_UpgradeTimeCap(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-req.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release); slow.Close() })
	old := iconUpgradeBudget
	iconUpgradeBudget = 300 * time.Millisecond
	t.Cleanup(func() { iconUpgradeBudget = old })
	start := time.Now()
	_, _, db := setupTestRouterCore(t, webIconDoc(t, slow.URL+"/a.png", slow.URL+"/b.png"), nil, nil, t.TempDir())
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the start took %v", took)
	}
	rec, err := loadCopyRecord(db, iconCopyMarker)
	// No real answer at all: not done; the next start tries again (bounded the same way).
	if err != nil || rec.Done || !rec.NetworkDown || len(rec.Failed) != 2 {
		t.Fatalf("record: %+v %v", rec, err)
	}
	for a, f := range rec.Failed {
		if f.Reason != bgOutOfTime {
			t.Errorf("%s: %q", a, f.Reason)
		}
	}
}

// Try again never fetches a refused address (link-local: the dialer refuses it before connecting),
// and says why.
func TestIconWebCopy_TryAgainRefusedAddress(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	res, busy, err := r.tryAgainIconCopy(context.Background(), refusedBg)
	if err != nil || busy || len(res.Copied) != 0 || len(res.Failed) != 1 || res.Failed[refusedBg] != "HOPS does not connect to that kind of address" {
		t.Fatalf("%+v %v %v", res, busy, err)
	}
}

// A Homer file's logo address (a converted file, not a HOPS export) is copied in the same way.
func TestIconWebCopy_HomerLogo(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	site := newBgSite(t)
	homer := fmt.Sprintf("title: Home\nservices:\n  - name: Media\n    items:\n      - name: Plex\n        logo: %s/sky.png\n        url: http://plex.example.invalid\n", site.srv.URL)
	code, resp := c.importFile([]byte(homer))
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	var icon string
	configdoc.Walk(storedDoc(t, db), func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["name"] == "Plex" {
			icon, _ = n["iconUrl"].(string)
		}
		return true
	})
	if !strings.HasPrefix(icon, "/icons/addr-") {
		t.Errorf("Plex icon %q, want a copy in Your icons", icon)
	}
}

// The preview counts the icons that will be copied in; a failed import's created icons are removed
// (row and file), never one that was already in Your icons.
func TestIconWebCopy_PreviewCountAndRemoveCreated(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	d := v2Dash("a1", "Added one", "/added")
	d["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = "https://a.example.invalid/logo.png"
	code, prev := c.importFileWith(v2File(d), map[string]string{"preview": "true"})
	if ci, _ := prev["copyIn"].(map[string]any); code != 200 || ci["icons"] != float64(1) {
		t.Errorf("preview: %d %v", code, prev["copyIn"])
	}
	site := newBgSite(t)
	first := r.copyIconIn(context.Background(), site.srv.URL+"/sky.png")
	again := r.copyIconIn(context.Background(), site.srv.URL+"/sky.png")
	if !first.Created || again.Created || again.URL != first.URL {
		t.Fatalf("first %+v again %+v", first, again)
	}
	r.removeCreatedIcons([]string{first.URL})
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url = ?", first.URL).Scan(&n); err != nil || n != 0 {
		t.Errorf("row left: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "icons", filepath.Base(first.URL))); !os.IsNotExist(err) {
		t.Errorf("file left: %v", err)
	}
}

// Only the dashboards imported are copied from: a skipped one's icon is never fetched.
func TestIconWebCopy_ImportSkipsSkipped(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	skipped, added := v2Dash("s1", "Skipped one", "/skipped"), v2Dash("a1", "Added one", "/added")
	skipped["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = site.srv.URL + "/gone.png"
	added["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = site.srv.URL + "/sky.png"
	code, res := c.importFileWith(v2File(skipped, added), map[string]string{"choices": `["skip","add"]`, "targets": `["",""]`})
	if code != 200 || site.hits.Load() != 1 || strings.Contains(fmt.Sprint(res["notCarried"]), "gone.png") {
		t.Errorf("import %d, fetches %d, result %v", code, site.hits.Load(), res["notCarried"])
	}
}
