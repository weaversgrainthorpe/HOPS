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
	// On the tables (phase 3.9 b12u; a HOPS with no "Home" or "Lab", so both come in as they are).
	looked := watchLookups(t)
	r, h, db := tablesInstall(t, "v3_full_fields.json")
	r.importFetch = noOutsideFetch(t) // a built-in icon is never fetched
	c := newClient(t, h)
	yours := countOf(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`)
	listed := len(removedList(t, c)) // the fixture's own upgrade lists its pictures; the imports add none
	homer := "title: Home\nservices:\n  - name: Media\n    items:\n      - name: Jellyfin\n        logo: " + jellyfinCDN + "\n        url: http://jellyfin.example.invalid\n"
	if code, resp := chooseTables(t, c, []byte(homer), "add"); code != 200 || resp["success"] != true {
		t.Fatalf("Homer import: %d %v", code, resp)
	}
	dashy := "pageInfo:\n  title: Lab\nsections:\n  - name: Servers\n    items:\n      - title: Proxmox\n        icon: " + proxmoxRaw + "\n        url: https://pve.example.invalid\n"
	if code, resp := chooseTables(t, c, []byte(dashy), "add"); code != 200 || resp["success"] != true {
		t.Fatalf("Dashy import: %d %v", code, resp)
	}
	icons := map[string]any{}
	for _, d := range exportedDashboards(t, c) {
		for _, n := range []string{"Jellyfin", "Proxmox"} {
			if it := wireItemNamed(d, n); it != nil {
				icons[n] = it["icon"]
			}
		}
	}
	if icons["Jellyfin"] != "app:jellyfin" {
		t.Errorf("Homer Jellyfin icon %v, want HOPS's own app:jellyfin", icons["Jellyfin"])
	}
	if icons["Proxmox"] != "app:proxmox" {
		t.Errorf("Dashy Proxmox icon %v, want HOPS's own app:proxmox", icons["Proxmox"])
	}
	noDashboardIconsFetch(t, looked)
	if n := countOf(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`); n != yours {
		t.Errorf("copies in Your icons: %d, want %d", n, yours)
	}
	if recs := removedList(t, c); len(recs) != listed {
		t.Errorf("listed: %v (want only the %d from before the imports)", recs, listed)
	}
}

// A HOPS file's Dashboard Icons address: the preview doesn't count it as one to copy; the import
// puts the built-in icon in place (counted with the icons matched) and never fetches it; another
// site's address with a shipped name is still copied in, never guessed.
func TestIconBuiltIn_HOPSFileImport(t *testing.T) {
	// On the tables (phase 3.9 b12u). The tab's Dashboard Icons address becomes HOPS's own icon and is said once, under
	// Nothing to do, naming the tab (was the count "1 tile now uses one of HOPS's built-in icons."; iconsMatched is
	// now Auto-match icons' own count). HOPS 3 has no dashboard icon: the dashboard's own iconUrl isn't kept, said as
	// the upgrade says it, and never fetched. The preview's count: TestImportTablesPreviewCountsEveryFormOfOutsidePicture.
	looked := watchLookups(t)
	site := newPicSite(t)
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	var asked []string
	r.importFetch = localSiteFetch(t, site.srv, &asked)
	c := newClient(t, h)
	d := v2Dash("a1", "Added one", "/added")
	d["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = jellyfinCDN
	d["iconUrl"] = site.srv.URL + "/png/jellyfin.png" // the test site has no such picture: never the built-in one
	code, resp := c.importFile(v2File(d))
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	nothing := stringsOf(resp["changesNothingToDo"])
	if !contains(nothing, `Dashboard "Added one", tab "Main": the tab used a picture from a website as its icon that is one of HOPS's own built-in icons, so HOPS now uses its own. The tab looks exactly as before. Nothing to do.`) {
		t.Errorf("the built-in icon isn't said: %q", nothing)
	}
	if !contains(nothing, `Dashboard "Added one": the dashboard had a setting saved that HOPS doesn't know, which nothing showed, so it wasn't kept. Nothing you see has changed. Nothing to do.`) {
		t.Errorf("the dashboard's own picture address isn't said: %q", nothing)
	}
	ds := exportedDashboards(t, c)
	imp := ds[len(ds)-1]
	if tab := imp["tabs"].([]any)[0].(map[string]any)["icon"]; tab != "app:jellyfin" {
		t.Errorf("tab icon %v, want HOPS's own app:jellyfin", tab)
	}
	if own, has := imp["icon"]; has {
		t.Errorf("the dashboard kept a picture: %v", own)
	}
	if len(asked) != 0 || site.hits.Load() != 0 {
		t.Errorf("fetched %v (%d hits): nothing here is a picture to copy", asked, site.hits.Load())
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
	var a string
	_ = db.QueryRow("SELECT icon FROM icon_categories WHERE id = 'pets'").Scan(&a)
	if a != jellyfinOwn {
		t.Errorf("icon category %q", a)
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
