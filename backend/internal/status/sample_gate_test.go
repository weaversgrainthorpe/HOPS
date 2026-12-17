package status

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The 3.2 Sample's status checks are off at the dashboard (Task 124), so the checker itself is
// asked here: with the global setting On, what would it probe? (Nothing here probes anything.)

// sampleWith is the shipped Sample, changed by edit before it is stored.
func sampleWith(t *testing.T, edit func(doc configdoc.Obj)) *Checker {
	t.Helper()
	doc, err := sampleplace.SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(doc)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	c, _, svc := newTestCheckerRaw(t, string(b))
	// The global setting's default is On. It is read, never set: setting it starts a real pass,
	// which would contact the Sample's public sites.
	if !svc.Bool(settings.KeyStatusChecksEnabled) {
		t.Fatal("the global status-check setting is not On by default")
	}
	return c
}

func probedIDs(t *testing.T, c *Checker) []string {
	t.Helper()
	entries, err := c.entriesToCheck()
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	sort.Strings(ids)
	return ids
}

func setDashboardGates(doc configdoc.Obj, v any) {
	for _, d := range doc["dashboards"].([]any) {
		d.(configdoc.Obj)["settings"].(configdoc.Obj)["statusChecksEnabled"] = v
	}
}

// As shipped: nothing is probed. Turning the dashboard's status checks On (what the notes tell you
// to do) probes exactly the three Status dots tiles.
func TestSample_DashboardGateStopsEveryCheck(t *testing.T) {
	if got := probedIDs(t, sampleWith(t, nil)); len(got) != 0 {
		t.Fatalf("the shipped Sample probes %v; it must probe nothing", got)
	}
	on := probedIDs(t, sampleWith(t, func(doc configdoc.Obj) { setDashboardGates(doc, nil) }))
	if want := "s32-st-bbc,s32-st-mdn,s32-st-wikipedia"; strings.Join(on, ",") != want {
		t.Fatalf("with the dashboard's status checks On the Sample probes %v, want %s", on, want)
	}
}

// The dashboard's Off stops every tile on it, on every tab and at every folder depth: turn every
// tile in the Sample On, and still nothing is probed until the dashboard gate opens. Which tiles can be probed at all
// is the checker's own rule (store.Checkable), so the spread is counted over what it probes.
func TestSample_DashboardGateCoversEveryTabAndFolder(t *testing.T) {
	everyTileOn := func(doc configdoc.Obj) {
		configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			if n["kind"] == "tile" {
				n["statusCheck"] = configdoc.Obj{"type": "http", "enabled": true, "interval": float64(60)}
			}
			return true
		})
	}
	if got := probedIDs(t, sampleWith(t, everyTileOn)); len(got) != 0 {
		t.Fatalf("with the dashboard gates Off, %d tiles are still probed: %v", len(got), got)
	}
	var doc configdoc.Obj
	all := probedIDs(t, sampleWith(t, func(d configdoc.Obj) {
		everyTileOn(d)
		setDashboardGates(d, nil)
		doc = d
	}))
	probed := map[string]bool{}
	for _, id := range all {
		probed[id] = true
	}
	tabs, deep := map[string]bool{}, 0
	configdoc.Walk(doc, func(_, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if id, _ := n["id"].(string); n["kind"] == "tile" && probed[id] {
			tabs[tab["id"].(string)] = true
			if len(path) >= 2 {
				deep++
			}
		}
		return true
	})
	// The test means something only if the Sample spreads checkable tiles over tabs and nested folders.
	if len(all) < 20 || len(tabs) < 3 || deep == 0 {
		t.Fatalf("the Sample has %d checkable tiles on %d tabs (%d in a folder in a folder); the test needs more", len(all), len(tabs), deep)
	}
}
