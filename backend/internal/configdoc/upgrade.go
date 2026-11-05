package configdoc

import (
	"fmt"
	"math"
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
// them), the 2.x leftovers in legacyKeys are removed from every item, and
// layoutVersion becomes 3. Nothing else changes, so a doubled layout draws
// identically at the same screen size.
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
		closed, cleared, err := upgradeDashboardInPlace(dm)
		if err != nil {
			return nil, res, fmt.Errorf("configdoc: dashboards[%d]: %w", i, err)
		}
		res.Dashboards++
		res.InnerFoldersClosed += closed
		res.LegacyKeysCleared += cleared
	}
	out[LayoutVersionKey] = LayoutVersion
	return out, res, nil
}

// UpgradeDashboardLayout is UpgradeLayout for one layoutVersion 2 dashboard
// (an import of a single dashboard, or the converter's output). It returns an
// upgraded copy and never mutates d.
func UpgradeDashboardLayout(d Obj) (Obj, error) {
	cp, err := deepCopy(d)
	if err != nil {
		return nil, fmt.Errorf("configdoc: copy dashboard: %w", err)
	}
	if _, _, err := upgradeDashboardInPlace(cp); err != nil {
		return nil, err
	}
	return cp, nil
}

// upgradeDashboardInPlace upgrades an already-copied dashboard and returns
// how many inner folders it closed and how many legacy keys it cleared.
func upgradeDashboardInPlace(d Obj) (int, int, error) {
	tabs, ok := asList(d["tabs"])
	if !ok {
		return 0, 0, fmt.Errorf("tabs is %T, want array", d["tabs"])
	}
	closed, cleared := 0, 0
	for j, t := range tabs {
		tm, ok := t.(Obj)
		if !ok {
			return 0, 0, fmt.Errorf("tabs[%d] is %T, want object", j, t)
		}
		root, ok := tm["root"].(Obj)
		if !ok {
			return 0, 0, fmt.Errorf("tabs[%d]: root is %T, want object", j, tm["root"])
		}
		if n, ok := numberValue(root["columns"]); !ok || n != legacyColumns {
			return 0, 0, fmt.Errorf("tabs[%d]: root columns is %s, want %d", j, trunc(show(root["columns"])), legacyColumns)
		}
		root["columns"] = RootColumns
		kids, ok := asList(root["children"])
		if !ok {
			return 0, 0, fmt.Errorf("tabs[%d]: children is %T, want array", j, root["children"])
		}
		for i, k := range kids {
			km, ok := k.(Obj)
			if !ok {
				return 0, 0, fmt.Errorf("tabs[%d].children[%d] is %T, want object", j, i, k)
			}
			if err := doublePlacement(km); err != nil {
				return 0, 0, fmt.Errorf("tabs[%d].children[%d]: %w", j, i, err)
			}
			cleared += clearLegacyKeys(km)
			if km["kind"] == "folder" {
				n, c, err := closeInnerFolders(km)
				if err != nil {
					return 0, 0, fmt.Errorf("tabs[%d].children[%d]: %w", j, i, err)
				}
				closed += n
				cleared += c
			}
		}
	}
	return closed, cleared, nil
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
// openSize, clears every item's legacyKeys, and returns how many folders it
// changed and how many keys it cleared.
func closeInnerFolders(f Obj) (int, int, error) {
	content, ok := f["content"].(Obj)
	if !ok {
		return 0, 0, fmt.Errorf("content is %T, want object", f["content"])
	}
	kids, ok := asList(content["children"])
	if !ok {
		return 0, 0, fmt.Errorf("content children is %T, want array", content["children"])
	}
	closed, cleared := 0, 0
	for i, k := range kids {
		km, ok := k.(Obj)
		if !ok {
			return 0, 0, fmt.Errorf("content child %d is %T, want object", i, k)
		}
		cleared += clearLegacyKeys(km)
		if km["kind"] != "folder" {
			continue
		}
		if km["display"] != "collapsed" {
			km["display"] = "collapsed"
			closed++
		}
		delete(km, "openSize")
		n, c, err := closeInnerFolders(km)
		if err != nil {
			return 0, 0, err
		}
		closed += n
		cleared += c
	}
	return closed, cleared, nil
}

// VerifyLayoutUpgrade proves after is the exact layout-2 → 3 upgrade of
// before, independently of UpgradeLayout's code path: it rebuilds the
// expected document from before by the stated rule (doubled tab-level
// placements, columns 48, inner folders closed with no openSize, legacyKeys
// gone, layoutVersion 3, every other key and value untouched) and requires equality, so one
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
				v.compareItems(tid, tpath, bk, ak, true)
			})
		})
	}
	if len(v.problems) > 0 {
		return &VerifyError{Problems: v.problems}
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
// h doubled and every other key (z) equal.
func (v *verifier) comparePlacement(what string, b, a Obj) {
	bp, _ := b["placement"].(Obj)
	ap, _ := a["placement"].(Obj)
	if bp == nil || ap == nil {
		v.add("%s: placement is missing (before %s, after %s)", what, show(b["placement"]), show(a["placement"]))
		return
	}
	for _, k := range []string{"x", "y", "w", "h"} {
		bf, ok1 := numberValue(bp[k])
		af, ok2 := numberValue(ap[k])
		if !ok1 || !ok2 || af != bf*2 {
			v.add("%s: placement.%s is %s, want %s (twice %s)", what, k, show(ap[k]), show(bf*2), show(bp[k]))
		}
	}
	v.compareKeys(what+" placement", bp, ap, "x", "y", "w", "h")
	v.noExtraKeys(what+" placement", bp, ap, "x", "y", "w", "h")
}
