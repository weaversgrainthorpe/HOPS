package converters

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/models"
)

// The real Heimdall files (testdata/heimdall, from throwaway local Heimdalls 2.8.4 and 2.4.15; every
// address is example.com or RFC 5737, and dummy-key-123 is a fake key that must never come across).
const heimdallKey = "dummy-key-123"

func heimdallFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "heimdall", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// checkHeimdallLayout is what every one of the three real files must give: Heimdall's own layout.
func checkHeimdallLayout(t *testing.T, d models.Dashboard, notes []string, out []byte) {
	t.Helper()
	if d.Name != "Heimdall" || d.Path != "/heimdall" {
		t.Errorf("dashboard %q %q", d.Name, d.Path)
	}
	var names []string
	for _, g := range d.Tabs[0].Groups {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "Home,Media,Infrastructure,Not pinned in Heimdall" {
		t.Errorf("folders %v", names)
	}
	order := func(g models.Group) string {
		var n []string
		for _, e := range g.Entries {
			n = append(n, e.Name)
		}
		return strings.Join(n, ",")
	}
	// Heimdall's one global order (set by hand, not the order they were made in).
	want := map[string]string{
		"Home":                   "Pi-hole,Proxmox VE,Home Assistant,Notes Wiki,Example Docs",
		"Media":                  "Nextcloud,Jellyfin,Sonarr",
		"Infrastructure":         "Nextcloud,Grafana,Portainer,Custom Icon Link",
		"Not pinned in Heimdall": "Unpinned Link,Unpinned Proxmox Backup",
	}
	for f, w := range want {
		if got := order(folderNamed(t, d, f)); got != w {
			t.Errorf("%s: %s, want %s", f, got, w)
		}
	}
	// Catalogue apps get their built-in Dashboard Icon.
	icons := map[string]string{
		"Pi-hole": "pi-hole", "Proxmox VE": "proxmox", "Home Assistant": "home-assistant", "Jellyfin": "jellyfin",
		"Sonarr": "sonarr", "Nextcloud": "nextcloud", "Grafana": "grafana", "Portainer": "portainer",
	}
	for _, g := range d.Tabs[0].Groups {
		for _, e := range g.Entries {
			if slug, ok := icons[e.Name]; ok && e.IconURL != "/api/icons/dashboard/"+slug+".svg" {
				t.Errorf("%s: icon %q %q", e.Name, e.Icon, e.IconURL)
			}
			if e.Name == "Example Docs" && e.Color != "#aa3355" {
				t.Errorf("Example Docs colour %q", e.Color)
			}
		}
	}
	if e := tileNamed(t, folderNamed(t, d, "Home"), "Notes Wiki"); e.Description != "Team wiki, generic link with a description and no app" || e.Icon != genericIcon {
		t.Errorf("Notes Wiki: %+v", e)
	}
	// The API key is never anywhere: not in the dashboard, not in the notes.
	if bytes.Contains(out, []byte(heimdallKey)) || strings.Contains(strings.Join(notes, "\n"), heimdallKey) {
		t.Fatal("the enhanced app's API key came across")
	}
	if e := tileNamed(t, folderNamed(t, d, "Media"), "Sonarr"); e.Description != "" {
		t.Errorf("Sonarr description %q", e.Description)
	}
	notesContain(t, notes, "Not brought in: enhanced app settings on 1 app: Sonarr.", "API keys",
		// Dashboard Icons has no Proxmox Backup Server icon: named, never silently generic.
		"Not brought in: icons for 1 app, because HOPS has no built-in icon for them: Unpinned Proxmox Backup.")
	neverShown(t, notes, "first tag", "not pinned\" setting")
}

func convertHeimdall(t *testing.T, data []byte, conv func([]byte) ([]byte, []string, error)) (models.Dashboard, []string, []byte) {
	t.Helper()
	out, _, err := conv(data)
	if err != nil {
		t.Fatal(err)
	}
	d, notes := convertFixtureBytes(t, data, conv)
	return d, notes, out
}

func TestHeimdallRealExport(t *testing.T) {
	data := heimdallFixture(t, "heimdall-2.8.4-export.json")
	if f, err := DetectFormat(data); err != nil || f != "heimdall" {
		t.Fatalf("detected %q %v", f, err)
	}
	d, notes, out := convertHeimdall(t, data, ConvertFromHeimdall)
	checkHeimdallLayout(t, d, notes, out)
	// The export has no icons: an uploaded one can't be named, and Custom Icon Link is a plain link.
	if e := tileNamed(t, folderNamed(t, d, "Infrastructure"), "Custom Icon Link"); e.Icon != genericIcon {
		t.Errorf("Custom Icon Link: %+v", e)
	}
}

func TestHeimdallRealDatabases(t *testing.T) {
	for _, name := range []string{"heimdall-2.8.4-app.sqlite", "heimdall-2.4.15-app.sqlite"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			heimdallTempDir = dir
			defer func() { heimdallTempDir = "" }()
			data := heimdallFixture(t, name)
			if f, err := DetectFormat(data); err != nil || f != "heimdall-sqlite" {
				t.Fatalf("detected %q %v", f, err)
			}
			d, notes, out := convertHeimdall(t, data, ConvertFromHeimdallSQLite)
			checkHeimdallLayout(t, d, notes, out)
			// The uploaded icon is a file beside the database: named, with why.
			notesContain(t, notes, "Not brought in: icons uploaded to Heimdall for 1 app, because the file is in Heimdall's icons folder, not in its database: Custom Icon Link.")
			// The private copy is gone.
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

// The export and the database of the same Heimdall give the same dashboard.
func TestHeimdallExportMatchesDatabase(t *testing.T) {
	e, _, _ := convertHeimdall(t, heimdallFixture(t, "heimdall-2.8.4-export.json"), ConvertFromHeimdall)
	s, _, _ := convertHeimdall(t, heimdallFixture(t, "heimdall-2.8.4-app.sqlite"), ConvertFromHeimdallSQLite)
	for i, g := range e.Tabs[0].Groups {
		sg := s.Tabs[0].Groups[i]
		if g.Name != sg.Name || len(g.Entries) != len(sg.Entries) {
			t.Fatalf("folder %d: %q/%d vs %q/%d", i, g.Name, len(g.Entries), sg.Name, len(sg.Entries))
		}
		for j := range g.Entries {
			if g.Entries[j].Name != sg.Entries[j].Name || g.Entries[j].IconURL != sg.Entries[j].IconURL && g.Entries[j].Name != "Custom Icon Link" {
				t.Errorf("%s: %+v vs %+v", g.Name, g.Entries[j], sg.Entries[j])
			}
		}
	}
}

func TestHeimdallDatabaseRefusals(t *testing.T) {
	dir := t.TempDir()
	heimdallTempDir = dir
	defer func() { heimdallTempDir = "" }()
	full := heimdallFixture(t, "heimdall-2.8.4-app.sqlite")
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"truncated":       {full[:4096], ErrDamagedDatabase},
		"header only":     {append(append([]byte{}, sqliteHeader...), make([]byte, 100)...), ErrDamagedDatabase},
		"not a database":  {[]byte("hello"), ErrNotHeimdallDatabase},
		"another sqlite":  {emptyDatabase(t, "CREATE TABLE notes (id INTEGER)"), ErrNotHeimdallDatabase},
		"a HOPS database": {emptyDatabase(t, "CREATE TABLE config (id INTEGER); CREATE TABLE icon_categories (id INTEGER)"), ErrHOPSDatabase},
		// Hostile shapes (review I3): each is refused from its schema alone, before any row is read.
		"computed column": {hostileHeimdall(t, false), ErrUnsafeDatabase},
		"unknown column":  {emptyDatabase(t, heimdallItemsSQL+`; CREATE TABLE item_tag (item_id int, tag_id int, secret text)`), ErrUnsafeDatabase},
		"view":            {emptyDatabase(t, heimdallItemsSQL+`; CREATE TABLE item_tag (item_id int, tag_id int); CREATE VIEW v AS SELECT * FROM items`), ErrUnsafeDatabase},
		"trigger":         {emptyDatabase(t, heimdallItemsSQL+`; CREATE TABLE item_tag (item_id int, tag_id int); CREATE TRIGGER tr AFTER INSERT ON item_tag BEGIN SELECT 1; END`), ErrUnsafeDatabase},
		"no tag_id":       {emptyDatabase(t, heimdallItemsSQL+`; CREATE TABLE item_tag (item_id int)`), ErrNotHeimdallDatabase},
		"without rowid":   {emptyDatabase(t, heimdallItemsSQL+`; CREATE TABLE item_tag (item_id int, tag_id int, PRIMARY KEY (item_id, tag_id)) WITHOUT ROWID`), ErrUnsafeDatabase},
	} {
		_, _, err := ConvertFromHeimdallSQLite(c.data)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// emptyDatabase is a small SQLite file made with the given tables.
func emptyDatabase(t *testing.T, schema string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.sqlite")
	db, err := openRW(path)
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

// FuzzHeimdallSQLite: any cut or changed database is read or refused, never a crash, and the copy
// is always removed.
func FuzzHeimdallSQLite(f *testing.F) {
	full, err := os.ReadFile(filepath.Join("testdata", "heimdall", "heimdall-2.4.15-app.sqlite"))
	if err != nil {
		f.Fatal(err)
	}
	for _, n := range []int{16, 100, 1024, 4096, 8192, len(full) / 2, len(full) - 1} {
		f.Add(full[:n])
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = ConvertFromHeimdallSQLite(append(append([]byte{}, sqliteHeader...), data...))
	})
}

func openRW(path string) (*sql.DB, error) { return sql.Open("sqlite", path) }

// heimdallItemsSQL is Heimdall 2.8.4's items table.
const heimdallItemsSQL = `CREATE TABLE "items" ("id" integer primary key autoincrement not null, "title" varchar not null, "colour" varchar, "icon" varchar, "url" varchar not null, "description" text, "pinned" tinyint(1) not null default '0', "order" integer not null default '0', "deleted_at" datetime, "created_at" datetime, "updated_at" datetime, "type" integer not null default '0', "user_id" integer not null default '1', "class" varchar, "appid" varchar, "appdescription" text, "role" text)`

// hostileHeimdall is a small file whose item_tag has a column SQLite computes as a 400 MB string on
// each read (the review's 12 KB file).
func hostileHeimdall(t *testing.T, _ bool) []byte {
	t.Helper()
	return emptyDatabase(t, heimdallItemsSQL+`;
		CREATE TABLE item_tag (x int, item_id int AS (length(hex(zeroblob(200000000)))), tag_id int);
		INSERT INTO items (id, title, url, pinned, type) VALUES (1, 'A', 'https://a.example', 1, 0);
		INSERT INTO item_tag (x, tag_id) VALUES (1, 0), (2, 0), (3, 0)`)
}

// peakRSS is this process's peak resident memory in bytes (Linux), or 0 when unknown.
func peakRSS() int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmHWM:" {
			var kb int64
			fmt.Sscan(f[1], &kb)
			return kb * 1024
		}
	}
	return 0
}

// The computed-column file is refused quickly, with memory bounded (it took ~600 MB before).
func TestHeimdallHostileComputedColumnBounded(t *testing.T) {
	data := hostileHeimdall(t, false)
	if len(data) > 64*1024 {
		t.Fatalf("the hostile file is %d bytes", len(data))
	}
	before := peakRSS()
	start := time.Now()
	_, _, err := ConvertFromHeimdallSQLite(data)
	if !errors.Is(err, ErrUnsafeDatabase) || !strings.Contains(err.Error(), "computes") {
		t.Fatalf("want refused as unsafe, got %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if after := peakRSS(); before > 0 && after-before > 100<<20 {
		t.Errorf("peak memory grew by %d MB", (after-before)>>20)
	}
}

// An app on Heimdall's home dashboard AND in a tag shows in both, as Heimdall shows it (review I6).
// The database says so (an item_tag row for tag 0 and one for the tag); the export can't (Heimdall
// leaves tag 0 out of it), so there the app is in its tag folders only.
func TestHeimdallHomeAndTag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.sqlite")
	if err := os.WriteFile(path, heimdallFixture(t, "heimdall-2.8.4-app.sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := openRW(path)
	if err != nil {
		t.Fatal(err)
	}
	// Jellyfin (id 8) is in Media; put it on Home too.
	if _, err := db.Exec(`INSERT INTO item_tag (item_id, tag_id) VALUES (8, 0)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, _, _ := convertHeimdall(t, data, ConvertFromHeimdallSQLite)
	tileNamed(t, folderNamed(t, d, "Home"), "Jellyfin")
	tileNamed(t, folderNamed(t, d, "Media"), "Jellyfin")
	// Nextcloud has no home row: tag folders only.
	for _, e := range folderNamed(t, d, "Home").Entries {
		if e.Name == "Nextcloud" {
			t.Error("Nextcloud is not on Heimdall's home dashboard")
		}
	}
	// The export of the same Heimdall: no home row in it, so the tag folder only.
	e, _, _ := convertHeimdall(t, heimdallFixture(t, "heimdall-2.8.4-export.json"), ConvertFromHeimdall)
	for _, x := range folderNamed(t, e, "Home").Entries {
		if x.Name == "Jellyfin" {
			t.Error("the export can't say Jellyfin is on Home")
		}
	}
}

// Tag folders follow the tags' own order in the database (review M3), not their first app's place.
func TestHeimdallTagFolderOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.sqlite")
	if err := os.WriteFile(path, heimdallFixture(t, "heimdall-2.4.15-app.sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := openRW(path)
	if err != nil {
		t.Fatal(err)
	}
	// Infrastructure (id 2) before Media (id 1) in the tag bar.
	if _, err := db.Exec(`UPDATE items SET "order" = 1 WHERE id = 1; UPDATE items SET "order" = 0 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	data, _ := os.ReadFile(path)
	d, _, _ := convertHeimdall(t, data, ConvertFromHeimdallSQLite)
	var names []string
	for _, g := range d.Tabs[0].Groups {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "Home,Infrastructure,Media,Not pinned in Heimdall" {
		t.Errorf("folders %v", names)
	}
}

// growthCheck runs f and fails when this process's peak memory grew by more than 100 MB or it took
// over 3 s (the fan-out files below reached 2.6 GB and more than 5 GB before the caps).
func growthCheck(t *testing.T, f func()) {
	t.Helper()
	runtime.GC()
	before := peakRSS()
	start := time.Now()
	f()
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	if after := peakRSS(); before > 0 && after-before > 100<<20 {
		t.Errorf("peak memory grew by %d MB", (after-before)>>20)
	}
}

// Tag fan-out (review C1): an app is a tile in each of its tag folders, so a small file with apps in
// thousands of tags is refused as too large, from the counts, before any tile is copied.
func TestHeimdallTagFanOutRefused(t *testing.T) {
	long := func(c string, n int) string { return strings.Repeat(c, n) }
	t.Run("database", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(heimdallItemsSQL + "; CREATE TABLE item_tag (item_id int, tag_id int);\n")
		b.WriteString("INSERT INTO items (id, title, url, pinned, type) VALUES (0, 'app.dashboard', '', 0, 1);\n")
		for a := 1; a <= 4; a++ {
			fmt.Fprintf(&b, "INSERT INTO items (id, title, url, appdescription, pinned, type) VALUES (%d, '%s', 'https://a.example/%s', '%s', 1, 0);\n", a, long("t", 500), long("u", 2000), long("d", 4000))
		}
		b.WriteString("WITH RECURSIVE n(i) AS (SELECT 10 UNION ALL SELECT i+1 FROM n WHERE i < 20009) INSERT INTO items (id, title, url, pinned, type) SELECT i, 'tag' || i, 'tag' || i, 1, 1 FROM n;\n")
		b.WriteString("WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i < 79999) INSERT INTO item_tag SELECT 1 + i % 4, 10 + i % 20000 FROM n;\n")
		data := emptyDatabase(t, b.String())
		growthCheck(t, func() {
			_, _, err := ConvertFromHeimdallSQLite(data)
			if !errors.Is(err, ErrImportTooLarge) || !strings.Contains(err.Error(), "tags") {
				t.Errorf("want refused as too large, got %v", err)
			}
		})
	})
	t.Run("export", func(t *testing.T) {
		tags := make([]string, 20000)
		for i := range tags {
			tags[i] = fmt.Sprintf("tag%d", i)
		}
		var apps []map[string]any
		for a := 0; a < 12; a++ {
			apps = append(apps, map[string]any{"title": long("t", 500), "url": "https://a.example/" + long("u", 2000),
				"appdescription": long("d", 4000), "pinned": 1, "tags": tags, "appid": "null"})
		}
		data, _ := json.Marshal(apps)
		growthCheck(t, func() {
			_, _, err := ConvertFromHeimdall(data)
			if !errors.Is(err, ErrImportTooLarge) {
				t.Errorf("want refused as too large, got %v", err)
			}
		})
	})
	// Many apps each in a few tags: under the per-app cap, the total placements cap refuses it.
	t.Run("export, many small fan-outs", func(t *testing.T) {
		var apps []map[string]any
		for a := 0; a < 2000; a++ {
			apps = append(apps, map[string]any{"title": fmt.Sprintf("a%d", a), "url": "https://a.example", "pinned": 1,
				"tags": []string{"x", "y", "z"}, "appid": "null"})
		}
		data, _ := json.Marshal(apps)
		_, _, err := ConvertFromHeimdall(data)
		if !errors.Is(err, ErrImportTooLarge) || !strings.Contains(err.Error(), "tiles and folders") {
			t.Errorf("want refused as too large, got %v", err)
		}
	})
}

// Homer and Dashy share the cap: header links and notes count too.
func TestPlacementCapHomerDashy(t *testing.T) {
	var b strings.Builder
	b.WriteString("title: x\nsubtitle: s\nlinks:\n")
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "  - name: L%d\n    url: https://l.example/%d\n", i, i)
	}
	b.WriteString("services:\n  - name: G\n    items:\n")
	for i := 0; i < 2100; i++ {
		fmt.Fprintf(&b, "      - name: T%d\n        url: https://t.example/%d\n", i, i)
	}
	if _, _, err := ConvertFromHomer([]byte(b.String())); !errors.Is(err, ErrImportTooLarge) {
		t.Errorf("Homer: %v", err)
	}
	var d strings.Builder
	d.WriteString("pageInfo:\n  title: x\n  navLinks:\n")
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&d, "    - title: L%d\n      path: https://l.example/%d\n", i, i)
	}
	d.WriteString("sections:\n  - name: G\n    items:\n")
	for i := 0; i < 2100; i++ {
		fmt.Fprintf(&d, "      - title: T%d\n        url: https://t.example/%d\n", i, i)
	}
	if _, _, err := ConvertFromDashy([]byte(d.String())); !errors.Is(err, ErrImportTooLarge) {
		t.Errorf("Dashy: %v", err)
	}
}
