package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// upgradedDB is a data dir as an earlier HOPS left it: a stored v3 config (the given dashboards)
// and no record of the 3.2 sample.
func upgradedDB(t *testing.T, dashboards ...configdoc.Obj) *sql.DB {
	t.Helper()
	db, err := Initialize(filepath.Join(t.TempDir(), "up.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ds := make([]any, len(dashboards))
	for i, d := range dashboards {
		ds[i] = d
	}
	if err := configdoc.Save(db, configdoc.Obj{"schemaVersion": 3, "layoutVersion": float64(configdoc.LayoutVersion), "dashboards": ds}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", sampleAddedMarker); err != nil {
		t.Fatal(err)
	}
	return db
}

// myDashboard is an admin's own dashboard: one tab, one tile.
func myDashboard(id, name, path string) configdoc.Obj {
	return configdoc.Obj{
		"id": id, "name": name, "path": path, "order": float64(0), "revision": float64(7),
		"tabs": []any{configdoc.Obj{"id": id + "-tab", "name": "Main", "root": configdoc.Obj{"columns": float64(48), "children": []any{
			configdoc.Obj{"id": id + "-t", "kind": "tile", "type": "link", "name": "NAS", "url": "https://nas.example.lan/",
				"icon": "mdi:nas", "openMode": "newtab", "size": "medium", "order": float64(0),
				"placement": configdoc.Obj{"x": float64(0), "y": float64(0), "w": float64(4), "h": float64(4)}},
		}}}},
	}
}

func storedDashboards(t *testing.T, db *sql.DB) []configdoc.Obj {
	t.Helper()
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	var out []configdoc.Obj
	for _, x := range doc["dashboards"].([]any) {
		out = append(out, x.(configdoc.Obj))
	}
	if err := configdoc.VerifyIDs(doc); err != nil {
		t.Fatal(err)
	}
	return out
}

func armedText(t *testing.T, db *sql.DB) string {
	t.Helper()
	var text string
	if err := db.QueryRow("SELECT text FROM armed_notices WHERE id = ?", SampleAddedNoticeID).Scan(&text); err != nil {
		return ""
	}
	return text
}

// The first 3.2 start on older data adds Sample and Admin tools after the admin's own dashboards,
// leaves those exactly as they were, remembers it and arms the one-time notice.
func TestAddSampleOnce_Upgrade(t *testing.T) {
	mine := myDashboard("home", "Home", "/home")
	db := upgradedDB(t, mine)
	before := storedDashboards(t, db)[0]

	add, err := AddSampleOnce(db)
	if err != nil || !add.Added || strings.Join(add.Names, ",") != "Sample 3.2,Admin tools 3.2" {
		t.Fatalf("AddSampleOnce = %+v, %v", add, err)
	}
	ds := storedDashboards(t, db)
	if len(ds) != 3 {
		t.Fatalf("%d dashboards, want 3", len(ds))
	}
	if !sameJSON(t, ds[0], before) {
		t.Fatal("the admin's own dashboard was changed")
	}
	if ds[1]["name"] != "Sample 3.2" || ds[1]["path"] != "/sample-3-2" || ds[2]["name"] != "Admin tools 3.2" || ds[2]["path"] != "/admin-tools-3-2" || ds[2]["adminOnly"] != true {
		t.Fatalf("added %v %v and %v %v", ds[1]["name"], ds[1]["path"], ds[2]["name"], ds[2]["path"])
	}
	if ds[1]["order"].(float64) <= ds[0]["order"].(float64) || ds[2]["order"].(float64) <= ds[1]["order"].(float64) {
		t.Fatalf("orders %v %v %v: the sample goes after the admin's own", ds[0]["order"], ds[1]["order"], ds[2]["order"])
	}
	if r := ds[1]["revision"].(float64); r <= 7 {
		t.Fatalf("the Sample's revision %v is not above the stored highest (7)", r)
	}
	if got := armedText(t, db); got != `HOPS added 2 dashboards: "Sample 3.2", a tour of what HOPS 3.2 can do, and "Admin tools 3.2", which only you see when signed in. To change or delete them: Settings › Dashboards. Nothing else to do.` {
		t.Fatalf("notice = %q", got)
	}
	// Once only: a second start adds nothing.
	if add, err := AddSampleOnce(db); err != nil || add.Added {
		t.Fatalf("second AddSampleOnce = %+v, %v", add, err)
	}
	if n := len(storedDashboards(t, db)); n != 3 {
		t.Fatalf("%d dashboards after a second start, want 3", n)
	}
}

// An existing dashboard keeps its name and path; the new one takes the next free name, "Sample 3.2 (2)" at
// /sample-3-2-2 (and Admin tools likewise), with ids that never clash with the existing ones.
func TestAddSampleOnce_NameClash(t *testing.T) {
	old := myDashboard("sample", "sample 3.2", "/Sample")
	admin := myDashboard("admin-tools-3-2", "Tools", "/admin-tools-3-2")
	db := upgradedDB(t, old, admin)
	add, err := AddSampleOnce(db)
	if err != nil || !add.Added {
		t.Fatalf("AddSampleOnce = %+v, %v", add, err)
	}
	ds := storedDashboards(t, db)
	if len(ds) != 4 || ds[0]["name"] != "sample 3.2" || ds[0]["path"] != "/Sample" {
		t.Fatalf("dashboards %v", ds)
	}
	if ds[2]["name"] != "Sample 3.2 (2)" || ds[2]["path"] != "/sample-3-2-2" {
		t.Fatalf("new Sample is %v at %v, want Sample 3.2 (2) at /sample-3-2-2", ds[2]["name"], ds[2]["path"])
	}
	if ds[3]["name"] != "Admin tools 3.2 (2)" || ds[3]["path"] != "/admin-tools-3-2-2" {
		t.Fatalf("new Admin tools is %v at %v, want Admin tools 3.2 (2) at /admin-tools-3-2-2", ds[3]["name"], ds[3]["path"])
	}
	if ds[3]["id"] == "admin-tools-3-2" {
		t.Fatal("the new Admin tools took an id already used")
	}
	if got := armedText(t, db); !strings.Contains(got, `You already had dashboards called "Sample 3.2" and "Admin tools 3.2" or at their addresses, so the new ones are "Sample 3.2 (2)" and "Admin tools 3.2 (2)".`) {
		t.Fatalf("notice %q does not name the new Sample", got)
	}
	// Both names taken too: numbered.
	doc, _ := configdoc.Load(db)
	sample, _ := SampleDoc()
	names, err := addSampleDashboards(doc, sample)
	if err != nil || strings.Join(names, ",") != "Sample 3.2 (3),Admin tools 3.2 (3)" {
		t.Fatalf("third copy = %v, %v", names, err)
	}
}

// A sample the admin deleted never comes back.
func TestAddSampleOnce_DeletedStaysDeleted(t *testing.T) {
	db := upgradedDB(t, myDashboard("home", "Home", "/home"))
	if _, err := AddSampleOnce(db); err != nil {
		t.Fatal(err)
	}
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	doc["dashboards"] = doc["dashboards"].([]any)[:1] // the admin deletes Sample and Admin tools
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	if add, err := AddSampleOnce(db); err != nil || add.Added {
		t.Fatalf("AddSampleOnce after the delete = %+v, %v", add, err)
	}
	if n := len(storedDashboards(t, db)); n != 1 {
		t.Fatalf("%d dashboards, want 1: the deleted sample came back", n)
	}
}

// If adding fails, nothing is written (no dashboards, no record, no notice), the error says why,
// and the next start tries again.
func TestAddSampleOnce_FailureWritesNothingAndRetries(t *testing.T) {
	db := upgradedDB(t, myDashboard("home", "Home", "/home"))
	// The stored config can't be read as a 3.2 document.
	if _, err := db.Exec(`UPDATE config SET data = '{"schemaVersion":2,"dashboards":[]}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&before); err != nil {
		t.Fatal(err)
	}
	add, err := AddSampleOnce(db)
	if err == nil || add.Added || !strings.Contains(err.Error(), "couldn't read your dashboards") {
		t.Fatalf("AddSampleOnce = %+v, %v; want a plain failure", add, err)
	}
	var after string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after); err != nil || after != before {
		t.Fatalf("a failed add changed the stored config (%v):\n%s\n%s", err, before, after)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a failed add was recorded (%d, %v)", n, err)
	}
	if armedText(t, db) != "" {
		t.Fatal("a failed add armed the notice")
	}
	// Fixed: the next start adds it.
	if err := configdoc.Save(db, configdoc.Obj{"schemaVersion": 3, "layoutVersion": float64(configdoc.LayoutVersion), "dashboards": []any{myDashboard("home", "Home", "/home")}}); err != nil {
		t.Fatal(err)
	}
	if add, err := AddSampleOnce(db); err != nil || !add.Added {
		t.Fatalf("retry = %+v, %v", add, err)
	}
}

// An upgrade with no dashboards at all still gets the sample (the design: always included).
func TestAddSampleOnce_NoDashboards(t *testing.T) {
	db := upgradedDB(t)
	if add, err := AddSampleOnce(db); err != nil || !add.Added {
		t.Fatalf("AddSampleOnce = %+v, %v", add, err)
	}
	if ds := storedDashboards(t, db); len(ds) != 2 || ds[0]["path"] != "/sample-3-2" {
		t.Fatalf("dashboards %v", ds)
	}
}

func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	ja, err := jsonText(a)
	if err != nil {
		t.Fatal(err)
	}
	jb, err := jsonText(b)
	if err != nil {
		t.Fatal(err)
	}
	return ja == jb
}

func jsonText(x any) (string, error) {
	b, err := json.Marshal(x)
	return string(b), err
}

// A factory reset writes the sample and records it, so a reset after a failed (or skipped) add
// leaves exactly one pair: the next start adds nothing.
func TestResetAfterFailedAdd_OnePair(t *testing.T) {
	db := upgradedDB(t, myDashboard("home", "Home", "/home"))
	if _, err := db.Exec(`UPDATE config SET data = '{"schemaVersion":2,"dashboards":[]}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := AddSampleOnce(db); err == nil {
		t.Fatal("want the add to fail")
	}
	if err := ResetConfig(db); err != nil {
		t.Fatal(err)
	}
	if add, err := AddSampleOnce(db); err != nil || add.Added {
		t.Fatalf("AddSampleOnce after the reset = %+v, %v; want nothing added", add, err)
	}
	ds := storedDashboards(t, db)
	if len(ds) != 2 || ds[0]["name"] != "Sample 3.2" || ds[1]["name"] != "Admin tools 3.2" {
		t.Fatalf("after the reset: %d dashboards %v", len(ds), ds)
	}
	if armedText(t, db) != "" {
		t.Fatal("a reset armed the added notice")
	}
}

// Two starts at once on the same data: the one whose write loses (busy) finds the marker the other
// wrote and reports nothing, never a false "couldn't add" warning. A failure with no marker stands.
func TestAddOrSettled_LoserSaysNothingFalse(t *testing.T) {
	db := upgradedDB(t, myDashboard("home", "Home", "/home"))
	busy := errors.New("database is locked (SQLITE_BUSY)")
	if _, err := addOrSettled(db, func() (SampleAdd, error) { return SampleAdd{}, busy }); !errors.Is(err, busy) {
		t.Fatalf("no marker: err = %v, want the failure", err)
	}
	// The other start wins: its marker is there when this one's write fails.
	add, err := addOrSettled(db, func() (SampleAdd, error) {
		if err := markSampleAdded(db); err != nil {
			t.Fatal(err)
		}
		return SampleAdd{}, busy
	})
	if err != nil || add.Added {
		t.Fatalf("loser = %+v, %v; want nothing added and no error", add, err)
	}
}
