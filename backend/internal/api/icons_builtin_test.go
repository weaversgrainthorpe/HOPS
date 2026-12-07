package api

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"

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
	if recs := removedList(t, c); len(recs) != 0 {
		t.Errorf("listed: %v", recs)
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
	site := newPicSite(t)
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
	if m, _ := resp["iconsMatched"].(float64); m < 1 || !strings.Contains(fmt.Sprint(resp["message"]), "1 tile now uses one of HOPS's built-in icons.") {
		t.Errorf("matched %v, message %v", resp["iconsMatched"], resp["message"])
	}
	doc := storedDoc(t, db)
	dashes := doc["dashboards"].([]any)
	imp := dashes[len(dashes)-1].(configdoc.Obj)
	if tab, _ := imp["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string); tab != jellyfinOwn {
		t.Errorf("tab icon %q, want %q", tab, jellyfinOwn)
	}
	if own, has := imp["iconUrl"]; has {
		t.Errorf("the other site's address %v: want it removed (couldn't be copied, Task 195), never the built-in icon", own)
	}
	if !strings.Contains(fmt.Sprint(resp["notCarried"]), site.srv.URL+"/png/jellyfin.png") {
		t.Errorf("the other site's address isn't reported: %v", resp["notCarried"])
	}
	noDashboardIconsFetch(t, looked)
}

// Task 195's one pass (built on Task 157): when old data arrives, a recognised Dashboard Icons address
// uses HOPS's built-in icon in the dashboards and in the icons kept outside them (icon, Discovery and
// background categories, detectors), never fetched and never counted as copied into Your icons; the
// others are copied in; a later start does nothing.
func TestIconBuiltIn_OnePass(t *testing.T) {
	looked := watchLookups(t)
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	seed(t, db)
	doc := storedDoc(t, db)
	firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"] = jellyfinCDN
	firstTileOf(doc)["iconUrl"] = site.url("/sky.png")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('pets', 'Pets', '" + jellyfinCDN + "', 99, 0)",
		"INSERT INTO discovery_categories (slug, name, icon) VALUES ('labs', 'Labs', '" + proxmoxRaw + "')",
		"INSERT INTO user_detectors (id, name, icon) VALUES ('my-app', 'My app', '" + jellyfinCDN + "')",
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
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = 'outside-pictures-pass'"); err != nil {
		t.Fatal(err)
	}
	r2, h := restartRouterInDir(t, db, dir)
	doc = storedDoc(t, db)
	if tab, _ := firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string); tab != jellyfinOwn {
		t.Errorf("tab icon %q, want %q", tab, jellyfinOwn)
	}
	if tile, _ := firstTileOf(doc)["iconUrl"].(string); !strings.HasPrefix(tile, "/icons/addr-") {
		t.Errorf("tile icon %q: want the copy", tile)
	}
	var a, b, det string
	_ = db.QueryRow("SELECT icon FROM icon_categories WHERE id = 'pets'").Scan(&a)
	_ = db.QueryRow("SELECT icon FROM discovery_categories WHERE slug = 'labs'").Scan(&b)
	_ = db.QueryRow("SELECT icon FROM user_detectors WHERE id = 'my-app'").Scan(&det)
	if a != jellyfinOwn || b != proxmoxOwn || det != jellyfinOwn {
		t.Errorf("icon category %q, Discovery category %q, detector %q", a, b, det)
	}
	data, _ = r2.loadBackgroundData()
	for _, c := range data.Categories {
		if c.ID == "trips" && c.Icon != jellyfinOwn {
			t.Errorf("background category icon %q, want %q", c.Icon, jellyfinOwn)
		}
	}
	// Only copied: nothing listed on Removed pictures; the notice says 1 copied (a built-in icon isn't a copy).
	c := newClient(t, h)
	if recs := removedList(t, c); len(recs) != 0 {
		t.Errorf("listed: %v", recs)
	}
	if n := noticesWithPrefix(t, c, noticeRemovedPrefix); len(n) != 1 || !strings.Contains(fmt.Sprint(n[0]["text"]), "copied 1 picture") {
		t.Errorf("notice: %v", n)
	}
	if site.hits.Load() != 1 {
		t.Errorf("fetches %d, want 1", site.hits.Load())
	}
	noDashboardIconsFetch(t, looked)
}
