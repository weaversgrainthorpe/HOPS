package configdoc

import (
	"fmt"
	"math"
	"strings"
)

// UpgradesFromLayoutVersion is the one earlier layout form UpgradeLayout
// converts (3.0.x and 3.1.x wrote it): start-up and import upgrade it, and
// refuse every other version that is not LayoutVersion.
const UpgradesFromLayoutVersion = 2

// LayoutUpgrade reports what UpgradeLayout did, for the start-up notice and
// the import result: nothing is changed silently.
type LayoutUpgrade struct {
	// Dashboards is how many dashboards were upgraded.
	Dashboards int
	// InnerFoldersClosed is how many folders inside folders were set closed
	// (display "collapsed"); one that was already closed is not counted.
	InnerFoldersClosed int
	// LegacyKeysCleared is how many 2.x leftovers (legacyKeys) were removed.
	LegacyKeysCleared int
	// TextColorsShown lists, by id, each folder, not an outline, with no
	// colour of its own whose saved Light or Dark text colour the older HOPS
	// (3.0, 3.1 or HOPS 2) never showed and
	// 3.2 shows (textColorNowShown): kept, so the report can name each one
	// (owner, 2026-12-09, "Folder text colour kept").
	TextColorsShown []string
	// TextColorsShownOutline lists, by id, each outline folder with a Light
	// or Dark text colour, with a colour of its own or not: 3.1 showed it,
	// 3.0 didn't, and the layout can't tell which wrote it (review L3).
	TextColorsShownOutline []string
	// FoldersGrown lists each tab-level folder made bigger, once, because its
	// doubled box was below the 3.2 minimum (ruling E: a folder holding
	// folders needs room for one open with a row of its tiles), with the
	// neighbours it pushed aside moved by the editor's rule (GrowFolderMinimums).
	FoldersGrown []FolderGrowth
}

// legacyKeys are 2.x keys that early 3.0 builds carried over unconverted: a
// group's collapsed, displayStyle and width (superseded by display, shape and
// placement) and the 2.x editor's drag tag _sourceGroupId. Nothing reads them,
// so dropping them draws nothing differently; the upgrade's protected copy
// keeps the originals.
var legacyKeys = map[string][]string{
	"folder": {"collapsed", "displayStyle", "width", "_sourceGroupId"},
	"tile":   {"_sourceGroupId"},
}

// hasOwnColour reports whether n has a colour of its own: a non-empty color.
func hasOwnColour(n Obj) bool {
	s, ok := n["color"].(string)
	return ok && strings.TrimSpace(s) != ""
}

// textColorNowShown reports whether n is a folder, not an outline, with no
// colour of its own and a Light or Dark textColor. 3.0, 3.1 (and HOPS 2) drew
// such a folder's text in the theme's colour whatever textColor said; 3.2
// shows it. The upgrade keeps it (owner, 2026-12-09: "no - it keeps it so the
// colour is shown - yes there should be a note to check"), and names the
// folder so the report can say its text may look different. Auto looks the
// same, and a coloured folder's was already shown; tiles and tabs are
// untouched; an outline is textColorOutline's. A value that is not one of
// TextColors is kept too, for verify to refuse, naming it, as 3.1 did.
func textColorNowShown(n Obj) bool {
	if n["kind"] != "folder" || isOutline(n) || hasOwnColour(n) {
		return false
	}
	return lightOrDark(n)
}

// textColorOutline reports whether n is an outline folder with a Light or
// Dark textColor, with a colour of its own or not (review L3): 3.1 drew it as
// chosen (see-through, so no colour to contrast with), but 3.0 drew no
// outline's text colour, so 3.2 shows one 3.0 never did. Which release wrote
// the layout is the store's to tell.
func textColorOutline(n Obj) bool {
	return n["kind"] == "folder" && isOutline(n) && lightOrDark(n)
}

func isOutline(n Obj) bool { return n["shape"] == ShapeOutline }

func lightOrDark(n Obj) bool {
	tc, _ := n["textColor"].(string)
	return tc == "light" || tc == "dark"
}

// noteTextColorShown adds n's id to res when textColorNowShown, or to its
// outline list when textColorOutline.
func noteTextColorShown(n Obj, res *LayoutUpgrade) {
	id, _ := n["id"].(string)
	switch {
	case textColorNowShown(n):
		res.TextColorsShown = append(res.TextColorsShown, id)
	case textColorOutline(n):
		res.TextColorsShownOutline = append(res.TextColorsShownOutline, id)
	}
}

// clearLegacyKeys removes n's legacyKeys and returns how many it removed.
func clearLegacyKeys(n Obj) int {
	k, _ := n["kind"].(string)
	cleared := 0
	for _, key := range legacyKeys[k] {
		if _, has := n[key]; has {
			delete(n, key)
			cleared++
		}
	}
	return cleared
}

// UpgradeLayout turns a layoutVersion 2 document (3.0.x and 3.1.x: 24 columns,
// sizes 1/2/4 cells) into layoutVersion 3 (48 columns, sizes 2/3/4/6/8)
// exactly: every tab-level placement's x, y, w and h doubles (z and every
// other key stay), every tab's root.columns goes 24 → 48, every folder below
// tab level is set closed (display "collapsed", no openSize: 3.1 drilled into
// them), the 2.x leftovers in legacyKeys are removed from every item, each
// folder whose kept text colour 3.2 now shows is named (textColorNowShown),
// every tab-level folder below the 3.2 minimum (ruling E:
// room for a folder inside it open) is made bigger once with its neighbours
// pushed aside (LayoutUpgrade.FoldersGrown), and layoutVersion becomes 3.
// Nothing else changes, so a doubled layout draws identically at the same
// screen size, but for those folders and the text colours now shown.
//
// It is pure: doc is never mutated, the result shares nothing with it, and an
// error leaves nothing half-done. It refuses a document that is not at
// layoutVersion 2, naming the version it found.
func UpgradeLayout(doc Obj) (Obj, LayoutUpgrade, error) {
	var res LayoutUpgrade
	if raw, has := doc[LayoutVersionKey]; !has {
		return nil, res, fmt.Errorf("configdoc: cannot upgrade a document with no %s (want layout version 2)", LayoutVersionKey)
	} else if n, ok := LayoutVersionOf(doc); !ok || n != UpgradesFromLayoutVersion {
		return nil, res, fmt.Errorf("configdoc: cannot upgrade layout version %s (only version 2 upgrades to %d)", trunc(show(raw)), LayoutVersion)
	}
	out, err := deepCopy(doc)
	if err != nil {
		return nil, res, fmt.Errorf("configdoc: copy document: %w", err)
	}
	dashes, ok := asList(out["dashboards"])
	if !ok {
		return nil, res, fmt.Errorf("configdoc: dashboards is %T, want array", out["dashboards"])
	}
	for i, d := range dashes {
		dm, ok := d.(Obj)
		if !ok {
			return nil, res, fmt.Errorf("configdoc: dashboards[%d] is %T, want object", i, d)
		}
		r, err := upgradeDashboardInPlace(dm, true)
		if err != nil {
			if le, ok := err.(*LayoutUpgradeError); ok {
				le.Dashboard = i
			}
			return nil, res, fmt.Errorf("configdoc: dashboards[%d]: %w", i, err)
		}
		res.Dashboards++
		res.InnerFoldersClosed += r.InnerFoldersClosed
		res.LegacyKeysCleared += r.LegacyKeysCleared
		res.TextColorsShown = append(res.TextColorsShown, r.TextColorsShown...)
		res.TextColorsShownOutline = append(res.TextColorsShownOutline, r.TextColorsShownOutline...)
		res.FoldersGrown = append(res.FoldersGrown, r.FoldersGrown...)
	}
	out[LayoutVersionKey] = LayoutVersion
	return out, res, nil
}

// UpgradeDashboardLayout is UpgradeLayout for one layoutVersion 2 dashboard
// (an import of a single dashboard, or the converter's output). It returns an
// upgraded copy and never mutates d. It does not make folders bigger: the
// import does that next (GrowFolderMinimums) and lists each one.
func UpgradeDashboardLayout(d Obj) (Obj, error) {
	cp, err := deepCopy(d)
	if err != nil {
		return nil, fmt.Errorf("configdoc: copy dashboard: %w", err)
	}
	if _, err := upgradeDashboardInPlace(cp, false); err != nil {
		return nil, err
	}
	return cp, nil
}

// LayoutUpgradeError is why one dashboard's layout couldn't be upgraded, for
// the reader's refusal: which dashboard (its place in dashboards; UpgradeLayout
// sets it, UpgradeDashboardLayout leaves 0) and which tab (-1: not one tab's),
// and, when the tab's grid isn't 3.1's 24 columns, the width it has. Error is
// the technical side, as before.
type LayoutUpgradeError struct {
	Dashboard int
	Tab       int
	// ColumnsWrong: the tab grid isn't 24 columns wide; Columns is its width,
	// when it is a number (ColumnsKnown).
	ColumnsWrong, ColumnsKnown bool
	Columns                    float64
	err                        error
}

func (e *LayoutUpgradeError) Error() string { return e.err.Error() }

func layoutErr(tab int, format string, args ...any) *LayoutUpgradeError {
	return &LayoutUpgradeError{Tab: tab, err: fmt.Errorf(format, args...)}
}

// upgradeDashboardInPlace upgrades an already-copied dashboard and returns
// what it did (Dashboards is left 0). A refusal is a *LayoutUpgradeError.
func upgradeDashboardInPlace(d Obj, grow bool) (LayoutUpgrade, error) {
	var res LayoutUpgrade
	tabs, ok := asList(d["tabs"])
	if !ok {
		return res, layoutErr(-1, "tabs is %T, want array", d["tabs"])
	}
	for j, t := range tabs {
		tm, ok := t.(Obj)
		if !ok {
			return res, layoutErr(-1, "tabs[%d] is %T, want object", j, t)
		}
		root, ok := tm["root"].(Obj)
		if !ok {
			return res, layoutErr(j, "tabs[%d]: root is %T, want object", j, tm["root"])
		}
		if n, ok := numberValue(root["columns"]); !ok || n != legacyColumns {
			e := layoutErr(j, "tabs[%d]: root columns is %s, want %d", j, trunc(show(root["columns"])), legacyColumns)
			e.ColumnsWrong, e.Columns, e.ColumnsKnown = true, n, ok
			return res, e
		}
		root["columns"] = RootColumns
		kids, ok := asList(root["children"])
		if !ok {
			return res, layoutErr(j, "tabs[%d]: children is %T, want array", j, root["children"])
		}
		for i, k := range kids {
			km, ok := k.(Obj)
			if !ok {
				return res, layoutErr(j, "tabs[%d].children[%d] is %T, want object", j, i, k)
			}
			if err := doublePlacement(km); err != nil {
				return res, layoutErr(j, "tabs[%d].children[%d]: %w", j, i, err)
			}
			res.LegacyKeysCleared += clearLegacyKeys(km)
			noteTextColorShown(km, &res)
			if km["kind"] == "folder" {
				if err := closeInnerFolders(km, &res); err != nil {
					return res, layoutErr(j, "tabs[%d].children[%d]: %w", j, i, err)
				}
			}
		}
	}
	// Ruling E: a folder's minimum counts the room a folder inside it needs
	// open (its chrome around a row of its tiles), which 3.1's did not. A box
	// the doubling leaves below it is made bigger once, here, its neighbours
	// pushed aside (B3 in the upgrade proof); each is reported. A single
	// dashboard (an import) is grown by the import, which lists it.
	if grow {
		res.FoldersGrown = GrowFolderMinimums(d)
	}
	return res, nil
}

// grownExpectation is the tab-level placements an upgrade must give tab
// `before` (layout 2): each doubled, then GrowFolderMinimums on that, by id.
// VerifyLayoutUpgrade compares against it.
func grownExpectation(before Obj) map[string]Obj {
	out := map[string]Obj{}
	cp, err := deepCopy(Obj{"t": before})
	if err != nil {
		return out
	}
	tb, _ := cp["t"].(Obj)
	root, _ := tb["root"].(Obj)
	kids, _ := asList(root["children"])
	for _, k := range kids {
		km, _ := k.(Obj)
		pm, _ := km["placement"].(Obj)
		if pm == nil {
			continue
		}
		for _, key := range []string{"x", "y", "w", "h"} {
			if n, ok := numberValue(pm[key]); ok {
				pm[key] = n * 2
			}
		}
	}
	GrowFolderMinimums(Obj{"tabs": []any{tb}})
	for _, k := range kids {
		km, _ := k.(Obj)
		if id, ok := km["id"].(string); ok {
			if pm, ok := km["placement"].(Obj); ok {
				out[id] = pm
			}
		}
	}
	return out
}

// doublePlacement doubles a tab-level item's x, y, w and h in place. The
// stored form of each number (int from the converter, float64 from JSON) is
// kept; anything that is not a whole number is an error.
func doublePlacement(n Obj) error {
	pm, ok := n["placement"].(Obj)
	if !ok {
		return fmt.Errorf("placement is %s, want an object with whole-number x, y, w, h", trunc(show(n["placement"])))
	}
	doubled := map[string]any{}
	for _, k := range []string{"x", "y", "w", "h"} {
		f, ok := numberValue(pm[k])
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) > 1e6 {
			return fmt.Errorf("placement.%s is %s, want a whole number", k, trunc(show(pm[k])))
		}
		if _, isInt := pm[k].(int); isInt {
			doubled[k] = int(f) * 2
		} else {
			doubled[k] = f * 2
		}
	}
	for k, v := range doubled {
		pm[k] = v
	}
	return nil
}

// closeInnerFolders sets every folder below f closed, at any depth, drops its
// openSize, clears every item's legacyKeys, names every folder whose text
// colour 3.2 now shows, and counts what it changed into res.
func closeInnerFolders(f Obj, res *LayoutUpgrade) error {
	content, ok := f["content"].(Obj)
	if !ok {
		return fmt.Errorf("content is %T, want object", f["content"])
	}
	kids, ok := asList(content["children"])
	if !ok {
		return fmt.Errorf("content children is %T, want array", content["children"])
	}
	for i, k := range kids {
		km, ok := k.(Obj)
		if !ok {
			return fmt.Errorf("content child %d is %T, want object", i, k)
		}
		res.LegacyKeysCleared += clearLegacyKeys(km)
		noteTextColorShown(km, res)
		if km["kind"] != "folder" {
			continue
		}
		if km["display"] != "collapsed" {
			km["display"] = "collapsed"
			res.InnerFoldersClosed++
		}
		delete(km, "openSize")
		if err := closeInnerFolders(km, res); err != nil {
			return err
		}
	}
	return nil
}

// VerifyLayoutUpgrade proves after is the exact layout-2 → 3 upgrade of
// before, independently of UpgradeLayout's code path: it rebuilds the
// expected document from before by the stated rule (doubled tab-level
// placements, columns 48, inner folders closed with no openSize, legacyKeys
// gone, every textColor kept, layoutVersion 3, every other key and value untouched) and requires equality, so one
// placement off by one, an added or dropped key, or a changed value is named.
// It returns a *VerifyError.
func VerifyLayoutUpgrade(before, after Obj) error {
	v := &verifier{from: "before", to: "after"}
	if n, ok := LayoutVersionOf(before); !ok || n != 2 {
		v.add("before: %s is %s, want 2", LayoutVersionKey, show(before[LayoutVersionKey]))
	}
	if n, ok := LayoutVersionOf(after); !ok || n != LayoutVersion {
		v.add("after: %s is %s, want %d", LayoutVersionKey, show(after[LayoutVersionKey]), LayoutVersion)
	}
	v.compareKeys("document", before, after, "dashboards", LayoutVersionKey)
	v.noExtraKeys("document", before, after, "dashboards", LayoutVersionKey)
	bd, ok1 := asList(before["dashboards"])
	ad, ok2 := asList(after["dashboards"])
	if !ok1 || !ok2 {
		v.add("dashboards is not an array")
	} else {
		v.compareLevel("dashboard", "document", "dashboards", bd, ad, "", func(b, a Obj, id, path string) {
			v.compareKeys("dashboard "+id, b, a, "tabs")
			v.noExtraKeys("dashboard "+id, b, a, "tabs")
			bt, _ := asList(b["tabs"])
			at, _ := asList(a["tabs"])
			v.compareLevel("tab", "dashboard "+id, path+".tabs", bt, at, "", func(tb, ta Obj, tid, tpath string) {
				v.compareKeys("tab "+tid, tb, ta, "root")
				v.noExtraKeys("tab "+tid, tb, ta, "root")
				br, _ := tb["root"].(Obj)
				ar, _ := ta["root"].(Obj)
				if n, ok := numberValue(ar["columns"]); !ok || n != RootColumns {
					v.add("tab %s: root columns is %s, want %d", tid, show(ar["columns"]), RootColumns)
				}
				v.compareKeys("tab "+tid+" root", br, ar, "columns", "children")
				v.noExtraKeys("tab "+tid+" root", br, ar, "columns", "children")
				bk, _ := asList(br["children"])
				ak, _ := asList(ar["children"])
				v.grown = grownExpectation(tb)
				v.compareItems(tid, tpath, bk, ak, true)
				v.grown = nil
			})
		})
	}
	if len(v.problems) > 0 {
		return &VerifyError{Problems: v.problems, Plain: v.plain}
	}
	return nil
}

// noExtraKeys reports each key of b that a does not have (skip excepted).
func (v *verifier) noExtraKeys(what string, a, b Obj, skip ...string) {
next:
	for k := range b {
		for _, s := range skip {
			if k == s {
				continue next
			}
		}
		if _, ok := a[k]; !ok {
			v.add("%s: key %q was added", what, k)
		}
	}
}

// compareItems checks a list of items: the same ids in the same order, each
// node unchanged except its tab-level placement (doubled) or, below a
// folder, its display (closed) and openSize (gone).
func (v *verifier) compareItems(owner, path string, before, after []any, tabLevel bool) {
	v.compareLevel("item", owner, path+".children", before, after, "", func(b, a Obj, id, p string) {
		what := "item " + id
		skip := []string{"placement"}
		if b["kind"] == "folder" {
			skip = []string{"placement", "content", "display", "openSize"}
		}
		kind, _ := b["kind"].(string)
		skip = append(skip, legacyKeys[kind]...)
		v.compareKeys(what, b, a, skip...)
		v.noExtraKeys(what, b, a, skip...)
		v.noKeys(what, a, legacyKeys[kind]...)
		if tabLevel {
			v.comparePlacement(what, b, a)
		} else if _, has := a["placement"]; has {
			v.add("%s: has a placement inside a folder", what)
		}
		if b["kind"] != "folder" {
			return
		}
		switch {
		case tabLevel:
			if show(b["display"]) != show(a["display"]) {
				v.add("%s: display changed (%s to %s)", what, show(b["display"]), show(a["display"]))
			}
			if show(b["openSize"]) != show(a["openSize"]) {
				v.add("%s: openSize changed on a tab-level folder", what)
			}
		default:
			if a["display"] != "collapsed" {
				v.add("%s: inner folder display is %s, want \"collapsed\"", what, show(a["display"]))
			}
			if _, has := a["openSize"]; has {
				v.add("%s: inner folder still has an openSize", what)
			}
		}
		bc, _ := b["content"].(Obj)
		ac, _ := a["content"].(Obj)
		v.compareKeys(what+" content", bc, ac, "children")
		v.noExtraKeys(what+" content", bc, ac, "children")
		bk, _ := asList(bc["children"])
		ak, _ := asList(ac["children"])
		v.compareItems(id, p+".content", bk, ak, false)
	})
}

// comparePlacement requires after's placement to be before's with x, y, w and
// h doubled — or, for a folder made bigger to its 3.2 minimum and the
// neighbours it pushed aside, exactly what GrowFolderMinimums gives the
// doubled tab (v.grown) — and every other key (z) equal.
func (v *verifier) comparePlacement(what string, b, a Obj) {
	bp, _ := b["placement"].(Obj)
	ap, _ := a["placement"].(Obj)
	if bp == nil || ap == nil {
		v.add("%s: placement is missing (before %s, after %s)", what, show(b["placement"]), show(a["placement"]))
		return
	}
	id, _ := b["id"].(string)
	keys := []string{"x", "y", "w", "h"}
	var doubled, grown, got [4]float64
	ok := true
	for i, k := range keys {
		bf, ok1 := numberValue(bp[k])
		af, ok2 := numberValue(ap[k])
		ok = ok && ok1 && ok2
		doubled[i], got[i] = bf*2, af
		grown[i] = bf * 2
		if g, isNum := numberValue(v.grown[id][k]); isNum && v.grown[id] != nil {
			grown[i] = g
		}
	}
	// The whole rectangle is either doubled or exactly the grown one, never a mix of the two.
	if !ok || (got != doubled && got != grown) {
		v.add("%s: placement is %s, want %v (doubled) or %v (doubled, then grown to the 3.2 minimum)", what, show(ap), doubled, grown)
	}
	v.compareKeys(what+" placement", bp, ap, "x", "y", "w", "h")
	v.noExtraKeys(what+" placement", bp, ap, "x", "y", "w", "h")
}
