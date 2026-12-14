package configdoc

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// statusCase is one row of the old copy's own gate cases,
// testdata/status_checks_old_copy_cases.json: the forms only the old copy can
// hold. Conventions: global true/false; dashboardOverride, tab and each of
// folders (outermost first) false = Disabled, true or null (the key absent) =
// Enabled, "invalid" = the wrong-typed value "yes"; tile true / false / null
// (statusCheck.enabled), "absent" (no statusCheck), "noEnabled" (statusCheck
// with no enabled) or "invalid" (enabled "yes"); fixed ids d / t / f0..fN / x;
// sourceId is "" for global, d / t / x, f<sourceIdx> for a folder, or given.
// The matrix every side shares, in the tables' typed form, is
// ../store/testdata/status_checks_cases.json (sharedStatusCases).
type statusCase struct {
	Name              string            `json:"name"`
	Global            bool              `json:"global"`
	DashboardOverride *bool             `json:"dashboardOverride"`
	Tab               json.RawMessage   `json:"tab"`
	Folders           []json.RawMessage `json:"folders"`
	Tile              json.RawMessage   `json:"tile"`
	Want              struct {
		On        bool    `json:"on"`
		Source    string  `json:"source"`
		SourceIdx *int    `json:"sourceIdx"`
		SourceID  *string `json:"sourceId"`
	} `json:"want"`
}

func loadStatusCases(t *testing.T) []statusCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/status_checks_old_copy_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []statusCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("status_checks_old_copy_cases.json has no cases")
	}
	return append(cases, sharedStatusCases(t)...)
}

// sharedStatusCases is the shared gate matrix (the tables' typed form, run by store.CheckedTiles and the browser's
// gatesAbove too) in the old copy's form: a gate that is true is absent here, so both spellings stay covered
// (the old copy's own cases have true and null).
func sharedStatusCases(t *testing.T) []statusCase {
	t.Helper()
	raw, err := os.ReadFile("../store/testdata/status_checks_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var typed []struct {
		Name      string `json:"name"`
		Global    bool   `json:"global"`
		Dashboard bool   `json:"dashboard"`
		Tab       bool   `json:"tab"`
		Folders   []bool `json:"folders"`
		Tile      bool   `json:"tile"`
		Want      struct {
			On        bool   `json:"on"`
			Source    string `json:"source"`
			SourceIdx *int   `json:"sourceIdx"`
		} `json:"want"`
	}
	if err := json.Unmarshal(raw, &typed); err != nil {
		t.Fatal(err)
	}
	if len(typed) == 0 {
		t.Fatal("the shared status_checks_cases.json has no cases")
	}
	gate := func(enabled bool) json.RawMessage {
		if enabled {
			return json.RawMessage("null")
		}
		return json.RawMessage("false")
	}
	out := make([]statusCase, 0, len(typed))
	for _, c := range typed {
		sc := statusCase{Name: "shared: " + c.Name, Global: c.Global, Tab: gate(c.Tab),
			Tile: json.RawMessage(strconv.FormatBool(c.Tile))}
		if !c.Dashboard {
			off := false
			sc.DashboardOverride = &off
		}
		for _, f := range c.Folders {
			sc.Folders = append(sc.Folders, gate(f))
		}
		sc.Want.On, sc.Want.Source, sc.Want.SourceIdx = c.Want.On, c.Want.Source, c.Want.SourceIdx
		out = append(out, sc)
	}
	return out
}

func TestEffectiveStatusChecks_SharedMatrix(t *testing.T) {
	for _, c := range loadStatusCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			svc := newSvc(t)
			if err := svc.Set(settings.KeyStatusChecksEnabled, strconv.FormatBool(c.Global)); err != nil {
				t.Fatal(err)
			}
			dash := Obj{"id": "d", "settings": Obj{"statusChecksEnabled": nil}}
			if c.DashboardOverride != nil {
				dash["settings"].(Obj)["statusChecksEnabled"] = *c.DashboardOverride
			}
			// container sets a tab/folder level: true/false, null = absent
			// (Enabled), "invalid" = the wrong-typed value "yes".
			container := func(o Obj, raw json.RawMessage) {
				switch strings.TrimSpace(string(raw)) {
				case "null", "":
				case "true":
					o["statusChecksEnabled"] = true
				case "false":
					o["statusChecksEnabled"] = false
				case `"invalid"`:
					o["statusChecksEnabled"] = "yes"
				default:
					t.Fatalf("unknown level form %s", raw)
				}
			}
			tab := Obj{"id": "t"}
			container(tab, c.Tab)
			var chain []Obj
			for i, f := range c.Folders {
				fo := Obj{"id": fmt.Sprintf("f%d", i), "kind": "folder"}
				container(fo, f)
				chain = append(chain, fo)
			}
			tile := Obj{"id": "x", "kind": "tile"}
			switch strings.TrimSpace(string(c.Tile)) {
			case `"absent"`:
			case `"noEnabled"`:
				tile["statusCheck"] = Obj{"type": "http"}
			case "null", "":
				tile["statusCheck"] = Obj{"type": "http", "enabled": nil}
			case "true":
				tile["statusCheck"] = Obj{"type": "http", "enabled": true}
			case "false":
				tile["statusCheck"] = Obj{"type": "http", "enabled": false}
			case `"invalid"`:
				tile["statusCheck"] = Obj{"type": "http", "enabled": "yes"}
			default:
				t.Fatalf("unknown tile form %s", c.Tile)
			}

			on, src, id := EffectiveStatusChecks(svc, dash, tab, chain, tile)

			wantID := map[string]string{"global": "", "dashboard": "d", "tab": "t", "tile": "x"}[c.Want.Source]
			if c.Want.Source == "folder" {
				if c.Want.SourceIdx == nil {
					t.Fatal("folder source needs sourceIdx")
				}
				wantID = fmt.Sprintf("f%d", *c.Want.SourceIdx)
			}
			if c.Want.SourceID != nil {
				wantID = *c.Want.SourceID
			} else if c.Want.Source == "invalid" {
				t.Fatal("invalid source needs sourceId")
			}
			if on != c.Want.On || string(src) != c.Want.Source || id != wantID {
				t.Errorf("got (%v, %q, %q), want (%v, %q, %q)", on, src, id, c.Want.On, c.Want.Source, wantID)
			}
		})
	}
}

// Every "absent" form of a tile (no statusCheck, null, no enabled, enabled
// null or false) is Off, under open gates as under Disabled ones. A tile is On
// only with enabled true. A nil tile (no tile level, e.g. an id not in the
// config) consults the gates alone.
func TestEffectiveStatusChecks_TileForms(t *testing.T) {
	svc := newSvc(t)
	dash := Obj{"id": "d", "settings": Obj{"statusChecksEnabled": true}}
	folders := []Obj{{"id": "f0", "statusChecksEnabled": true}}
	for i, tile := range []Obj{
		{"id": "x"},
		{"id": "x", "statusCheck": nil},
		{"id": "x", "statusCheck": Obj{"type": "http"}},
		{"id": "x", "statusCheck": Obj{"enabled": nil}},
		{"id": "x", "statusCheck": Obj{"enabled": false}},
	} {
		on, src, id := EffectiveStatusChecks(svc, dash, Obj{"id": "t"}, folders, tile)
		if on || src != SourceTile || id != "x" {
			t.Errorf("off form %d: got (%v, %q, %q), want off/tile x", i, on, src, id)
		}
	}
	on, src, id := EffectiveStatusChecks(svc, dash, Obj{"id": "t", "statusChecksEnabled": nil}, folders,
		Obj{"id": "x", "statusCheck": Obj{"enabled": true}})
	if !on || src != SourceTile || id != "x" {
		t.Errorf("tile on: got (%v, %q, %q), want on/tile x", on, src, id)
	}
	on, src, id = EffectiveStatusChecks(svc, nil, nil, nil, nil)
	if !on || src != SourceGlobal || id != "" {
		t.Errorf("all nil: got (%v, %q, %q), want open gates", on, src, id)
	}
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	on, src, id = EffectiveStatusChecks(svc, nil, nil, nil, nil)
	if on || src != SourceGlobal || id != "" {
		t.Errorf("global disabled, nil tile: got (%v, %q, %q)", on, src, id)
	}
}

// A wrong-typed stored value (never written: verify rejects it) makes the
// tile off with source "invalid" naming that level, and the WARN is logged
// once per (tile, level) per process, not on every pass.
func TestEffectiveStatusChecks_InvalidIsOffAndWarnsOnce(t *testing.T) {
	buf := captureLogs(t)
	svc := newSvc(t)
	tile := Obj{"id": "warn-once-x", "statusCheck": Obj{"enabled": true}}
	for i := 0; i < 3; i++ {
		on, src, id := EffectiveStatusChecks(svc, Obj{"id": "d"}, Obj{"id": "t"},
			[]Obj{{"id": "f0", "statusChecksEnabled": "yes"}}, tile)
		if on || src != SourceInvalid || id != "f0" {
			t.Fatalf("got (%v, %q, %q), want off/invalid/f0", on, src, id)
		}
	}
	on, src, id := EffectiveStatusChecks(svc, nil, nil, nil, Obj{"id": "warn-once-y", "statusCheck": "on"})
	if on || src != SourceInvalid || id != "warn-once-y" {
		t.Errorf("tile statusCheck string: got (%v, %q, %q)", on, src, id)
	}
	if n := strings.Count(buf.String(), "level=WARN"); n != 2 {
		t.Errorf("want 2 WARN lines (one per tile/level), got %d: %q", n, buf.String())
	}
}

// A wrong-typed dashboard gate reads as Enabled and is logged once per
// dashboard, not once per tile on every checker pass.
func TestEffectiveStatusChecks_WrongTypedDashboardGateWarnsOnce(t *testing.T) {
	buf := captureLogs(t)
	svc := newSvc(t)
	dash := Obj{"id": "warn-once-dash", "settings": Obj{"statusChecksEnabled": "yes"}}
	for i := 0; i < 3; i++ {
		for _, tid := range []string{"a", "b"} {
			on, src, _ := EffectiveStatusChecks(svc, dash, Obj{"id": "t"}, nil, Obj{"id": tid, "statusCheck": Obj{"enabled": true}})
			if !on || src != SourceTile {
				t.Fatalf("got (%v, %q), want checked by the tile", on, src)
			}
		}
	}
	if n := strings.Count(buf.String(), "level=WARN"); n != 1 {
		t.Errorf("want 1 WARN line, got %d: %q", n, buf.String())
	}
}

func TestVerifyDashboard_StatusChecksValues(t *testing.T) {
	mk := func(tabV, folderV, tileSC any) Obj {
		tile := Obj{"kind": "tile", "id": "x"}
		if tileSC != "absent" {
			tile["statusCheck"] = tileSC
		}
		folder := Obj{"kind": "folder", "id": "f", "size": "medium", "contentSize": "medium",
			"placement": Obj{"x": 0, "y": 0, "w": 6, "h": 12},
			"content":   Obj{"children": []any{tile}}}
		if folderV != "absent" {
			folder["statusChecksEnabled"] = folderV
		}
		tab := Obj{"id": "t", "root": Obj{"columns": RootColumns, "children": []any{folder}}}
		if tabV != "absent" {
			tab["statusChecksEnabled"] = tabV
		}
		d := validDashboardForStatusTest()
		d["tabs"] = []any{tab}
		return d
	}
	for _, ok := range []Obj{
		mk("absent", "absent", "absent"),
		mk(true, false, Obj{"enabled": true}),
		mk(false, true, Obj{"type": "http"}),
		mk(nil, nil, nil),
		mk("absent", "absent", Obj{"enabled": nil}),
		mk("absent", "absent", Obj{"enabled": false}),
	} {
		if err := VerifyDashboard(ok); err != nil {
			t.Errorf("valid tri-state rejected: %v", err)
		}
	}
	for name, bad := range map[string]Obj{
		"tab yes":         mk("yes", "absent", "absent"),
		"folder 1":        mk("absent", float64(1), "absent"),
		"tile enabled":    mk("absent", "absent", Obj{"enabled": "yes"}),
		"statusCheck str": mk("absent", "absent", "on"),
	} {
		err := VerifyDashboard(bad)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "true") || !strings.Contains(msg, "false") {
			t.Errorf("%s: unclear message %v", name, err)
		}
	}
}

// validDashboardForStatusTest is a minimal dashboard VerifyDashboard accepts
// (tabs filled in by the caller).
func validDashboardForStatusTest() Obj {
	return Obj{
		"id": "d", "name": "D", "path": "/d", "revision": float64(1),
		"settings": Obj{
			"statusChecksEnabled": nil, "statusCheckIntervalMinutes": nil, "statusCheckTimeoutSeconds": nil,
			"editIdleTimeoutMinutes": nil, "animatedFolderBackgrounds": nil,
		},
	}
}

func TestFindTileWithAncestors(t *testing.T) {
	tile := Obj{"kind": "tile", "id": "x"}
	inner := Obj{"kind": "folder", "id": "f1", "content": Obj{"children": []any{tile}}}
	outer := Obj{"kind": "folder", "id": "f0", "content": Obj{"children": []any{inner}}}
	tab := Obj{"id": "t", "root": Obj{"children": []any{outer}}}
	dash := Obj{"id": "d", "tabs": []any{tab}}
	doc := Obj{"dashboards": []any{dash}}
	d, tb, fs, tl, ok := FindTileWithAncestors(doc, "x")
	if !ok || d["id"] != "d" || tb["id"] != "t" || tl["id"] != "x" || len(fs) != 2 || fs[0]["id"] != "f0" || fs[1]["id"] != "f1" {
		t.Fatalf("got %v %v %v %v %v", d, tb, fs, tl, ok)
	}
	if _, _, _, _, ok := FindTileWithAncestors(doc, "f1"); ok {
		t.Error("a folder id matched as a tile")
	}
}

// IsCheckableTile is the one "could this tile ever be probed" rule (the
// checker, the dead-link report and the blocked report agree on it): a note
// is never checked, and nor is a tile with no URL.
func TestIsCheckableTile(t *testing.T) {
	cases := []struct {
		tile Obj
		want bool
	}{
		{Obj{"kind": "tile", "url": "http://a"}, true},
		{Obj{"kind": "tile", "type": "link", "url": "http://a"}, true},
		{Obj{"kind": "tile", "type": "note", "url": "http://a"}, false},
		{Obj{"kind": "tile", "type": "note"}, false},
		{Obj{"kind": "tile", "type": "sshScript", "url": "http://a"}, false},
		{Obj{"kind": "tile", "url": ""}, false},
		{Obj{"kind": "tile"}, false},
		{Obj{"kind": "tile", "url": 7}, false},
		{nil, false},
	}
	for i, c := range cases {
		if got := IsCheckableTile(c.tile); got != c.want {
			t.Errorf("case %d %v: got %v, want %v", i, c.tile, got, c.want)
		}
	}
}
