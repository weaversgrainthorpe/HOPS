package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A tile's, folder's or tab's iconUrl is one of the forms HOPS writes (an
// uploaded icon, a packaged icon, a preset), an http(s) image address or a
// data:image; anything else is refused on import and save, naming the item.

func TestIconURLProblem(t *testing.T) {
	good := []string{
		"",
		"/icons/0123456789abcdef.png",
		"/icons/my_icon-2.svg",
		"/backgrounds/verx.png",
		"/api/icons/dashboard/proxmox.svg",
		"/api/icons/dashboard/home-assistant.svg",
		"/presets/forest.jpg",
		"https://example.com/icon.png",
		"http://192.168.1.10:8080/favicon.ico",
		"HTTPS://Example.com/x.png?v=2",
		"data:image/png;base64,iVBORw0KGgo=",
		"data:image/svg+xml;utf8,<svg/>",
	}
	for _, u := range good {
		if why := iconURLProblem(u); why != "" {
			t.Errorf("iconURLProblem(%q) = %q, want accepted", u, why)
		}
	}
	bad := []string{
		"/icons/../../../x.png",
		"/icons/a/../b.png",
		"/icons/sub/x.png",
		"/backgrounds/../hops.db",
		"/backgrounds/sub/x.png",
		"/api/icons/../config",
		"/api/icons/dashboard/../../x.svg",
		"/presets/../x.jpg",
		"/settings",
		"icons/x.png",
		"x.png",
		"//tracker.example/p.gif",
		"javascript:alert(1)",
		"data:text/html,<b>x</b>",
		"file:///etc/passwd",
		"ftp://example.com/x.png",
		"mdi:home",
		"http://",
		"https:///x.png",
		"http://example.com/../x.png",
	}
	for _, u := range bad {
		if why := iconURLProblem(u); why == "" {
			t.Errorf("iconURLProblem(%q) accepted, want refused", u)
		}
	}
}

// Every iconUrl in the model fixtures (v2 and v3, real data) is accepted.
func TestIconURLProblem_FixturesAccepted(t *testing.T) {
	files, _ := filepath.Glob("../configdoc/testdata/*.json")
	if len(files) == 0 {
		t.Fatal("no fixtures found")
	}
	seen := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		var walk func(any)
		walk = func(x any) {
			switch o := x.(type) {
			case map[string]any:
				if u, ok := o["iconUrl"].(string); ok {
					seen++
					if why := iconURLProblem(u); why != "" {
						t.Errorf("%s: iconUrl %q refused: %s", filepath.Base(f), u, why)
					}
				}
				for _, c := range o {
					walk(c)
				}
			case []any:
				for _, c := range o {
					walk(c)
				}
			}
		}
		walk(v)
	}
	if seen == 0 {
		t.Error("no iconUrl found in the fixtures")
	}
}

// The real-data fixtures import unchanged through the real import handler.
func TestImport_FixturesWithIconURLsImport(t *testing.T) {
	for _, f := range []string{"v2_basic.json", "v2_messy.json", "v2_dup_ids.json", "real_sample.json", "real_weavers.json", "v3_showcase_export.json"} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile("../configdoc/testdata/" + f)
			if err != nil {
				t.Fatal(err)
			}
			_, router, _ := tablesInstall(t, "v2_basic.v31.json") // on the tables (phase 3.9 b12w)
			if code, resp := newClient(t, router).importFile(b); code != 200 {
				t.Fatalf("import %s: %d %v", f, code, resp)
			}
		})
	}
	t.Run("v3_full_fields.json", func(t *testing.T) {
		b, err := os.ReadFile("../configdoc/testdata/v3_full_fields.json")
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal(b, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg["layoutVersion"] = configdoc.LayoutVersion
		_, router, _ := tablesInstall(t, "v2_basic.v31.json") // on the tables (phase 3.9 b12w)
		if code, resp := newClient(t, router).importFile(v3ExportOf(t, cfg)); code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
	})
}

// On the tables (phase 3.9 b12w). v3: decided (controller, b12n): the tables keep pictures by content and a file's
// picture address is only a name, never a place written to, so "/icons/../../../x.png" is no longer refused; the
// picture isn't in the file, so the tile is listed under Check these and shows HOPS's plain icon, and nothing of that
// address is kept. v2: an outside picture in any form is copied in once or removed and listed (Task 195), never a
// refusal of the whole import.
func TestImport_UnsafeIconURLRefused(t *testing.T) {
	t.Run("v3", func(t *testing.T) {
		r, router, _ := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		cfg := v3CfgOf(t, "v2_basic.v31.json")
		tile := textNode(configdoc.Obj(cfg), 0, "tile")
		tile["iconUrl"] = "/icons/../../../x.png"
		code, resp := c.importFile(v3ExportOf(t, cfg))
		if code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
		want := `The icon "x.png" couldn't be added: it isn't in the file. Dashboard "Home (2)", tab "Main": the tile "` +
			tile["name"].(string) + `" in the folder "Full" now shows HOPS's plain icon.`
		if got := strings.Join(stringsOf(resp["notCarried"]), "\n"); !strings.Contains(got, want) {
			t.Errorf("notCarried %q, want it to hold %q", got, want)
		}
		if b, _ := json.Marshal(exportAllOf(t, r)); strings.Contains(string(b), "x.png") || strings.Contains(string(b), "..") {
			t.Errorf("the export holds the file's picture address: %s", b)
		}
	})
	t.Run("v2", func(t *testing.T) {
		r, router, _ := tablesInstall(t, "v2_basic.v31.json")
		// The website can't be reached: a stub that contacts nothing, recording what was asked for.
		var asked []string
		r.importFetch = func(_ context.Context, address string, _ io.Writer) error {
			asked = append(asked, address)
			return &store.FetchFailed{Reason: "unreached", Detail: "a test stub"}
		}
		c := newClient(t, router)
		d := v2Dash("a", "Alpha", "/alpha")
		g := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})
		g["entries"].([]interface{})[0].(map[string]interface{})["iconUrl"] = "//tracker.example/p.gif"
		code, resp := c.importFile(v2File(d))
		if code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), "HOPS couldn't copy 1 picture") {
			t.Fatalf("import: %d %v", code, resp["notCarried"])
		}
		if b, _ := json.Marshal(exportAllOf(t, r)); strings.Contains(string(b), "tracker.example") {
			t.Error("the outside icon was stored")
		}
		if len(asked) == 0 || !strings.HasSuffix(asked[0], "//tracker.example/p.gif") {
			t.Errorf("the import asked for %q, want the outside picture", asked)
		}
		if got := fmt.Sprint(removedList(t, c)); !strings.Contains(got, "//tracker.example/p.gif") {
			t.Errorf("Removed pictures doesn't list the address: %s", got)
		}
	})
}

// On the tables: an icon is named as HOPS's own key or one of yours; a javascript: one is refused naming the tile,
// with nothing changed, and good ones save.
func TestSave_UnsafeIconURL(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	d := v3Body(t, c, "d1")
	itemByID(d, "e1")["icon"] = "javascript:alert(1)"
	code, resp := v3Put(c, "d1", d, d["revision"])
	const want = `Couldn't save the dashboard, nothing was changed: the tile "Example" on the "Tab" tab: ` +
		`its icon isn't one HOPS has or one of yours; choose another.`
	if code != 400 || resp["error"] != want {
		t.Fatalf("save with a javascript: icon: %d %v, want 400 %q", code, resp, want)
	}
	assertNothingChanged(t, db, before, "a save with a javascript: icon")
	itemByID(d, "e1")["icon"] = "mdi:home"
	itemByID(d, "g1")["icon"] = "mdi:server"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("save with good icons: %d %v", code, resp)
	}
	if got := v3Body(t, c, "d1"); itemByID(got, "e1")["icon"] != "mdi:home" || itemByID(got, "g1")["icon"] != "mdi:server" {
		t.Errorf("the icons saved: %v %v", itemByID(got, "e1")["icon"], itemByID(got, "g1")["icon"])
	}
}

// TestSave_NewWebPictureRefused (the old document's iconUrl and background value) is deleted (Task 3.12 b5f part 9):
// a save naming a picture at a web address, in every place and form, is TestTablesSaveRefusesOutsidePictures
// (outside_pictures_test.go). Its "one already stored is refused too" case can't be set up on the tables, which hold a
// picture as HOPS's own copy, never its address.
// TestSave_UnsafeIconURLKeptWhileUnchanged (an old relative icon address kept by a save) is deleted with it: the
// tables hold no icon address; an upgrade makes each old one a picture of yours, or removes and lists it (store
// TestConvertPictures), and a save keeps what is stored (TestReadSaveReadIsTheSameTree).
