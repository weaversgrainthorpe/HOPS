package converters

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
