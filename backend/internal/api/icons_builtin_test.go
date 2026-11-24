package api

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 157: a Dashboard Icons web address HOPS ships uses HOPS's built-in icon: no fetch, no copy.

const (
	jellyfinCDN = "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png"
	jellyfinOwn = "/api/icons/dashboard/jellyfin.svg"
	proxmoxRaw  = "https://raw.githubusercontent.com/homarr-labs/dashboard-icons/main/svg/proxmox.svg"
	proxmoxOwn  = "/api/icons/dashboard/proxmox.svg"
)

// watchLookups records every host name the copies look up (a fetch from a named site always looks
// it up first; the tests' own servers are loopback IPs, dialled without one), and still answers as
// the tests' resolver does: never an outside site.
func watchLookups(t *testing.T) func() []string {
	t.Helper()
	old := pictureCopyLookup
	var mu sync.Mutex
	var hosts []string
	pictureCopyLookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
		mu.Lock()
		hosts = append(hosts, host)
		mu.Unlock()
		return old(ctx, host)
	}
	t.Cleanup(func() { pictureCopyLookup = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), hosts...)
	}
}

// noDashboardIconsFetch fails the test if a Dashboard Icons host was ever looked up (fetched).
func noDashboardIconsFetch(t *testing.T, looked func() []string) {
	t.Helper()
	for _, h := range looked() {
		if strings.Contains(h, "jsdelivr") || strings.Contains(h, "githubusercontent") {
			t.Errorf("fetched from %s: a built-in Dashboard Icon must never be fetched", h)
		}
	}
}

func iconNamed(doc configdoc.Obj, name string) string {
	var icon string
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["name"] == name {
			icon, _ = n["iconUrl"].(string)
		}
		return true
	})
	return icon
}

// Homer and Dashy files with a jsDelivr Dashboard Icons address: the built-in icon, never fetched,
// never copied into Your icons, never listed as not copied.
func TestIconBuiltIn_HomerAndDashyImport(t *testing.T) {
	looked := watchLookups(t)
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	homer := "title: Home\nservices:\n  - name: Media\n    items:\n      - name: Jellyfin\n        logo: " + jellyfinCDN + "\n        url: http://jellyfin.example.invalid\n"
	if code, resp := c.importFile([]byte(homer)); code != 200 || resp["success"] != true {
		t.Fatalf("Homer import: %d %v", code, resp)
	}
	dashy := "pageInfo:\n  title: Lab\nsections:\n  - name: Servers\n    items:\n      - title: Proxmox\n        icon: " + proxmoxRaw + "\n        url: https://pve.example.invalid\n"
	if code, resp := c.importFile([]byte(dashy)); code != 200 || resp["success"] != true {
		t.Fatalf("Dashy import: %d %v", code, resp)
	}
	doc := storedDoc(t, db)
	if got := iconNamed(doc, "Jellyfin"); got != jellyfinOwn {
		t.Errorf("Homer Jellyfin icon %q, want %q", got, jellyfinOwn)
	}
	if got := iconNamed(doc, "Proxmox"); got != proxmoxOwn {
		t.Errorf("Dashy Proxmox icon %q, want %q", got, proxmoxOwn)
	}
	noDashboardIconsFetch(t, looked)
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url LIKE '/icons/addr-%'").Scan(&n); err != nil || n != 0 {
		t.Errorf("copies in Your icons: %d %v", n, err)
	}
	if _, list := c.do("GET", "/api/icons/web-addresses", nil); fmt.Sprint(list["addresses"]) != "[]" {
		t.Errorf("listed: %v", list["addresses"])
	}
}

// A HOPS file's Dashboard Icons address: the preview doesn't count it as one to copy; the import
// puts the built-in icon in place (counted with the icons matched) and never fetches it; another
// site's address with a shipped name is still copied in, never guessed.
func TestIconBuiltIn_HOPSFileImport(t *testing.T) {
	looked := watchLookups(t)
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	d := v2Dash("a1", "Added one", "/added")
	d["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = jellyfinCDN
	d["iconUrl"] = site.srv.URL + "/png/jellyfin.png" // the test site has no such picture: a 404, never the built-in one
	code, prev := c.importFileWith(v2File(d), map[string]string{"preview": "true"})
	if ci, _ := prev["copyIn"].(map[string]any); code != 200 || ci["icons"] != float64(1) {
		t.Errorf("preview: %d %v (want 1 icon to copy: the other site's, not the built-in one)", code, prev["copyIn"])
	}
	code, resp := c.importFile(v2File(d))
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	if m, _ := resp["iconsMatched"].(float64); m < 1 || !strings.Contains(fmt.Sprint(resp["message"]), "matched") {
		t.Errorf("matched %v, message %v", resp["iconsMatched"], resp["message"])
	}
	doc := storedDoc(t, db)
	dashes := doc["dashboards"].([]any)
	imp := dashes[len(dashes)-1].(configdoc.Obj)
	if tab, _ := imp["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string); tab != jellyfinOwn {
		t.Errorf("tab icon %q, want %q", tab, jellyfinOwn)
	}
	if own, _ := imp["iconUrl"].(string); own != site.srv.URL+"/png/jellyfin.png" {
		t.Errorf("the other site's address %q: want it kept (couldn't be copied), never the built-in icon", own)
	}
	if !strings.Contains(fmt.Sprint(resp["notCarried"]), site.srv.URL+"/png/jellyfin.png") {
		t.Errorf("the other site's address isn't reported: %v", resp["notCarried"])
	}
	noDashboardIconsFetch(t, looked)
}

// The upgrade pass puts the built-in icon in place of a recognised address (dashboards and the
// icons kept outside them), copies the others, counts only real copies; later, once done, it still
// puts a recognised address in place (no fetch), drops a failure recorded for it, never touches a
// copy already in Your icons, and is idempotent.
func TestIconBuiltIn_UpgradePass(t *testing.T) {
	looked := watchLookups(t)
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	r, h, db := setupTestRouterCore(t, webIconDoc(t, jellyfinCDN, sky), nil, nil, t.TempDir())
	doc := storedDoc(t, db)
	tab, _ := firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string)
	if tab != jellyfinOwn || !strings.HasPrefix(firstTileIcon(doc), "/icons/addr-") {
		t.Fatalf("after the pass: tab %q, tile %q", tab, firstTileIcon(doc))
	}
	if hits := site.hits.Load(); hits != 1 {
		t.Errorf("fetches %d, want 1 (sky only)", hits)
	}
	rec, err := loadCopyRecord(db, iconCopyMarker)
	if err != nil || !rec.Done || rec.Copied != 1 || len(rec.Failed) != 0 {
		t.Fatalf("record: %+v %v (want done, 1 copied: the built-in one isn't a copy)", rec, err)
	}

	// Older data: the pass is done, yet a recognised address is on the tab (and a detector), a
	// failure was recorded for it, and an earlier copy of it is in Your icons.
	earlier := r.copyIconIn(context.Background(), sky)
	if earlier.URL == "" {
		t.Fatalf("earlier copy: %+v", earlier)
	}
	firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"] = proxmoxRaw
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO user_detectors (id, name, icon) VALUES ('my-app', 'My app', ?)", jellyfinCDN); err != nil {
		t.Fatal(err)
	}
	rec.Failed[proxmoxRaw] = bgCopyFailure{Reason: "the site answered with an error", At: time.Now()}
	if err := saveCopyRecord(db, iconCopyMarker, rec); err != nil {
		t.Fatal(err)
	}
	var iconsBefore int
	_ = db.QueryRow("SELECT COUNT(*) FROM icons").Scan(&iconsBefore)
	hitsBefore := site.hits.Load()

	res := r.upgradeIconCopy()
	if res.Ran || res.Copied[proxmoxRaw] != proxmoxOwn || res.Copied[jellyfinCDN] != jellyfinOwn || len(res.Failed) != 0 {
		t.Fatalf("pass once done: %+v", res)
	}
	if site.hits.Load() != hitsBefore {
		t.Error("the pass fetched again once done")
	}
	doc = storedDoc(t, db)
	if tab, _ := firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string); tab != proxmoxOwn {
		t.Errorf("tab icon %q, want %q", tab, proxmoxOwn)
	}
	var det string
	_ = db.QueryRow("SELECT icon FROM user_detectors WHERE id = 'my-app'").Scan(&det)
	if det != jellyfinOwn {
		t.Errorf("detector icon %q, want %q", det, jellyfinOwn)
	}
	rec, err = loadCopyRecord(db, iconCopyMarker)
	if err != nil || !rec.Done || rec.Copied != 1 || len(rec.Failed) != 0 {
		t.Errorf("record: %+v %v (the failure for the built-in one goes; nothing more counted as copied)", rec, err)
	}
	var iconsAfter, earlierLeft int
	_ = db.QueryRow("SELECT COUNT(*) FROM icons").Scan(&iconsAfter)
	_ = db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url = ?", earlier.URL).Scan(&earlierLeft)
	if iconsAfter != iconsBefore || earlierLeft != 1 {
		t.Errorf("Your icons changed: %d → %d, earlier copy rows %d", iconsBefore, iconsAfter, earlierLeft)
	}

	// Idempotent: nothing more to do, nothing written.
	rev, _ := intRevision(firstDash(doc)["revision"])
	if res := r.upgradeIconCopy(); res.Ran || len(res.Copied) != 0 || len(res.Failed) != 0 {
		t.Errorf("again: %+v", res)
	}
	if again, _ := intRevision(firstDash(storedDoc(t, db))["revision"]); again != rev {
		t.Errorf("revision %d → %d: the pass changed something again", rev, again)
	}
	c := newClient(t, h)
	if txt := noticeText(t, c, noticePictureCopy); txt != "" {
		t.Errorf("warning: %q", txt)
	}
	noDashboardIconsFetch(t, looked)
}

// A recognised address never appears in Settings › Icons' list; Retry on one (a race) puts the
// built-in icon in place rather than fetching it.
func TestIconBuiltIn_ListAndRetry(t *testing.T) {
	looked := watchLookups(t)
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	doc := storedDoc(t, db)
	setWebIcons(firstDash(doc), proxmoxRaw, jellyfinCDN) // stored after the pass ran: still addresses
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	// Listed with a plain reason (fix round 1, M3); GET never writes.
	_, list := c.do("GET", "/api/icons/web-addresses", nil)
	rows, _ := list["addresses"].([]any)
	if len(rows) != 2 {
		t.Fatalf("listed: %v", list["addresses"])
	}
	for _, rv := range rows {
		row := rv.(map[string]any)
		if row["reason"] != builtInWhy {
			t.Errorf("%v: reason %q, want %q", row["url"], row["reason"], builtInWhy)
		}
	}
	if got := firstTileIcon(storedDoc(t, db)); got != jellyfinCDN {
		t.Errorf("GET changed the tile's icon to %q", got)
	}
	if txt := noticeText(t, c, noticePictureCopy); txt != "" {
		t.Errorf("notice for an address HOPS hasn't failed on: %q", txt)
	}
	code, resp := c.do("POST", "/api/icons/web-addresses", map[string]any{"url": jellyfinCDN})
	copied, _ := resp["copied"].(map[string]any)
	if code != 200 || copied[jellyfinCDN] != jellyfinOwn {
		t.Fatalf("Retry: %d %v", code, resp)
	}
	doc = storedDoc(t, db)
	if got := firstTileIcon(doc); got != jellyfinOwn {
		t.Errorf("tile icon %q, want %q", got, jellyfinOwn)
	}
	if tab, _ := firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string); tab != proxmoxRaw {
		t.Errorf("tab icon %q: Retry puts in place only the address given", tab)
	}
	noDashboardIconsFetch(t, looked)
}

// Fix round 1, M4: the built-in icon is put in place in your icon categories, Discovery categories
// and background categories too (each start, once the update's pass is done), with no fetch.
func TestIconBuiltIn_Categories(t *testing.T) {
	looked := watchLookups(t)
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	for _, q := range []string{
		"INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('pets', 'Pets', '" + jellyfinCDN + "', 99, 0)",
		"INSERT INTO discovery_categories (slug, name, icon) VALUES ('labs', 'Labs', '" + proxmoxRaw + "')",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	data.Categories = append(data.Categories, BackgroundCategory{ID: "trips", Name: "Trips", Icon: jellyfinCDN})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	res := r.upgradeIconCopy()
	if res.Copied[jellyfinCDN] != jellyfinOwn || res.Copied[proxmoxRaw] != proxmoxOwn || len(res.Failed) != 0 {
		t.Fatalf("pass: %+v", res)
	}
	var a, b string
	_ = db.QueryRow("SELECT icon FROM icon_categories WHERE id = 'pets'").Scan(&a)
	_ = db.QueryRow("SELECT icon FROM discovery_categories WHERE slug = 'labs'").Scan(&b)
	if a != jellyfinOwn || b != proxmoxOwn {
		t.Errorf("icon category %q, Discovery category %q", a, b)
	}
	data, _ = r.loadBackgroundData()
	found := false
	for _, c := range data.Categories {
		if c.ID == "trips" {
			found = true
			if c.Icon != jellyfinOwn {
				t.Errorf("background category icon %q, want %q", c.Icon, jellyfinOwn)
			}
		}
	}
	if !found {
		t.Error("the background category \"trips\" is gone")
	}
	noDashboardIconsFetch(t, looked)
}

// Fix round 1, I1: when the built-in icon can't be put in place in your background categories
// (backgrounds.json can't be saved), the failure is recorded, listed with why, counted in the notice,
// and kept by later starts: never dropped or hidden.
func TestIconBuiltIn_BackgroundCategoryPlaceFailureIsSurfaced(t *testing.T) {
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	data.Categories = append(data.Categories, BackgroundCategory{ID: "trips", Name: "Trips", Icon: jellyfinCDN})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	res, _, err := r.tryAgainIconCopy(context.Background(), jellyfinCDN)
	if err != nil || res.Failed[jellyfinCDN] != builtInPlaceNotPossible {
		t.Fatalf("retry: %+v %v", res, err)
	}
	if _, both := res.Copied[jellyfinCDN]; both {
		t.Errorf("counted as put in place and failed: %+v", res)
	}
	// A later start (the update's pass done) tries again, fails again, and keeps it.
	if res := r.upgradeIconCopy(); res.Failed[jellyfinCDN] != builtInPlaceNotPossible {
		t.Errorf("at start: %+v", res)
	}
	_ = os.Chmod(dir, 0o755)
	if rec, _ := loadCopyRecord(db, iconCopyMarker); rec.Failed[jellyfinCDN].Reason != builtInPlaceNotPossible {
		t.Errorf("record: %+v", rec)
	}
	c := newClient(t, h)
	_, list := c.do("GET", "/api/icons/web-addresses", nil)
	if s := fmt.Sprint(list["addresses"]); !strings.Contains(s, builtInPlaceNotPossible) || !strings.Contains(s, "kind:background-category") {
		t.Errorf("list: %s", s)
	}
	if txt := noticeText(t, c, noticePictureCopy); !strings.Contains(txt, "icons: 1, see Settings › Icons") {
		t.Errorf("notice: %q", txt)
	}
	// Once it can be saved, Retry puts it in place and the failure goes.
	res, _, err = r.tryAgainIconCopy(context.Background(), jellyfinCDN)
	if err != nil || res.Copied[jellyfinCDN] != jellyfinOwn {
		t.Fatalf("retry once writable: %+v %v", res, err)
	}
	if rec, _ := loadCopyRecord(db, iconCopyMarker); len(rec.Failed) != 0 {
		t.Errorf("record after: %+v", rec)
	}
}

// Fix round 1, M1: once the update's pass is done, a start that can't check the icons says so in
// words about this start, never "When HOPS was updated".
func TestIconBuiltIn_StartFailureWords(t *testing.T) {
	dir := t.TempDir()
	r, _, _ := setupTestRouterInDir(t, dir)
	path := filepath.Join(dir, "backgrounds.json")
	if err := os.WriteFile(path, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	r.upgradeIconCopy()
	_, problem := r.iconCopy.snapshot()
	if !strings.HasPrefix(problem, "When HOPS started it couldn't switch icons at Dashboard Icons web addresses") || strings.Contains(problem, "updated") {
		t.Errorf("problem: %q", problem)
	}
}
