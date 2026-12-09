package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 166 (K1, K2, K3, K5): an import never keeps a password or key from an address, in any format.
// Each fixture's dummy secrets contain "SECRET"; none may reach the stored dashboards, an export, or
// the import's own answer (preview or result), and the result lists each tile by name.
func TestImport_NeverKeepsAPasswordOrKey(t *testing.T) {
	for _, tc := range []struct {
		file  string
		tiles []string // the tiles whose address lost a secret, as the result names them
	}{
		{"homer-secrets.yml", []string{`tile "Sonarr"`, `tile "Pi-hole"`}},
		{"dashy-secrets.yml", []string{`tile "Radarr"`, `tile "Home Assistant"`, `tile "Plex"`}},
		{"heimdall-secrets.json", []string{`tile "Sonarr"`}},
		{"heimdall-secrets.sql", []string{`tile "Sonarr"`}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			b, err := os.ReadFile("../converters/testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(tc.file, ".sql") {
				b = heimdallDatabase(t, string(b))
			}
			if !strings.Contains(string(b), "SECRET") {
				t.Fatal("the fixture has no dummy secret")
			}
			router, db := setupTestRouter(t)
			c := newClient(t, router)

			code, preview := c.importFileWith(b, map[string]string{"preview": "true"})
			if code != 200 {
				t.Fatalf("preview: %d %v", code, preview)
			}
			if s := fmt.Sprint(preview); strings.Contains(s, "SECRET") {
				t.Errorf("the preview quotes a secret: %s", s)
			}

			code, resp := c.importFile(b)
			if code != 200 || resp["success"] != true {
				t.Fatalf("import: %d %v", code, resp)
			}
			raw, _ := json.Marshal(resp)
			if strings.Contains(string(raw), "SECRET") {
				t.Errorf("the import's answer quotes a secret: %s", raw)
			}
			notes := fmt.Sprint(resp["notCarried"])
			if !strings.Contains(notes, "Not brought in: a password or key in the address of") {
				t.Errorf("the result doesn't say a password or key was left out: %s", notes)
			}
			for _, tile := range tc.tiles {
				if !strings.Contains(notes, tile) {
					t.Errorf("the result doesn't name %s: %s", tile, notes)
				}
			}
			stored, _ := json.Marshal(storedDoc(t, db))
			if strings.Contains(string(stored), "SECRET") {
				t.Errorf("a secret was stored: %s", stored)
			}
			if exp := c.export(""); strings.Contains(string(exp), "SECRET") {
				t.Errorf("a secret is in the export")
			}
			// The rest of each address is kept as written.
			for _, keep := range []string{"sonarr.example.com", "plain.example.com"} {
				if strings.Contains(string(b), keep) && !strings.Contains(string(stored), keep) {
					t.Errorf("%s was lost", keep)
				}
			}
		})
	}
}

// The HOPS file's own import takes the same step (a tile's address and away address, an icon's and a
// background's picture address), and a picture is fetched without its key (K2): the site never sees it.
func TestImport_HOPSFileLosesSecretsBeforeAnyFetch(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	_ = r
	c := newClient(t, h)
	seed(t, db)

	var mu sync.Mutex
	var asked []string
	pic := solidPNG(t, color.RGBA{20, 90, 160, 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		asked = append(asked, req.URL.String())
		mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	}))
	t.Cleanup(srv.Close)

	var env map[string]any
	if err := json.Unmarshal(c.export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := configdoc.Obj(env["config"].(map[string]any))
	tile := textNode(cfg, 0, "tile")
	tile["url"] = "https://admin:SECRET-PW@app.example.com/?apikey=SECRET-KEY&view=2"
	tile[configdoc.AwayURLKey] = "https://away.example.com/?token=SECRET-AWAY"
	tile["iconUrl"] = srv.URL + "/logo.png?token=SECRET-ICON&size=64"
	firstDash(cfg)["background"] = configdoc.Obj{"type": "image", "value": srv.URL + "/sky.png?sig=SECRET-BG"}
	file, _ := json.Marshal(env)

	code, resp := c.importFile(file)
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	raw, _ := json.Marshal(resp)
	stored, _ := json.Marshal(storedDoc(t, db))
	for what, s := range map[string]string{"answer": string(raw), "stored dashboards": string(stored)} {
		if strings.Contains(s, "SECRET") {
			t.Errorf("the %s holds a secret: %s", what, s)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) == 0 {
		t.Fatal("the pictures were never fetched")
	}
	for _, a := range asked {
		if strings.Contains(a, "SECRET") {
			t.Errorf("a picture was fetched with its key: %s", a)
		}
	}
	notes := fmt.Sprint(resp["notCarried"])
	for _, want := range []string{
		// R2: each named by what was taken out (the login part, the parameter's name), never its value.
		`tile "` + tile["name"].(string) + `" (its address: the login part and apikey; its away address: token)`,
		`a password or key in the address of 2 pictures:`,
		`the icon of tile "` + tile["name"].(string) + `" (token)`,
		`(sig)`,
		// R3: the one way to open a tile's dialog, as the stored-keys notice says it.
		tileDialogHow,
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("the result lacks %q: %s", want, notes)
		}
	}
}

// P4: an imported icon name from a set HOPS doesn't include is left out (never fetched) and listed; a
// save never adds one, naming the sets that can be used; one already stored is kept while unchanged.
func TestIconNameFromAnotherSet(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)

	var env map[string]any
	if err := json.Unmarshal(c.export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := configdoc.Obj(env["config"].(map[string]any))
	tile := textNode(cfg, 0, "tile")
	tile["icon"] = "logos:docker"
	delete(tile, "iconUrl")
	file, _ := json.Marshal(env)
	code, resp := c.importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if notes := fmt.Sprint(resp["notCarried"]); !strings.Contains(notes, `Not brought in: 1 icon, because it is from an icon set HOPS doesn't include`) ||
		!strings.Contains(notes, `(logos:docker)`) {
		t.Errorf("the result doesn't list the icon: %s", notes)
	}
	if s, _ := json.Marshal(storedDoc(t, db)); strings.Contains(string(s), "logos:docker") {
		t.Error("an icon from another set was stored")
	}
	// An Iconoir icon is built in, so an import brings it in (Task R3.6c-IC).
	tile["icon"] = "iconoir:internet"
	file, _ = json.Marshal(env)
	if code, resp := c.importFile(file); code != 200 || strings.Contains(fmt.Sprint(resp["notCarried"]), "iconoir:internet") {
		t.Fatalf("import with an Iconoir icon: %d %v", code, resp)
	}
	if s, _ := json.Marshal(storedDoc(t, db)); !strings.Contains(string(s), "iconoir:internet") {
		t.Error("the Iconoir icon wasn't stored")
	}

	d := v3Body(t, c, "d1")
	_, st := seededFolderAndTile(d)
	st["icon"] = "twemoji:rocket"
	delete(st, "iconUrl")
	code, out := v3Put(c, "d1", d, 1)
	msg, _ := out["error"].(string)
	if code != 400 || !strings.Contains(msg, `The icon "twemoji:rocket" of tile "`+st["name"].(string)+`" can't be used`) ||
		!strings.Contains(msg, "only names starting mdi:") || !strings.Contains(msg, "or iconoir: (Iconoir) can be used") {
		t.Fatalf("save with another set's icon: %d %v", code, out)
	}
	st["icon"] = "fa6-brands:docker"
	if code, out := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("save with a Font Awesome icon: %d %v", code, out)
	}
	// Iconoir is built in (Task R3.6c-IC, owner 2026-12-09): a save with one of its icons is accepted.
	d = v3Body(t, c, "d1")
	_, st = seededFolderAndTile(d)
	st["icon"] = "iconoir:internet"
	delete(st, "iconUrl")
	if code, out := v3Put(c, "d1", d, 2); code != 200 {
		t.Fatalf("save with an Iconoir icon: %d %v", code, out)
	}

	// Stored before Task 166: kept while unchanged.
	doc := storedDoc(t, db)
	textNode(doc, 0, "tile")["icon"] = "logos:docker"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	d = v3Body(t, c, "d1")
	folder, _ := seededFolderAndTile(d)
	folder["name"] = "Renamed again"
	if code, out := v3Put(c, "d1", d, 3); code != 200 {
		t.Fatalf("save keeping a stored icon: %d %v", code, out)
	}
}

// heimdallDatabase builds a Heimdall app.sqlite from a fixture's SQL.
func heimdallDatabase(t *testing.T, schema string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	db.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// I2: a header link with no name is named from its address without the key, and a refused link is
// quoted without its password (Homer links, Dashy navLinks).
func TestImport_HeaderLinksNeverKeepAKey(t *testing.T) {
	for _, f := range []string{"homer-secrets.yml", "dashy-secrets.yml"} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile("../converters/testdata/" + f)
			if err != nil {
				t.Fatal(err)
			}
			router, db := setupTestRouter(t)
			code, resp := newClient(t, router).importFile(b)
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			stored, _ := json.Marshal(storedDoc(t, db))
			if !strings.Contains(string(stored), `"name":"https://links.example.com/"`) {
				t.Errorf("the nameless link isn't named from its masked address: %s", stored)
			}
			notes := fmt.Sprint(resp["notCarried"])
			if !strings.Contains(notes, `"NAS" (ftp://nas.example.com/)`) {
				t.Errorf("the refused link isn't quoted masked: %s", notes)
			}
		})
	}
}
