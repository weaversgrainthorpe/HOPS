package database

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A fresh, empty data dir is seeded with the native v3 Sample: the stored
// document is v3 at the current layout version, verifies, and start-up's
// migration has nothing to do (no conversion, no archived "original").
func TestFreshInstall_SeedsNativeV3Sample(t *testing.T) {
	db, err := Initialize(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatalf("seeded config is not v3: %v", err)
	}
	if err := configdoc.CheckLayoutVersion(doc); err != nil {
		t.Fatal(err)
	}
	if err := configdoc.VerifyIDs(doc); err != nil {
		t.Fatal(err)
	}
	ds := doc["dashboards"].([]any)
	if len(ds) != 2 {
		t.Fatalf("seeded %d dashboards, want 2 (Sample and Admin tools)", len(ds))
	}
	d := ds[0].(map[string]any)
	if d["path"] != "/sample" || d["name"] != "Sample" || d["adminOnly"] != nil {
		t.Fatalf("first seeded dashboard is %v %v (adminOnly %v), want Sample at /sample for everyone", d["name"], d["path"], d["adminOnly"])
	}
	a := ds[1].(map[string]any)
	if a["path"] != "/admin-tools" || a["name"] != "Admin tools" || a["adminOnly"] != true {
		t.Fatalf("second seeded dashboard is %v %v (adminOnly %v), want Admin tools at /admin-tools, Admin only", a["name"], a["path"], a["adminOnly"])
	}
	for _, x := range ds {
		if err := configdoc.VerifyDashboard(x.(map[string]any)); err != nil {
			t.Fatal(err)
		}
	}
	// A fresh install records that the sample is there: the upgrade's one-time add never runs.
	var state string
	if err := db.QueryRow("SELECT state FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&state); err != nil || state != "done" {
		t.Fatalf("fresh install marker = %q, %v; want done", state, err)
	}
	if add, err := AddSampleOnce(db); err != nil || add.Added {
		t.Fatalf("AddSampleOnce on a fresh install = %+v, %v; want nothing added", add, err)
	}

	backedUp := false
	res, took, err := configdoc.MigrateWithBackup(db, func(string) error { backedUp = true; return nil })
	if err != nil || res.Failed || res.Migrated || took || backedUp {
		t.Fatalf("fresh install ran a migration: res=%+v backedUp=%v err=%v", res, took || backedUp, err)
	}
	var archived int
	if err := db.QueryRow("SELECT COUNT(*) FROM config_archive").Scan(&archived); err != nil {
		t.Fatal(err)
	}
	if archived != 0 {
		t.Fatalf("fresh install archived %d config rows, want 0", archived)
	}
}

// An existing config row is never reseeded.
func TestInitialize_NeverReseedsExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.db")
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	const mine = `{"schemaVersion":2,"dashboards":[]}`
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", mine); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != mine {
		t.Fatalf("existing config was rewritten: %s", got)
	}
}

func sampleNodes(t *testing.T) []map[string]any {
	t.Helper()
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		out = append(out, n)
		return true
	})
	if len(out) == 0 {
		t.Fatal("the Sample has no tiles or folders")
	}
	return out
}

// sampleDash returns the Sample dashboard (the first) and Admin tools (the second).
func sampleDashes(t *testing.T) (sample, admin configdoc.Obj) {
	t.Helper()
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	ds := doc["dashboards"].([]any)
	if len(ds) != 2 {
		t.Fatalf("the sample has %d dashboards, want 2", len(ds))
	}
	return ds[0].(configdoc.Obj), ds[1].(configdoc.Obj)
}

func tabNamed(t *testing.T, d configdoc.Obj, name string) configdoc.Obj {
	t.Helper()
	for _, x := range d["tabs"].([]any) {
		if tm := x.(configdoc.Obj); tm["name"] == name {
			return tm
		}
	}
	t.Fatalf("dashboard %v has no %q tab", d["name"], name)
	return nil
}

// The 3.2 sample (design/specs/2026-11-20-sample-dashboards-design.md): Home, Homelab, Tiles,
// Folders and Look, plus a small Admin only dashboard.
func TestSample_TabsAndAdminTools(t *testing.T) {
	sample, admin := sampleDashes(t)
	var names []string
	for _, x := range sample["tabs"].([]any) {
		names = append(names, x.(configdoc.Obj)["name"].(string))
	}
	if strings.Join(names, ",") != "Home,Homelab,Tiles,Folders,Look" {
		t.Errorf("Sample tabs = %v, want Home, Homelab, Tiles, Folders, Look", names)
	}
	if sample["adminOnly"] != nil {
		t.Errorf("the Sample is adminOnly %v, want it for everyone", sample["adminOnly"])
	}
	if admin["name"] != "Admin tools" || admin["adminOnly"] != true {
		t.Errorf("second dashboard is %v (adminOnly %v), want Admin tools, Admin only", admin["name"], admin["adminOnly"])
	}
	nodes := 0
	configdoc.Walk(configdoc.Obj{"dashboards": []any{admin}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, _ configdoc.Obj) bool { nodes++; return true })
	if nodes == 0 || nodes > 12 {
		t.Errorf("Admin tools has %d tiles and folders, want a small dashboard (1 to 12)", nodes)
	}
}

// Home is calm: the six folders of the design in one style, then the note at the bottom.
func TestSample_HomeIsCalm(t *testing.T) {
	sample, _ := sampleDashes(t)
	home := tabNamed(t, sample, "Home")
	kids := home["root"].(configdoc.Obj)["children"].([]any)
	var folders []string
	shapes := map[any]bool{}
	var note configdoc.Obj
	lowest := 0.0
	for _, k := range kids {
		n := k.(configdoc.Obj)
		p := n["placement"].(configdoc.Obj)
		if n["kind"] == "folder" {
			folders = append(folders, n["name"].(string))
			shapes[n["shape"]] = true
			if n["color"] != nil || n["background"] != nil {
				t.Errorf("Home folder %v has a colour or picture of its own; Home keeps one calm style", n["name"])
			}
			lowest = max(lowest, p["y"].(float64)+p["h"].(float64))
		} else if n["type"] == "note" {
			note = n
		} else {
			t.Errorf("Home has a loose tile %v; its tiles are in its folders", n["name"])
		}
	}
	if strings.Join(folders, ",") != "Search,News,Watch & listen,Social,Learn,My homelab" {
		t.Errorf("Home folders = %v", folders)
	}
	if len(shapes) != 1 {
		t.Errorf("Home folders have %d shapes, want one", len(shapes))
	}
	if note == nil {
		t.Fatal("Home has no note")
	}
	if y := note["placement"].(configdoc.Obj)["y"].(float64); y < lowest {
		t.Errorf("the note is at row %v, above the bottom of the folders (%v)", y, lowest)
	}
	for _, w := range []string{"well-known public sites", "Settings › Discovery"} {
		if !strings.Contains(note["description"].(string), w) {
			t.Errorf("the note does not say %q: %q", w, note["description"])
		}
	}
}

// The other tabs show what HOPS can do: every folder shape, small/medium/large folder contents,
// nesting (inner folders closed), a folder that starts closed, folder pictures and pages, every
// tile size, every way to open, Home/Away addresses, an SSH tile and a script tile, and a tab
// with its own picture.
func TestSample_ShowsFeatures(t *testing.T) {
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	shapes, contents, sizes, displays, opens := map[any]bool{}, map[any]bool{}, map[any]bool{}, map[any]bool{}, map[any]bool{}
	nested, folderPicture, maxTiles, away, ssh, script := false, false, false, false, false, false
	configdoc.Walk(doc, func(_, _ configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" {
			shapes[n["shape"]] = true
			contents[n["contentSize"]] = true
			displays[n["display"]] = true
			nested = nested || len(path) > 0
			folderPicture = folderPicture || n["background"] != nil
			maxTiles = maxTiles || n["maxTiles"] != nil
			return true
		}
		sizes[n["size"]] = true
		opens[n["openMode"]] = true
		away = away || n[configdoc.AwayURLKey] != nil
		u, _ := n["url"].(string)
		ssh = ssh || strings.HasPrefix(u, "ssh://")
		script = script || n["type"] == "sshScript"
		return true
	})
	for _, s := range configdoc.FolderShapes {
		if !shapes[s] {
			t.Errorf("no folder with shape %q", s)
		}
	}
	for _, s := range []string{"small", "medium", "large"} {
		if !contents[s] {
			t.Errorf("no folder with %s contents", s)
		}
	}
	for _, s := range configdoc.ItemSizes {
		if !sizes[s] {
			t.Errorf("no %s tile", s)
		}
	}
	for _, m := range []string{"newtab", "sametab", "iframe", "popup"} {
		if !opens[m] {
			t.Errorf("no tile that opens %s", m)
		}
	}
	if !nested || !displays["collapsed"] || !folderPicture || !maxTiles {
		t.Errorf("want a nested folder, a closed folder, a folder picture and a folder with pages: nested=%v displays=%v picture=%v maxTiles=%v", nested, displays, folderPicture, maxTiles)
	}
	if !away || !ssh || !script {
		t.Errorf("want a Home/Away tile, an SSH tile and a script tile: away=%v ssh=%v script=%v", away, ssh, script)
	}
	sample, _ := sampleDashes(t)
	look := tabNamed(t, sample, "Look")
	lb, _ := look["background"].(configdoc.Obj)
	db, _ := sample["background"].(configdoc.Obj)
	if lb == nil || lb["value"] == db["value"] {
		t.Errorf("the Look tab's picture is %v, want one of its own (the dashboard's is %v)", lb["value"], db["value"])
	}
}

// madeUpSuffix is the ONE made-up range the sample's internal addresses use: names under .lan.
const madeUpSuffix = ".lan"

// wellKnownSites are the only public sites the sample may link to (design: search engines, news,
// media, social, education and the like).
var wellKnownSites = map[string]bool{
	"www.google.com": true, "duckduckgo.com": true, "www.bing.com": true, "www.wikipedia.org": true,
	"www.bbc.co.uk": true, "www.theguardian.com": true, "www.reuters.com": true,
	"www.youtube.com": true, "www.netflix.com": true, "open.spotify.com": true,
	"www.reddit.com": true, "joinmastodon.org": true, "www.linkedin.com": true,
	"www.khanacademy.org": true, "www.coursera.org": true, "developer.mozilla.org": true,
	"www.openstreetmap.org": true, "github.com": true, "stackoverflow.com": true,
}

// Nothing private and nothing real but well-known sites: every address in the sample (home and
// away) is a made-up name under .lan, or one of wellKnownSites. A note and a script tile have
// none; every other tile has one.
func TestSample_AddressesAreMadeUpOrWellKnown(t *testing.T) {
	internal, public := 0, 0
	for _, n := range sampleNodes(t) {
		if n["kind"] != "tile" {
			continue
		}
		for _, k := range []string{"url", configdoc.AwayURLKey} {
			raw, _ := n[k].(string)
			if raw == "" {
				if k == "url" && n["type"] != "note" && n["type"] != "sshScript" {
					t.Errorf("tile %v has no address", n["id"])
				}
				continue
			}
			u, err := url.Parse(raw)
			if err != nil {
				t.Errorf("tile %v: %s %q does not parse: %v", n["id"], k, raw, err)
				continue
			}
			host := strings.ToLower(u.Hostname())
			switch {
			case net.ParseIP(host) != nil:
				t.Errorf("tile %v: %s %q is a numeric address; made-up addresses are names under %s", n["id"], k, raw, madeUpSuffix)
			case strings.HasSuffix(host, madeUpSuffix) && len(host) > len(madeUpSuffix):
				internal++
				if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ssh" {
					t.Errorf("tile %v: %s %q is not a web or SSH address", n["id"], k, raw)
				}
			case wellKnownSites[host]:
				public++
				if u.Scheme != "https" || u.User != nil {
					t.Errorf("tile %v: %s %q: a public site is linked by https with no user", n["id"], k, raw)
				}
			default:
				t.Errorf("tile %v: %s %q is neither a made-up %s name nor a well-known public site", n["id"], k, raw, madeUpSuffix)
			}
		}
	}
	if internal == 0 || public == 0 {
		t.Errorf("want both made-up and public addresses: %d made up, %d public", internal, public)
	}
}

// Offline: every icon is in the frontend's offline bundle and every
// background picture is a packaged preset.
func TestSample_IconsAndPicturesArePackaged(t *testing.T) {
	bundle, err := os.ReadFile("../../../frontend/src/lib/icons/offline-bundle.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range sampleNodes(t) {
		icon, _ := n["icon"].(string)
		pic, _ := n["iconUrl"].(string)
		switch {
		case pic != "":
			name, ok := strings.CutPrefix(pic, dashboardIconPrefix)
			if !ok {
				t.Errorf("%v: icon picture %q is not a packaged dashboard icon", n["id"], pic)
			} else if _, err := fs.Stat(assets.DashboardIcons, "dashboard-icons/"+name); err != nil {
				t.Errorf("%v: icon picture %q is not packaged: %v", n["id"], pic, err)
			}
		case icon != "":
			name := strings.TrimPrefix(icon, "mdi:")
			if name == icon || !strings.Contains(string(bundle), `"`+name+`":{"width"`) {
				t.Errorf("%v: icon %q is not in the offline bundle", n["id"], icon)
			}
		case n["kind"] == "tile" && n["type"] != "note" && n["noIcon"] != true:
			// A note is text only, and so is a tile with No icon chosen (it keeps no icon: decision 4).
			t.Errorf("tile %v has no icon", n["id"])
		}
	}
	// Every string anywhere in the document that names a picture (a picture
	// key, an images list, or any image-looking path) must be a packaged preset.
	var pics []string
	var find func(any)
	find = func(x any) {
		switch v := x.(type) {
		case string:
			if (strings.HasPrefix(v, "/") || imageExt.MatchString(v)) && !strings.HasPrefix(v, dashboardIconPrefix) {
				pics = append(pics, v)
			}
		case map[string]any:
			for k, c := range v {
				if k != "path" { // the dashboard's own path, not a picture
					find(c)
				}
			}
		case []any:
			for _, c := range v {
				find(c)
			}
		}
	}
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	find(doc)
	if len(pics) == 0 {
		t.Fatal("the Sample has no background picture")
	}
	for _, p := range pics {
		if !strings.HasPrefix(p, "/presets/") {
			t.Errorf("picture %q is not a packaged preset", p)
			continue
		}
		if _, ok := assets.PresetFile(strings.TrimPrefix(p, "/presets/")); !ok {
			t.Errorf("picture %q is not packaged", p)
		}
	}
}

const dashboardIconPrefix = "/api/icons/dashboard/"

var imageExt = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|svg|avif|bmp|ico)$`)

// Status checks (owner ruling, pentest 2026-11-21 F9; Task 124): off at the dashboard, for the
// Sample and for Admin tools, on a fresh install and on an upgrade, so no Sample tile contacts
// anything by itself. With the global setting Enabled (its default) no tile is checked, and the
// dashboard is what stops each one: no tab or folder has a gate of its own, and only the three
// Status dots tiles have their own check On, so turning the dashboard's checks On shows exactly
// their dots. The notes and the Status dots folder say how, through the dashboard dialog.
// (internal/status asks the checker itself: TestSample_DashboardGate*.)
func TestSample_StatusChecks(t *testing.T) {
	db, err := Initialize(filepath.Join(t.TempDir(), "sc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc, err := settings.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Set(settings.KeyStatusChecksEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range doc["dashboards"].([]any) {
		dash := d.(configdoc.Obj)
		ov, _ := dash["settings"].(configdoc.Obj)
		// false is what the dashboard dialog's Off writes (DashboardSettingsSection).
		if ov == nil || ov["statusChecksEnabled"] != false {
			t.Errorf("dashboard %v: status checks are %v, want false (Off)", dash["name"], ov["statusChecksEnabled"])
		}
	}
	ownOn := map[string]bool{}
	tiles := 0
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" {
			if _, has := n["statusChecksEnabled"]; has {
				t.Errorf("folder %v has a status-check gate of its own; the dashboard is the one switch", n["id"])
			}
		}
		if n["kind"] != "tile" {
			return true
		}
		tiles++
		if _, has := tab["statusChecksEnabled"]; has {
			t.Errorf("tab %v has a status-check gate of its own; the dashboard is the one switch", tab["id"])
		}
		if sc, _ := n["statusCheck"].(configdoc.Obj); sc != nil && sc["enabled"] == true {
			ownOn[n["id"].(string)] = true
		}
		checked, src, _ := configdoc.EffectiveStatusChecks(svc, dash, tab, path, n)
		if checked {
			t.Errorf("tile %v (%v tab) is status-checked; no Sample tile may be", n["id"], tab["name"])
		}
		if configdoc.IsCheckableTile(n) && src != configdoc.SourceDashboard {
			t.Errorf("tile %v (%v tab) is stopped by %q, want the dashboard", n["id"], tab["name"], src)
		}
		return true
	})
	if tiles == 0 {
		t.Fatal("the sample has no tiles")
	}
	if len(ownOn) != 3 || !ownOn["s32-st-wikipedia"] || !ownOn["s32-st-bbc"] || !ownOn["s32-st-mdn"] {
		t.Errorf("tiles with their own check On: %v, want only the three in Status dots", ownOn)
	}
	// The words say the checks are off for this dashboard, and the whole route to turn them on.
	const how = "click the pencil in the top bar, then Dashboard in the bar at the bottom, then Settings. Set Status checks for tiles in this dashboard to On, click Save in the dialog, then Save in the bar at the bottom."
	said := map[string]bool{}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		d, _ := n["description"].(string)
		if strings.Contains(d, how) && strings.Contains(d, "Status checks are off for this dashboard") {
			said[n["id"].(string)] = true
		}
		// The status-dot tiles say the dot is conditional, in words that fit two lines on a phone tile (Task 145).
		if (strings.HasPrefix(d, "Checked ") || strings.HasPrefix(d, "Dot ")) && d != "Dot shows when checks are on" {
			t.Errorf("%v promises a status dot: %q", n["id"], d)
		}
		if id, _ := n["id"].(string); ownOn[id] && d != "Dot shows when checks are on" {
			t.Errorf("%v says %q, want \"Dot shows when checks are on\"", id, d)
		}
		if strings.Contains(d, "are checked") || strings.Contains(d, "the pencil on a tile") {
			t.Errorf("%v still has the old words: %q", n["id"], d)
		}
		return true
	})
	for _, id := range []string{"s32-note", "s32-note-tiles", "s32-status"} {
		if !said[id] {
			t.Errorf("%s doesn't say status checks are off for this dashboard and how to turn them on", id)
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if d, _ := n["description"].(string); n["id"] == "s32-note" && !strings.Contains(d, "so HOPS doesn't contact any of these sites by itself") {
			t.Errorf("the Home note no longer says HOPS contacts none of these sites by itself: %q", d)
		}
		return true
	})
}

func TestSample_IsLayout3(t *testing.T) {
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	if err := configdoc.CheckLayoutVersion(doc); err != nil || configdoc.LayoutVersion != 3 {
		t.Fatalf("layout %v: %v", doc["layoutVersion"], err)
	}
	// Every tab is a 48-column grid and no inner folder is open.
	configdoc.Walk(doc, func(_, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if root, _ := tab["root"].(configdoc.Obj); root["columns"] != float64(48) {
			t.Errorf("tab %v columns = %v", tab["id"], root["columns"])
		}
		if n["kind"] == "folder" && len(path) > 0 && n["display"] != "collapsed" {
			t.Errorf("inner folder %v is %v, want collapsed", n["id"], n["display"])
		}
		return true
	})
}

var updateSample = flag.Bool("update", false, "rewrite sample.json: upgrade a layout 2 sample to the current layout")

// TestSample_Regenerate is the only way sample.json is rewritten: with
// -update it reads the file, upgrades a layout 2 sample through
// configdoc.UpgradeLayout (verified with VerifyLayoutUpgrade) and writes it
// back; an already-current sample is only reformatted. Without -update it does
// nothing.
//
//	go test ./internal/database -run TestSample_Regenerate -update
func TestSample_Regenerate(t *testing.T) {
	if !*updateSample {
		t.Skip("pass -update to rewrite sample.json")
	}
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(SampleConfig), &doc); err != nil {
		t.Fatal(err)
	}
	if n, _ := configdoc.LayoutVersionOf(doc); n == 2 {
		up, _, err := configdoc.UpgradeLayout(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := configdoc.VerifyLayoutUpgrade(doc, up); err != nil {
			t.Fatal(err)
		}
		doc = up
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("sample.json", append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseSample(string(b)); err != nil {
		t.Fatalf("regenerated sample does not verify: %v", err)
	}
}

// madeUpComputer is the script tile's computer: a made-up HOPS helper id, never a real machine.
const madeUpComputer = "media-server"

var (
	urlInText   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"]+`)
	dottedToken = regexp.MustCompile(`(?i)[a-z0-9-]+(?:\.[a-z0-9-]+)+`)
	fileExts    = map[string]bool{"jpg": true, "jpeg": true, "webp": true, "png": true, "svg": true, "sh": true, "html": true}
)

// Every string anywhere in the sample (names, descriptions, pictures, script fields, any key added
// later), not only the addresses: an address in it is a made-up .lan name or an allow-listed public
// site, a host-like word is the same, and no string holds a numeric (IPv4 or IPv6) address.
func TestSample_NoPrivateTextAnywhere(t *testing.T) {
	doc, err := SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	okHost := func(h string) bool {
		h = strings.ToLower(h)
		return (strings.HasSuffix(h, madeUpSuffix) && len(h) > len(madeUpSuffix)) || wellKnownSites[h]
	}
	var walk func(at string, x any)
	walk = func(at string, x any) {
		switch v := x.(type) {
		case map[string]any:
			for k, c := range v {
				walk(at+"."+k, c)
			}
		case []any:
			for i, c := range v {
				walk(fmt.Sprintf("%s[%d]", at, i), c)
			}
		case string:
			rest := v
			for _, u := range urlInText.FindAllString(v, -1) {
				p, err := url.Parse(u)
				if err != nil || !okHost(p.Hostname()) || net.ParseIP(p.Hostname()) != nil {
					t.Errorf("%s: %q holds the address %q", at, v, u)
				}
				rest = strings.ReplaceAll(rest, u, " ")
			}
			for _, w := range strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == '/' || r == '(' || r == ')' || r == ',' }) {
				if strings.Count(w, ":") >= 2 && net.ParseIP(strings.Trim(w, "[]")) != nil {
					t.Errorf("%s: %q holds the IPv6 address %q", at, v, w)
				}
			}
			for _, tok := range dottedToken.FindAllString(rest, -1) {
				parts := strings.Split(tok, ".")
				numeric := true
				for _, p := range parts {
					if _, err := strconv.Atoi(p); err != nil {
						numeric = false
					}
				}
				switch {
				case numeric && len(parts) == 4:
					t.Errorf("%s: %q holds the IPv4 address %q", at, v, tok)
				case numeric, fileExts[strings.ToLower(parts[len(parts)-1])], strings.HasPrefix(v, "/"):
				case !okHost(tok):
					t.Errorf("%s: %q holds %q, neither a made-up %s name nor a well-known public site", at, v, tok, madeUpSuffix)
				}
			}
		}
	}
	walk("sample", doc)
	scripts := 0
	for _, n := range sampleNodes(t) {
		if n["type"] == "sshScript" {
			scripts++
			if n["computer"] != madeUpComputer {
				t.Errorf("script tile %v runs on %v, want the made-up %q", n["id"], n["computer"], madeUpComputer)
			}
		}
	}
	if scripts == 0 {
		t.Error("the sample has no script tile")
	}
}
