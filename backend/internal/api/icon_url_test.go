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

func TestSave_UnsafeIconURL(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	folder, tile := seededFolderAndTileOldForB5e(d)
	tile["iconUrl"] = "javascript:alert(1)"
	code, resp := v3PutOldForB5e(c, "d1", d, 1)
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, "icon") || !strings.Contains(msg, `"`+tile["name"].(string)+`"`) {
		t.Fatalf("save with a javascript: icon: %d %v, want 400 naming the tile", code, resp)
	}
	tile["iconUrl"] = "/icons/ok.png"
	folder["iconUrl"] = "/api/icons/dashboard/proxmox.svg"
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 200 {
		t.Fatalf("save with good icons: %d %v", code, resp)
	}
}

// Task 166: a save never adds a picture at a web address on another site (an icon or a background),
// and says where to copy it in instead; one already stored is kept while unchanged (Retry copies it).
func TestSave_NewWebPictureRefused(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)

	d := v3BodyOldForB5e(t, c, "d1")
	folder, tile := seededFolderAndTileOldForB5e(d)
	tile["iconUrl"] = "https://cdn.example.com/x.png"
	code, resp := v3PutOldForB5e(c, "d1", d, 1)
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, `tile "`+tile["name"].(string)+`"`) || !strings.Contains(msg, "Settings › Icons, click From address") {
		t.Fatalf("save adding a web-address icon: %d %v, want 400 naming the tile and From address", code, resp)
	}
	delete(tile, "iconUrl")
	folder["background"] = map[string]any{"type": "image", "value": "http://192.0.2.7/bg.jpg"}
	code, resp = v3PutOldForB5e(c, "d1", d, 1)
	msg, _ = resp["error"].(string)
	if code != 400 || !strings.Contains(msg, `folder "`+folder["name"].(string)+`"`) || !strings.Contains(msg, "Settings › Backgrounds, click From address") {
		t.Fatalf("save adding a web-address background: %d %v, want 400 naming the folder and From address", code, resp)
	}
	if strings.Contains(fmt.Sprint(storedDocOldForB5e(t, db)), "cdn.example.com") || strings.Contains(fmt.Sprint(storedDocOldForB5e(t, db)), "192.0.2.7") {
		t.Fatal("a refused save stored the web address")
	}

	// Task 195: one already stored (put in by hand) is refused too: no "already stored" allowance, so
	// it can't spread by a save, a move or a copy (Check database finds and removes it).
	doc := storedDocOldForB5e(t, db)
	textNode(doc, 0, "tile")["iconUrl"] = "https://cdn.example.com/kept.png"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	d = v3BodyOldForB5e(t, c, "d1")
	folder, _ = seededFolderAndTileOldForB5e(d)
	folder["name"] = "Renamed"
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "From address") {
		t.Fatalf("save keeping a stored web-address icon: %d %v, want refused", code, resp)
	}
}

// Stored before the check: still saves while unchanged.
func TestSave_UnsafeIconURLKeptWhileUnchanged(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	doc := storedDocOldForB5e(t, db)
	textNode(doc, 0, "tile")["iconUrl"] = "icons/old-relative.png"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	d := v3BodyOldForB5e(t, c, "d1")
	folder, _ := seededFolderAndTileOldForB5e(d)
	folder["name"] = "Renamed"
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 200 {
		t.Fatalf("save keeping a stored icon address: %d %v", code, resp)
	}
}
