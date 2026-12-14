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
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/models"

	"gopkg.in/yaml.v3"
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
	notesContain(t, notes, "Not brought in: enhanced app settings on 1 app: \"Sonarr\".", "API keys",
		// Dashboard Icons has no Proxmox Backup Server icon: named, never silently generic.
		"Not brought in: the icon for 1 app, because HOPS has no built-in icon for it: \"Unpinned Proxmox Backup\".")
	neverShown(t, notes, "first tag", "not pinned\" setting")
}

func convertHeimdall(t *testing.T, data []byte, conv func([]byte) ([]byte, []Note, error)) (models.Dashboard, []string, []byte) {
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
			notesContain(t, notes, "Not brought in: the icon uploaded to Heimdall for 1 app, because the file is in Heimdall's icons folder, not in its database: \"Custom Icon Link\".")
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

// The computed-column file is refused quickly, with memory bounded (it took ~600 MB before).
func TestHeimdallHostileComputedColumnBounded(t *testing.T) {
	data := hostileHeimdall(t, false)
	if len(data) > 64*1024 {
		t.Fatalf("the hostile file is %d bytes", len(data))
	}
	growthCheck(t, 100<<20, func() {
		_, _, err := ConvertFromHeimdallSQLite(data)
		if !errors.Is(err, ErrUnsafeDatabase) || !strings.Contains(err.Error(), "computes") {
			t.Fatalf("want refused as unsafe, got %v", err)
		}
	})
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

// growthCheck runs f and fails when f's LIVE heap grows by more than limit while it runs, or f takes
// over 3 s of the process's CPU time (scaled under the race detector, which slows it, never the memory limit).
// CPU time, not the wall clock: under `go test ./...` the other packages' test binaries take the CPUs, and the
// same work then stretched past 3 s of wall time (review 3.6c list r16, R16-5). It counts the sampler and the
// collector too, which are part of what f costs here.
//
// For the measured run the collector's target is set to 5% (debug.SetGCPercent), and put back after.
// With so small a target the runtime makes the allocating code itself help collect (mutator assists)
// before the heap can pass its live size by more than that, so the peak heap in use is the peak LIVE
// memory, whatever number of CPUs the collector gets. The default target (100%) let the same run
// read 50 MB with 8 CPUs and 68-75 MB with one, and peak resident memory moved the same way; total
// bytes allocated (209 MB here) measures churn, not what is held, so none of those could be the
// check. The heap is sampled every 250 µs; a sampler that never ran fails (review N3).
func growthCheck(t *testing.T, limit int64, f func()) {
	t.Helper()
	old := debug.SetGCPercent(5)
	defer debug.SetGCPercent(old)
	// The sampler needs a CPU of its own, or with one (-cpu 1, a busy Pi) it waits while f runs and
	// can miss the peak; the measured number doesn't depend on it, since the 5% target holds the heap
	// to its live size however many CPUs there are.
	if procs := runtime.GOMAXPROCS(0); procs < 2 {
		runtime.GOMAXPROCS(2)
		defer runtime.GOMAXPROCS(procs)
	}
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak uint64
	samples := 0
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(250 * time.Microsecond)
		defer tick.Stop()
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if m.HeapInuse > peak {
				peak = m.HeapInuse
			}
			samples++
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	start := cpuTime()
	f()
	d := cpuTime() - start
	close(stop)
	<-done
	t.Logf("took %v of %s", d, cpuTimeKind)
	if d > 3*time.Second*raceSlowdown {
		t.Errorf("took %v of %s (limit %v)", d, cpuTimeKind, 3*time.Second*raceSlowdown)
	}
	if samples == 0 {
		t.Fatal("the heap was never sampled, so its growth can't be measured")
	}
	if peak > base.HeapInuse && int64(peak-base.HeapInuse) > limit {
		t.Errorf("live heap grew by %d MB (limit %d MB)", int64(peak-base.HeapInuse)>>20, limit>>20)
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
		growthCheck(t, 100<<20, func() {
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
		growthCheck(t, 100<<20, func() {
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

// Review C2: one app with a 20 MB description in 100 tags (export). Each text is cut to HOPS's limit
// as it is read, so the copies are small; it imports, with the cut said, in bounded memory.
func TestHeimdallHugeDescriptionInManyTags(t *testing.T) {
	tags := make([]string, 100)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	data, _ := json.Marshal([]map[string]any{{"title": "Big", "url": "https://a.example", "pinned": 1, "appid": "null",
		"appdescription": strings.Repeat("d", 20<<20), "tags": tags}})
	growthCheck(t, 120<<20, func() {
		out, notes, err := ConvertFromHeimdall(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) > 2<<20 {
			t.Errorf("made %d bytes", len(out))
		}
		notesContain(t, notes, "Cut to HOPS's limits", `"Big" (description)`)
	})
}

// Review C3: a YAML alias repeating a 5 MB string on 200 tiles is refused from its expanded size,
// before anything is copied (Homer and Dashy).
func TestYAMLAliasBombRefused(t *testing.T) {
	big := strings.Repeat("x", 5<<20)
	var h strings.Builder
	h.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	fmt.Fprintf(&h, "      - name: A0\n        url: https://a.example\n        subtitle: &s \"%s\"\n", big)
	for i := 1; i < 200; i++ {
		fmt.Fprintf(&h, "      - name: A%d\n        url: https://a.example\n        subtitle: *s\n", i)
	}
	var d strings.Builder
	d.WriteString("sections:\n  - name: G\n    items:\n")
	fmt.Fprintf(&d, "      - title: A0\n        url: https://a.example\n        description: &s \"%s\"\n", big)
	for i := 1; i < 200; i++ {
		fmt.Fprintf(&d, "      - title: A%d\n        url: https://a.example\n        description: *s\n", i)
	}
	for name, c := range map[string]struct {
		in   string
		conv func([]byte) ([]byte, []Note, error)
	}{"homer": {h.String(), ConvertFromHomer}, "dashy": {d.String(), ConvertFromDashy}} {
		growthCheck(t, 100<<20, func() {
			if _, _, err := c.conv([]byte(c.in)); !errors.Is(err, ErrImportTooLarge) || !strings.Contains(err.Error(), "aliases") {
				t.Errorf("%s: want refused, got %v", name, err)
			}
		})
	}
	// A smaller repeat (adding under MaxImportAliasExtraBytes to the file) imports, each copy cut to
	// a description.
	var small strings.Builder
	small.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	fmt.Fprintf(&small, "      - name: A0\n        url: https://a.example\n        subtitle: &s \"%s\"\n", strings.Repeat("y", 512<<10))
	for i := 1; i < 12; i++ {
		fmt.Fprintf(&small, "      - name: A%d\n        url: https://a.example\n        subtitle: *s\n", i)
	}
	growthCheck(t, 100<<20, func() {
		out, _, err := ConvertFromHomer([]byte(small.String()))
		if err != nil || len(out) > 1<<20 {
			t.Errorf("small repeat: %v, %d bytes", err, len(out))
		}
	})
}

// A large real-ish dashboard still imports in bounded memory: 2,000 tiles in 40 folders with normal
// names, addresses and descriptions, each format.
func TestLargeRealDashboardImports(t *testing.T) {
	var h strings.Builder
	h.WriteString("title: Big homelab\nservices:\n")
	for g := 0; g < 40; g++ {
		fmt.Fprintf(&h, "  - name: Group %d\n    icon: fas fa-server\n    items:\n", g)
		for i := 0; i < 50; i++ {
			fmt.Fprintf(&h, "      - name: Service %d-%d\n        subtitle: A service on the rack, port %d\n        url: https://svc%d-%d.example.lan:8443/dashboard\n        icon: fas fa-cloud\n", g, i, 8000+i, g, i)
		}
	}
	var apps []map[string]any
	for i := 0; i < 2000; i++ {
		apps = append(apps, map[string]any{"title": fmt.Sprintf("App %d", i), "url": fmt.Sprintf("https://app%d.example.lan", i),
			"appdescription": "An app in the homelab", "pinned": 1, "appid": "null", "tags": []string{fmt.Sprintf("Tag %d", i%40)}})
	}
	hj, _ := json.Marshal(apps)
	growthCheck(t, 100<<20, func() {
		d, notes := convertFixtureBytes(t, []byte(h.String()), ConvertFromHomer)
		if tileCount(d) != 2000 {
			t.Errorf("Homer tiles %d", tileCount(d))
		}
		neverShown(t, notes, "Cut to HOPS's limits")
		e, _ := convertFixtureBytes(t, hj, ConvertFromHeimdall)
		if tileCount(e) != 2000 || folderCount(e) != 40 {
			t.Errorf("Heimdall tiles %d folders %d", tileCount(e), folderCount(e))
		}
	})
}

// The output budget refuses as it builds: 2,600 tiles, each at HOPS's limits (a long name, address
// and description), come to more than 10 MB, under the placements cap.
func TestOutputBudgetRefusesAsItBuilds(t *testing.T) {
	name, url, desc := strings.Repeat("n", 300), "https://a.example/"+strings.Repeat("u", 3000), strings.Repeat("d", 3000)
	var h strings.Builder
	h.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	for i := 0; i < 2600; i++ {
		fmt.Fprintf(&h, "      - name: %s%d\n        url: %s\n        subtitle: %s\n", name, i, url, desc)
	}
	growthCheck(t, 150<<20, func() {
		_, _, err := ConvertFromHomer([]byte(h.String()))
		if !errors.Is(err, ErrImportTooLarge) || !strings.Contains(err.Error(), "MB") {
			t.Errorf("want refused by the output budget, got %v", err)
		}
	})
	// Fewer of the same import, with every field cut to HOPS's limit and said.
	var few strings.Builder
	few.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	fmt.Fprintf(&few, "      - name: %s\n        url: %s\n        subtitle: %s\n", name, url, desc)
	d, notes := convertFixtureBytes(t, []byte(few.String()), ConvertFromHomer)
	e := d.Tabs[0].Groups[0].Entries[0]
	if len([]rune(e.Name)) != MaxImportNameRunes || len(e.URL) != MaxImportURLBytes || len([]rune(e.Description)) != MaxImportDescriptionRunes {
		t.Errorf("not cut: %d %d %d", len([]rune(e.Name)), len(e.URL), len([]rune(e.Description)))
	}
	notesContain(t, notes, "Cut to HOPS's limits", "(name)", "(address)", "(description)")
}

// jsonLen counts what encoding/json writes for a string (review I7), escapes included.
func TestJSONLenMatchesTheEncoder(t *testing.T) {
	for _, s := range []string{"", "plain", "<>&", `"\`, "\b\f\n\r\t", "\x00\x1f\x7f", "é ☃ 😀", "  ",
		"bad \xff\xfe utf-8", "\xe2\x80", strings.Repeat("<a href=\"x\">&amp;</a>\n", 50)} {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := jsonLen(s) + 2; got != len(b) {
			t.Errorf("jsonLen(%q) = %d, encoder wrote %d", s, got-2, len(b))
		}
	}
}

// Review I7: every field all '<' (within its cap, within the placements cap, 9 MB of file) is
// written as "<", 6 bytes each. The budget counts the escaped size, so the import is refused
// rather than making 54 MB; whatever does import is within MaxImportOutputBytes as written.
func TestOutputBudgetCountsJSONEscapes(t *testing.T) {
	lt := func(n int) string { return strings.Repeat("<", n) }
	var h strings.Builder
	h.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	for i := 0; i < 2250; i++ {
		fmt.Fprintf(&h, "      - name: '%s%d'\n        url: 'https://a.example/%s'\n        subtitle: '%s'\n", lt(190), i, lt(1900), lt(1990))
	}
	data := []byte(h.String())
	if len(data) > 10<<20 {
		t.Fatalf("the file is %d bytes; it should be under the budget as raw bytes", len(data))
	}
	growthCheck(t, 80<<20, func() {
		out, _, err := ConvertFromHomer(data)
		if len(out) > MaxImportOutputBytes {
			t.Errorf("made %d MB of JSON (budget %d MB)", len(out)>>20, MaxImportOutputBytes>>20)
		}
		if !errors.Is(err, ErrImportTooLarge) {
			t.Errorf("want refused by the output budget, got %v", err)
		}
	})
}

// Review M7: a field name HOPS doesn't know is the file's own text and can be any length in JSON.
// 300 apps, each with its own 100 KB field name: each name is cut short, at most 20 are named
// ("and 280 more"), and the notes stay small.
func TestUnknownFieldNamesCutAndCapped(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("[")
	for i := 0; i < 300; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"title":"App %d","url":"https://a.example","pinned":1,"appid":"null","%d%s":1}`, i, 1000+i, strings.Repeat("k", 100<<10))
	}
	b.WriteString("]")
	data := b.Bytes()
	growthCheck(t, 40<<20, func() {
		_, notes, err := ConvertFromHeimdall(data)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, n := range notes {
			total += len(n.Text)
		}
		if total > 16<<10 {
			t.Errorf("notes come to %d bytes", total)
		}
		notesContain(t, notes, "settings HOPS doesn't know", `"1000kkkkkkkkkkkkkkkkkkkk…" ("App 0")`, "and 280 more")
	})
	if got := keyName(strings.Repeat("x", 1<<20)); len(got) > 40 {
		t.Errorf("keyName is %d bytes", len(got))
	}
	if got := keyList([]string{"a", "b", "c"}, ", "); got != "a, b, c" {
		t.Errorf("keyList: %q", got)
	}
	many := make([]string, 25)
	for i := range many {
		many[i] = keyName(fmt.Sprint(i))
	}
	if got := keyList(many, ", "); !strings.HasSuffix(got, `"19", and 5 more`) {
		t.Errorf("keyList of 25: %q", got)
	}
	// The notes are charged to the budget too.
	bud := &importBudget{n: MaxImportOutputBytes - 10}
	if err := bud.notes([]Note{{Text: "<<"}}); !errors.Is(err, ErrImportTooLarge) {
		t.Errorf("notes past the budget: %v", err)
	}
}

// Review M8: a YAML file's aliases may add at most MaxImportAliasExtraBytes to its own size, for every
// import that reads YAML (HOPS's own v3 export too, which isn't a converter). A 3.8 MB v3 export with
// 12 tiles whose description aliases a 3.75 MB string (45 MB expanded) is refused before it is
// decoded, in bounded memory; a large file without aliases still passes.
func TestYAMLAliasExpansionTiedToFileSize(t *testing.T) {
	var y strings.Builder
	y.WriteString("format: hops-export\nschemaVersion: 3\nexportType: single-dashboard\nconfig:\n  dashboards:\n    - id: d\n      name: D\n      path: /d\n      tabs:\n        - id: t\n          name: T\n          groups:\n            - id: g\n              name: G\n              entries:\n")
	fmt.Fprintf(&y, "                - id: e0\n                  name: E0\n                  url: https://a.example\n                  description: &s \"%s\"\n", strings.Repeat("x", 3750<<10))
	for i := 1; i < 12; i++ {
		fmt.Fprintf(&y, "                - id: e%d\n                  name: E%d\n                  url: https://a.example\n                  description: *s\n", i, i)
	}
	data := []byte(y.String())
	growthCheck(t, 40<<20, func() {
		err := CheckImportLimits(data)
		if !errors.Is(err, ErrImportTooLarge) || !strings.Contains(err.Error(), "aliases") {
			t.Errorf("want refused from its aliases, got %v", err)
		}
		if err == nil { // what the import does next (store.ImportFile reads the envelope)
			var v any
			_ = yaml.Unmarshal(data, &v)
			_, _ = json.Marshal(v)
		}
	})
	// 20 MB of text with no aliases passes.
	var plain strings.Builder
	plain.WriteString("items:\n")
	line := strings.Repeat("p", 2000)
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&plain, "  - %s\n", line)
	}
	if err := CheckImportLimits([]byte(plain.String())); err != nil {
		t.Errorf("a file without aliases: %v", err)
	}
}
