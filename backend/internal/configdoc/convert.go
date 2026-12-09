package configdoc

import (
	"encoding/json"
	"fmt"
	"strings"
)

// JSONForm is o as stored data has it: a deep copy through JSON, so every number is a float64 and every
// object an Obj, whatever an in-memory step wrote. A step that hands its result on to another reader
// (the store's converter) passes it through this first.
func JSONForm(o Obj) (Obj, error) { return deepCopy(o) }

func deepCopy(o Obj) (Obj, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var out Obj
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SizeChange records one v2 tile whose size HOPS does not recognise (not
// small, medium or large, nor missing/empty), which the converter set to
// Medium (a cosmetic value must not block the release migration,
// but the change is reported, never silent). Path is the tile's v2 path.
type SizeChange struct {
	Path        string `json:"path"`
	DashboardID string `json:"dashboardId"`
	TileID      string `json:"tileId"`
	TileName    string `json:"tileName"`
	OldSize     any    `json:"oldSize"`
}

// MigrateV2 deep-copies v2 and returns the v3 document, exactly as
// MigrateV2Full does, without the reports. Callers that store the result
// use MigrateV2Full and VerifyMigrationFull.
func MigrateV2(v2 Obj) (Obj, error) {
	doc, _, _, err := MigrateV2Full(v2)
	return doc, err
}

// MigrateV2Renaming is MigrateV2Full without the size report: its result
// verifies with VerifyMigration only when no tile size was normalised.
func MigrateV2Renaming(v2 Obj) (Obj, []Rename, error) {
	doc, renames, _, err := MigrateV2Full(v2)
	return doc, renames, err
}

// MigrateV2Full deep-copies v2, gives every repeated id a new deterministic
// one (see renameDuplicates) and converts the result to v3. It returns the
// renames and the normalised tile sizes in document order;
// VerifyMigrationFull checks the result against both. It never mutates its
// input.
func MigrateV2Full(v2 Obj) (Obj, []Rename, []SizeChange, error) {
	doc, renames, sizes, _, err := migrateV2(v2)
	return doc, renames, sizes, err
}

// MigrateV2WithLayout is MigrateV2Full, also returning what its closing layout
// upgrade did (LayoutUpgrade), so a caller can list it as MigrateOnStartup does.
func MigrateV2WithLayout(v2 Obj) (Obj, []Rename, []SizeChange, LayoutUpgrade, error) {
	return migrateV2(v2)
}

// migrateV2 is MigrateV2Full, also returning what the closing layout upgrade
// did (the folders it made bigger are reported to the user at start-up).
func migrateV2(v2 Obj) (Obj, []Rename, []SizeChange, LayoutUpgrade, error) {
	var lu LayoutUpgrade
	cp, err := deepCopy(v2)
	if err != nil {
		return nil, nil, nil, lu, fmt.Errorf("configdoc: copy v2 document: %w", err)
	}
	dashes, present := cp["dashboards"]
	var in []any
	if present && dashes != nil {
		var ok bool
		if in, ok = dashes.([]any); !ok {
			return nil, nil, nil, lu, fmt.Errorf("configdoc: dashboards is %T, want array", dashes)
		}
	}
	renames := renameDuplicates(cp)
	var sizes []SizeChange
	out := make([]any, 0, len(in))
	for i, d := range in {
		dm, ok := d.(Obj)
		if !ok {
			return nil, nil, nil, lu, fmt.Errorf("configdoc: dashboards[%d] is %T, want object", i, d)
		}
		nd, sc, err := convertDashboard(dm, fmt.Sprintf("dashboards[%d]", i))
		if err != nil {
			return nil, nil, nil, lu, fmt.Errorf("configdoc: dashboards[%d]: %w", i, err)
		}
		out = append(out, nd)
		sizes = append(sizes, sc...)
	}
	cp["dashboards"] = out
	cp["schemaVersion"] = SchemaVersion
	cp[LayoutVersionKey] = legacyLayoutVersion
	// The converter lays out as 3.1 did; the one 2 → 3 upgrade then brings
	// the result to the current form (24 → 48 columns, sizes doubled).
	up, lu, err := UpgradeLayout(cp)
	if err != nil {
		return nil, nil, nil, lu, fmt.Errorf("configdoc: upgrade the converted layout: %w", err)
	}
	return up, renames, sizes, lu, nil
}

// ConvertDashboardV2 is ConvertDashboardV2Full without the size report.
func ConvertDashboardV2(d Obj) (Obj, error) {
	nd, _, err := ConvertDashboardV2Full(d)
	return nd, err
}

// ConvertDashboardV2Full converts one v2 dashboard (deep copy) to v3 with
// revision 1 and all-null settings. The size report's paths treat it as
// dashboards[0] of a one-dashboard document. It is the v2 import path, so a
// tile url outside the allow-list (javascript:, data:, …) is refused here
// with a *VerifyError, as a v3 import is. The whole-document startup
// migration (MigrateV2Full) keeps such a tile; the dashboard shows it as an
// address that does not open, and later saves keep it while it is unchanged
// (KeptURLs).
func ConvertDashboardV2Full(d Obj) (Obj, []SizeChange, error) {
	cp, err := deepCopy(d)
	if err != nil {
		return nil, nil, fmt.Errorf("configdoc: copy dashboard: %w", err)
	}
	nd, sizes, err := convertDashboard(cp, "dashboards[0]")
	if err != nil {
		return nil, nil, err
	}
	if nd, err = UpgradeDashboardLayout(nd); err != nil {
		return nil, nil, fmt.Errorf("configdoc: upgrade the converted layout: %w", err)
	}
	v := &verifier{}
	v.checkTileURLs(nd)
	if len(v.problems) > 0 {
		return nil, nil, &VerifyError{Problems: v.problems, Plain: v.plain}
	}
	return nd, sizes, nil
}

// convertDashboard converts an already-copied dashboard in place.
func convertDashboard(d Obj, path string) (Obj, []SizeChange, error) {
	// v2's perTabBackgrounds switch is written straight into the background form:
	// when it was off, each tab background becomes {inherit: true, …picture}
	// (kept, not shown); the switch itself is dropped.
	perTab := tabBackgroundsActive(d)
	delete(d, legacyPerTabKey)
	tabs, err := listOf(d, "tabs")
	if err != nil {
		return nil, nil, err
	}
	var sizes []SizeChange
	newTabs := make([]any, 0, len(tabs))
	for i, t := range tabs {
		tm, ok := t.(Obj)
		if !ok {
			return nil, nil, fmt.Errorf("tabs[%d] is %T, want object", i, t)
		}
		nt, sc, err := convertTab(tm, perTab, fmt.Sprintf("%s.tabs[%d]", path, i))
		if err != nil {
			return nil, nil, fmt.Errorf("tabs[%d]: %w", i, err)
		}
		newTabs = append(newTabs, nt)
		sizes = append(sizes, sc...)
	}
	dashID, _ := d["id"].(string)
	for i := range sizes {
		sizes[i].DashboardID = dashID
	}
	d["tabs"] = newTabs
	d["revision"] = 1
	settings := Obj{}
	for _, k := range settingsKeys {
		settings[k] = nil
	}
	d["settings"] = settings
	// Every tab is a grid tab: no dashboard default layout.
	delete(d, "defaultLayout")
	trimTileURLs(d)
	return d, sizes, nil
}

// trimTileURLs strips leading/trailing whitespace from every tile's url and
// awayUrl. v2 stored whatever was typed; a stray space around an otherwise
// valid address must not make the upgrade or an import refuse the tile.
func trimTileURLs(d Obj) {
	Walk(Obj{"dashboards": []any{d}}, func(_, _ Obj, _ []Obj, n Obj) bool {
		if n["kind"] != "tile" {
			return true
		}
		for _, k := range []string{"url", AwayURLKey} {
			if s, ok := n[k].(string); ok {
				n[k] = strings.TrimSpace(s)
			}
		}
		return true
	})
}

func listOf(o Obj, key string) ([]any, error) {
	v, ok := o[key]
	if !ok || v == nil {
		return nil, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s is %T, want array", key, v)
	}
	return l, nil
}

func convertTab(t Obj, perTab bool, path string) (Obj, []SizeChange, error) {
	groups, err := listOf(t, "groups")
	if err != nil {
		return nil, nil, err
	}
	delete(t, "groups")
	children := make([]any, 0, len(groups))
	sizes := make([][2]int, len(groups))
	medium := legacySpans["medium"]
	for i, g := range groups {
		gm, ok := g.(Obj)
		if !ok {
			return nil, nil, fmt.Errorf("groups[%d] is %T, want object", i, g)
		}
		perRow := groupWidth(gm)
		n := 0
		if es, ok := gm["entries"].([]any); ok {
			n = len(es)
		}
		// The folder's open box on the tab: v2's footprint, perRow
		// Medium tiles wide, so groups that sat side by side in v2 still do,
		// and tall enough that every entry shows on page 1 at every grid width
		// (the padding takes a column, so a full v2 row wraps to a second
		// one). Never below the open-folder minimum (FolderBoxFor).
		w, h := legacyFolderBoxFor(Obj{"contentSize": "medium"}, n, perRow*medium)
		sizes[i] = [2]int{w, h}
	}
	placed := packRowMajor(sizes, legacyColumns)
	var changed []SizeChange
	for i, g := range groups {
		f, sc, err := convertGroup(g.(Obj), placed[i], fmt.Sprintf("%s.groups[%d]", path, i))
		if err != nil {
			return nil, nil, fmt.Errorf("groups[%d]: %w", i, err)
		}
		children = append(children, f)
		changed = append(changed, sc...)
	}
	// Every tab is a grid tab: no per-tab layout or design width.
	delete(t, "layout")
	delete(t, "designWidth")
	delete(t, legacyEnabledKey)
	if bg, has := t["background"]; has && !perTab {
		f, err := inheritForm(bg)
		if err != nil {
			return nil, nil, err
		}
		t["background"] = f
	}
	t["root"] = Obj{"columns": legacyColumns, "children": children}
	return t, changed, nil
}

// groupWidth is a v2 group's width in tiles per row (a v2 row held 12 tiles).
func groupWidth(g Obj) int {
	switch g["width"] {
	case "half":
		return 6
	case "third":
		return 4
	}
	return 12
}

func placement(x, y, w, h int) Obj {
	return Obj{"x": x, "y": y, "w": w, "h": h}
}

// convertGroup turns a v2 group into a folder placed at p: Medium on the
// tab, Medium contents, and its entries as an ordered list of tiles with no
// placements, in v2 entry order (array order; v2 `order` is carried, never
// used to re-sort). A tile size HOPS does not recognise becomes Medium and is
// reported.
func convertGroup(g Obj, p [4]int, path string) (Obj, []SizeChange, error) {
	entries, err := listOf(g, "entries")
	if err != nil {
		return nil, nil, err
	}
	delete(g, "entries")
	var changed []SizeChange
	tiles := make([]any, 0, len(entries))
	for i, e := range entries {
		em, ok := e.(Obj)
		if !ok {
			return nil, nil, fmt.Errorf("entries[%d] is %T, want object", i, e)
		}
		em["kind"] = "tile"
		if !legacySizeKnown(em["size"]) {
			id, _ := em["id"].(string)
			name, _ := em["name"].(string)
			changed = append(changed, SizeChange{Path: fmt.Sprintf("%s.entries[%d]", path, i),
				TileID: id, TileName: name, OldSize: em["size"]})
			em["size"] = "medium"
		}
		pinStatusCheck(em)
		// The 2.x editor's drag tag, saved by accident: nothing reads it.
		delete(em, "_sourceGroupId")
		tiles = append(tiles, em)
	}
	g["kind"] = "folder"
	// A group's text colour is kept, also with no colour of its own (which
	// HOPS 2 never showed): the closing layout upgrade names each such folder
	// for the report (textColorNowShown).
	delete(g, "layout")
	g["size"] = "medium"
	g["contentSize"] = "medium"
	if c, _ := g["collapsed"].(bool); c {
		g["display"] = "collapsed"
	} else {
		g["display"] = "expanded"
	}
	// A v2 folder-style group is Flat; every other
	// converted folder (v2 header groups, Homer, Dashy, Heimdall) Rounded.
	if g["displayStyle"] == "folder" {
		g["shape"] = ShapeCreated
	} else {
		g["shape"] = ShapeConverted
	}
	// The v2 keys are now mapped to v3 fields (display, shape, placement); drop
	// them so nothing can read a stale second copy.
	delete(g, "collapsed")
	delete(g, "displayStyle")
	delete(g, "width")
	g["showTitle"] = true
	g["placement"] = placement(p[0], p[1], p[2], p[3])
	g["content"] = Obj{"children": tiles}
	return g, changed, nil
}

// pinStatusCheck keeps v2's status-check behaviour across the upgrade. v2.2.1
// checked a tile only when its own statusCheck.enabled was true, so:
//   - a ticked tile is pinned On (enabled true);
//   - every other tile (unticked, missing, null) is pinned Off (enabled
//     false), keeping its other statusCheck fields.
//
// A wrong-typed statusCheck is left for verify to report. A note tile is never
// checked whatever it says, so it is left exactly as it was.
func pinStatusCheck(tile Obj) {
	if t, _ := tile["type"].(string); t == "note" {
		return
	}
	sc, present := tile["statusCheck"]
	if !present || sc == nil {
		tile["statusCheck"] = Obj{"enabled": false}
		return
	}
	scm, ok := sc.(Obj)
	if !ok {
		return
	}
	scm["enabled"] = scm["enabled"] == true
}

// packRowMajor shelf-packs (w,h) sizes left to right into columns, starting a
// new shelf at y = max(y+h) of the current shelf when an item does not fit.
func packRowMajor(sizes [][2]int, columns int) [][4]int {
	out := make([][4]int, len(sizes))
	x, shelfY, shelfBottom := 0, 0, 0
	for i, s := range sizes {
		w, h := s[0], s[1]
		if x+w > columns && x > 0 {
			shelfY = shelfBottom
			x = 0
		}
		out[i] = [4]int{x, shelfY, w, h}
		x += w
		shelfBottom = max(shelfBottom, shelfY+h)
	}
	return out
}
