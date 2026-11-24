package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 151: things found importing the big sample files.

// task151Icons is a small library shaped like the real one (Dashboard Icons have an image).
func task151Icons() []iconRecord {
	rec := func(id, name string) iconRecord {
		norm := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(name))
		return iconRecord{ID: id, Name: strings.ToLower(name), Normalized: norm, ImageURL: "/api/icons/dashboard/" + id + ".svg", HasImage: true}
	}
	return []iconRecord{
		rec("d-link", "D Link"), rec("microsoft-windows", "Microsoft Windows"), rec("cloudflare-pages", "Cloudflare Pages"),
		rec("aboard", "Aboard"), rec("maptiler", "Maptiler"), rec("asrock-rack-ipmi", "Asrock Rack Ipmi"),
		rec("amazon-web-services", "Amazon Web Services"), rec("docsify", "Docsify"), rec("flatnotes", "Flatnotes"),
		rec("docker-volume-backup", "Docker Volume Backup"), rec("librespeed", "Librespeed"), rec("diners-club", "Diners Club"),
		rec("linode", "Linode"), rec("coredns", "Coredns"), rec("copyparty", "Copyparty"), rec("fontawesome", "Fontawesome"),
		rec("ookla-speedtest", "Ookla Speedtest"), rec("github", "GitHub"), rec("proxmox", "Proxmox"), rec("homer", "Homer"),
		rec("router", "Router"), rec("nzbhydra2", "Nzbhydra2"), rec("amazon", "Amazon"), rec("home-assistant", "Home Assistant"),
		rec("plex", "Plex"), rec("pi-hole", "Pi-hole"), rec("whats-up-docker", "Whats Up Docker"), rec("docker", "Docker"),
		rec("wikijs", "Wikijs"), rec("pepperminty-wiki", "Pepperminty Wiki"),
	}
}

// Auto-match never counts a common word alone, nor part of a word; whole names and distinctive words
// still match.
func TestIconMatchCommonWords(t *testing.T) {
	icons := task151Icons()
	for name, want := range map[string]string{
		// Common words alone: no match (before Task 151 each got the icon after it).
		"Unpinned Link":      "", // D-Link
		"Maintenance window": "", // Microsoft Windows
		"Status page":        "", // Cloudflare Pages
		"Ideas board":        "", // Aboard
		"Random tile":        "", // MapTiler
		"Rack PDU":           "", // ASRock Rack
		"Services running in the rack under the stairs": "", // Amazon Web Services
		"Example Docs":              "", // Docsify
		"Dashy docs":                "", // Docsify
		"Notes Wiki":                "", // flatnotes
		"Wiki":                      "", // Pepperminty Wiki
		"Backup NAS":                "", // Docker Volume Backup
		"Speed test (public)":       "", // LibreSpeed
		"Médiathèque – Ciné-club 🎬": "", // Diners Club
		"Node exporter":             "", // Linode
		"Core switch":               "", // CoreDNS
		"Copy SSH command":          "", // Copyparty
		"Awesome Selfhosted":        "", // Font Awesome
		// A brand alias is a whole word, never part of one ("ring" is Amazon's).
		"Monitoring": "",
		"Ring":       "amazon",
		// Whole names, distinctive words and whole words of an icon still match.
		"Router":                "router",
		"Dashy on GitHub":       "github",
		"Proxmox Backup Server": "proxmox",
		"Homer docs":            "homer",
		"Speedtest Tracker":     "ookla-speedtest",
		"NZBHydra":              "nzbhydra2",
		"Home Assistant":        "home-assistant",
		"hass":                  "home-assistant",
		"Pi-hole":               "pi-hole",
		"What's up Docker":      "whats-up-docker",
		"Wiki.js":               "wikijs",
		"Plex":                  "plex",
		// A word shorter than the minimum never matches on its own.
		"Pi": "",
	} {
		m, ok := matchIconInMemory(name, icons)
		got := ""
		if ok {
			got = strings.TrimSuffix(strings.TrimPrefix(m.ImageURL, "/api/icons/dashboard/"), ".svg")
		}
		if got != want {
			t.Errorf("%q matched %q, want %q", name, got, want)
		}
	}
}

// Auto-match gives a note no icon: a note is drawn with none unless one is chosen for it.
func TestIconMatchSkipsNotes(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	// "Sunny" is a preset icon's name, so a tile called that matches it.
	dash := configdoc.Obj{"id": "d", "name": "D", "path": "/d", "tabs": []any{configdoc.Obj{"id": "t", "name": "T", "root": configdoc.Obj{"children": []any{
		configdoc.Obj{"id": "n", "kind": "tile", "type": "note", "name": "Sunny", "icon": "mdi:application"},
		configdoc.Obj{"id": "l", "kind": "tile", "name": "Sunny", "icon": "mdi:application"},
	}}}}}
	n, err := r.applyIconMatching([]configdoc.Obj{dash})
	if err != nil {
		t.Fatal(err)
	}
	kids := dash["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)
	if n != 1 || kids[0].(configdoc.Obj)["icon"] != "mdi:application" || kids[1].(configdoc.Obj)["icon"] == "mdi:application" {
		t.Errorf("matched %d; note %v, tile %v", n, kids[0], kids[1])
	}
}

// A Dashy file with one clipboard item whose url is plain text is imported, that item left out and
// listed in the preview and the result (it refused the whole file, in internal words, before).
func TestImportDashyClipboardItemLeftOut(t *testing.T) {
	data, err := os.ReadFile("../converters/testdata/dashy-bad-address.yml")
	if err != nil {
		t.Fatal(err)
	}
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	const line = `Not brought in: 3 items with no address a tile can open: Copy SSH command: its address "ssh admin@198.51.100.5"`
	code, resp := c.importFileWith(data, map[string]string{"preview": "true"})
	if code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), line) {
		t.Fatalf("preview: %d %v", code, resp)
	}
	code, resp = c.importFile(data)
	if code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), line) {
		t.Fatalf("import: %d %v", code, resp)
	}
	if raw := storedRaw(db); strings.Contains(raw, "ssh admin@") || !strings.Contains(raw, "https://en.wikipedia.org") {
		t.Error("the left-out item was stored, or the rest wasn't")
	}
}

// A HOPS 2 file: the one tile HOPS can't open is left out; its neighbours come in.
func TestImportHOPS2BadTileAmongGood(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := legacyDashWithID("d9", "Legacy")
	d["path"] = "/legacy"
	g := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})
	g["entries"] = append(g["entries"].([]interface{}),
		map[string]interface{}{"id": "d9-e2", "name": "Remote desktop", "url": "rdp://pc.example.lan", "order": 1},
		map[string]interface{}{"id": "d9-e3", "name": "After", "url": "https://after.example.com", "order": 2},
		map[string]interface{}{"id": "d9-e4", "name": "No address", "order": 3},
	)
	b, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{d}})
	code, resp := c.importFile(b)
	if code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
	if notes := fmt.Sprint(resp["notCarried"]); !strings.Contains(notes, `Not brought in: 1 tile with an address HOPS can't open: Remote desktop: its address "rdp://pc.example.lan"`) {
		t.Errorf("notes %s", notes)
	}
	raw := storedRaw(db)
	if strings.Contains(raw, "rdp://") || !strings.Contains(raw, "https://after.example.com") || !strings.Contains(raw, "No address") {
		t.Error("wrong tiles stored")
	}
}

// A refusal that remains is in plain words: for a converted file never "configdoc", "verification
// failed" or an id HOPS made up while converting.
func TestImportCheckProblemPlain(t *testing.T) {
	err := &configdoc.VerifyError{Problems: []string{`tile "Copy SSH command" ("entry-6-7"): url is "x"`}}
	got := importCheckProblem("Homelab", fmt.Errorf("wrapped: %w", err), false)
	for _, never := range []string{"configdoc", "verification failed", "entry-6-7", "url is"} {
		if strings.Contains(got, never) {
			t.Errorf("message %q shows %q", got, never)
		}
	}
	if !strings.Contains(got, "Settings › Logs") {
		t.Errorf("message %q doesn't say where the details are", got)
	}
	// A HOPS file's own ids and keys are shown (they are how the person finds the spot), never the
	// "configdoc: verification failed" wrapper.
	got = importCheckProblem("X", err, true)
	if strings.Contains(got, "configdoc") || strings.Contains(got, "verification failed") || !strings.Contains(got, "url is") {
		t.Errorf("own file: %q", got)
	}
}
