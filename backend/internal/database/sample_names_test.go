package database

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Owner, 2026-12-09 ("yes"): the two dashboards are always "Sample 3.2" at /sample-3-2 and "Admin tools 3.2" at
// /admin-tools-3-2, whichever way HOPS adds them: a fresh install (TestFreshInstall_SeedsNativeV3Sample), an upgrade's
// one-time add (TestAddSampleOnce_Upgrade) and a factory reset (here). The Sample's own words that point at a dashboard
// stay true when the clash rule gives it the next free name: they say "this dashboard", never a name.
func TestSampleNamesOnAFactoryReset(t *testing.T) {
	db, err := Initialize(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE config SET data = '{"custom":true}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := ResetConfig(db); err != nil {
		t.Fatal(err)
	}
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range doc["dashboards"].([]any) {
		d := x.(configdoc.Obj)
		got = append(got, fmt.Sprint(d["name"], " ", d["path"]))
	}
	if strings.Join(got, ", ") != "Sample 3.2 /sample-3-2, Admin tools 3.2 /admin-tools-3-2" {
		t.Fatalf("a factory reset wrote %q", got)
	}
	if strings.Contains(SampleConfig, "beside Admin tools") || !strings.Contains(SampleConfig, "beside this dashboard") {
		t.Fatal("the Admin tools note must point at its row by \"this dashboard\", which stays true under any name")
	}
}
