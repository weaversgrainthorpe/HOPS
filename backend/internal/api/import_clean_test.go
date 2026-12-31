package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 166 (K1, K2, K3, K5): an import never keeps a password or key from an address, in any format.
// Each fixture's dummy secrets contain "SECRET"; none may reach the stored dashboards, an export, or
// the import's own answer (preview or result), and the result lists each tile by name.
func TestImport_NeverKeepsAPasswordOrKey(t *testing.T) {
	for _, tc := range []struct {
		file  string
		tiles []string // the tiles whose address lost a secret, as the result names them
	}{
		{"homer-secrets.yml", []string{`tile "Sonarr"`, `tile "Pi-hole"`, `tile "No scheme"`, `tile "Bare host"`}},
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
			r, router, db := tablesInstall(t, "v2_basic.v31.json")
			// No test contacts anything outside this computer: a picture at another site is "can't reach", and
			// each address asked for is kept so a key in one is caught.
			var asked []string
			r.importFetch = func(_ context.Context, address string, _ io.Writer) error {
				asked = append(asked, address)
				return &store.FetchFailed{Reason: "unreached", Detail: "no network in tests"}
			}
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
			stored := tablesDump(t, db)
			if strings.Contains(stored, "SECRET") {
				t.Errorf("a secret was stored: %s", stored)
			}
			if exp := c.export("?scope=dashboards"); strings.Contains(string(exp), "SECRET") {
				t.Errorf("a secret is in the export")
			}
			for _, a := range asked {
				if strings.Contains(a, "SECRET") {
					t.Errorf("a picture was fetched with its key: %s", a)
				}
			}
			// The rest of each address is kept as written.
			for _, keep := range []string{"sonarr.example.com", "plain.example.com"} {
				if strings.Contains(string(b), keep) && !strings.Contains(stored, keep) {
					t.Errorf("%s was lost", keep)
				}
			}
		})
	}
}

// The HOPS file's own import takes the same step (a tile's address and away address, an icon's and a
// background's picture address), and a picture is fetched without its key (K2): the site never sees it. On the
// tables (phase 3.9 b12s): a 3.x export, whose pictures may be at other websites, and an export of this HOPS, whose
// tiles' addresses may carry a key typed by hand.
func TestImport_HOPSFileLosesSecretsBeforeAnyFetch(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)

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
	r.importFetch = localSiteFetch(t, srv, nil)

	var cfg configdoc.Obj
	if err := json.Unmarshal([]byte(outsideDoc(t, outsidePlaces{})), &cfg); err != nil {
		t.Fatal(err)
	}
	tile := textNode(cfg, 0, "tile")
	tile["url"] = "https://admin:SECRET-PW@app.example.com/?apikey=SECRET-KEY&view=2"
	tile[configdoc.AwayURLKey] = "https://away.example.com/?token=SECRET-AWAY"
	tile["iconUrl"] = srv.URL + "/logo.png?token=SECRET-ICON&size=64"
	firstDash(cfg)["background"] = configdoc.Obj{"type": "image", "value": srv.URL + "/sky.png?sig=SECRET-BG"}
	// As 3.0 and 3.1 wrote it (as31; Task 3.12 b9c: no release wrote such a file in this HOPS's layout).
	file, _ := json.Marshal(map[string]any{"format": "hops-export", "schemaVersion": 3, "config": as31(t, cfg)})

	code, resp := c.importFile(file)
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	raw, _ := json.Marshal(resp)
	stored := tablesDump(t, db)
	exp := string(c.export("?scope=dashboards"))
	for what, s := range map[string]string{"answer": string(raw), "stored dashboards": stored, "export": exp} {
		if strings.Contains(s, "SECRET") {
			t.Errorf("the %s holds a secret: %s", what, s)
		}
	}
	mu.Lock()
	if len(asked) == 0 {
		t.Fatal("the pictures were never fetched")
	}
	for _, a := range asked {
		if strings.Contains(a, "SECRET") {
			t.Errorf("a picture was fetched with its key: %s", a)
		}
	}
	mu.Unlock()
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

	// An export of this HOPS: a key in a tile's address (typed by hand before it was exported) is taken out too.
	var v1 map[string]any
	if err := json.Unmarshal([]byte(exp), &v1); err != nil {
		t.Fatal(err)
	}
	var link map[string]any
	var linkName string
	var find func(items []any)
	find = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if link != nil || it == nil {
				return
			}
			if l, ok := it["link"].(map[string]any); ok {
				link, linkName = l, it["name"].(string)
				return
			}
			if f, ok := it["folder"].(map[string]any); ok {
				find(f["items"].([]any))
			}
		}
	}
	var linkDash string
	for _, d := range v1["content"].(map[string]any)["dashboards"].([]any) { // the lists inside the file's content
		for _, tb := range d.(map[string]any)["tabs"].([]any) {
			if find(tb.(map[string]any)["items"].([]any)); link != nil && linkDash == "" {
				linkDash = d.(map[string]any)["name"].(string)
			}
		}
	}
	if link == nil {
		t.Fatal("the export has no link tile")
	}
	link["url"] = "https://admin:SECRET-PW2@nas.example.com/?api_key=SECRET-KEY2"
	link["awayUrl"] = "https://away.example.com/?X-Plex-Token=SECRET-AWAY2"
	file, _ = json.Marshal(v1)
	if code, preview := c.importFileWith(file, map[string]string{"preview": "true"}); code != 200 ||
		strings.Contains(fmt.Sprint(preview), "SECRET") ||
		!strings.Contains(fmt.Sprint(preview["notCarried"]), `tile "`+linkName+`" (on "`+linkDash+`") (its address: the login part and api_key; its away address: X-Plex-Token)`) {
		t.Errorf("preview of an export of this HOPS: %d %v", code, preview)
	}
	code, resp = c.importFile(file)
	if code != 200 || resp["success"] != true {
		t.Fatalf("import of an export of this HOPS: %d %v", code, resp)
	}
	raw, _ = json.Marshal(resp)
	stored = tablesDump(t, db)
	for what, s := range map[string]string{"answer": string(raw), "stored dashboards": stored,
		"export": string(c.export("?scope=dashboards"))} {
		if strings.Contains(s, "SECRET") {
			t.Errorf("after an export of this HOPS, the %s holds a secret: %s", what, s)
		}
	}
	if !strings.Contains(stored, "nas.example.com/") {
		t.Errorf("the rest of the address was lost: %s", stored)
	}
	// The dashboard as it is called here now, never the file's name, which another one here has (A04-4).
	now, _ := resp["dashboards"].([]any)[0].(string)
	if now == linkDash {
		t.Fatalf("the import kept the name %q, which is taken here", now)
	}
	if notes := fmt.Sprint(resp["notCarried"]); !strings.Contains(notes, `tile "`+linkName+`" (on "`+now+`") (its address: the login part and api_key; its away address: X-Plex-Token)`) {
		t.Errorf("the result doesn't name the tile and its dashboard here, %q: %s", now, notes)
	}
}

// P4: an imported icon name from a set HOPS doesn't include is left out (never fetched) and listed; a
// save never adds one, naming the sets that can be used; one already stored is kept while unchanged.
// On the tables: the stored one is set straight in the tile's icon row, as an older version could have left it.
func TestIconNameFromAnotherSet(t *testing.T) {
	r, router, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	c := newClient(t, router)
	seed(t, db)

	// The import half is TestImportTablesIconNameFromAnotherSet (phase 3.9 b12b3, on the tables).
	before := tablesDump(t, db)
	d := v3Body(t, c, "d1")
	itemByID(d, "e1")["icon"] = "twemoji:rocket"
	code, out := v3Put(c, "d1", d, d["revision"])
	// The words name the tile with its folder and say where to choose another (b4w B4); the sets that can be used are
	// in the icon picker (released 3.1 listed them here: reported, b5f part 9).
	const want = `Couldn't save the dashboard, nothing was changed: the tile "Example" in the folder "Group" on the "Tab" ` +
		`tab: its icon isn't one HOPS has or one of yours; choose another (click the tile's pencil, then Edit icon).`
	if code != 400 || out["error"] != want {
		t.Fatalf("save with another set's icon: %d %v, want 400 %q", code, out, want)
	}
	assertNothingChanged(t, db, before, "a save with another set's icon")
	itemByID(d, "e1")["icon"] = "fa6-brands:docker"
	if code, out := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("save with a Font Awesome icon: %d %v", code, out)
	}
	// Iconoir is built in (Task R3.6c-IC, owner 2026-12-09): a save with one of its icons is accepted.
	d = v3Body(t, c, "d1")
	itemByID(d, "e1")["icon"] = "iconoir:internet"
	if code, out := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("save with an Iconoir icon: %d %v", code, out)
	}

	// Stored before Task 166: kept while unchanged.
	setStored(t, r, `UPDATE icons SET builtin_key = 'logos:docker' WHERE builtin_key = 'iconoir:internet'`)
	d = v3Body(t, c, "d1")
	if got := itemByID(d, "e1")["icon"]; got != "logos:docker" {
		t.Fatalf("the stored icon reads as %v", got)
	}
	itemByID(d, "g1")["name"] = "Renamed again"
	if code, out := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("save keeping a stored icon: %d %v", code, out)
	}
	if got := v3Body(t, c, "d1"); itemByID(got, "e1")["icon"] != "logos:docker" || itemByID(got, "g1")["name"] != "Renamed again" {
		t.Errorf("after the save: icon %v, folder %v", itemByID(got, "e1")["icon"], itemByID(got, "g1")["name"])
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
// quoted without its password (Homer links, Dashy navLinks); on the tables (phase 3.9 b12s), the link's own
// address keeps no key either. A header link takes the tiles' address rule (Task 5.A6b), so the ftp:// link "NAS" is
// a tile, kept without its login; the smb:// "Share link" is refused, quoted without it.
func TestImport_HeaderLinksNeverKeepAKey(t *testing.T) {
	for _, f := range []string{"homer-secrets.yml", "dashy-secrets.yml"} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile("../converters/testdata/" + f)
			if err != nil {
				t.Fatal(err)
			}
			r, router, db := tablesInstall(t, "v2_basic.v31.json")
			// The file's logos are at other websites: "can't reach", and each address asked for is kept.
			var asked []string
			r.importFetch = func(_ context.Context, address string, _ io.Writer) error {
				asked = append(asked, address)
				return &store.FetchFailed{Reason: "unreached", Detail: "no network in tests"}
			}
			code, resp := newClient(t, router).importFile(b)
			for _, a := range asked {
				if strings.Contains(a, "SECRET") {
					t.Errorf("a picture was fetched with its key: %s", a)
				}
			}
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			stored := tablesDump(t, db)
			if strings.Contains(stored, "SECRET") {
				t.Errorf("a secret was stored: %s", stored)
			}
			if !strings.Contains(stored, `"name":"https://links.example.com/"`) {
				t.Errorf("the nameless link isn't named from its masked address: %s", stored)
			}
			notes := fmt.Sprint(resp["notCarried"])
			if !strings.Contains(notes, `"Share link": its address "smb://nas.example.com/share" isn't one HOPS can open`) {
				t.Errorf("the refused link isn't quoted masked: %s", notes)
			}
			if !strings.Contains(stored, `"name":"NAS"`) || !strings.Contains(stored, `ftp://nas.example.com/`) {
				t.Errorf("the ftp:// link isn't a tile, kept without its login: %s", stored)
			}
		})
	}
}
