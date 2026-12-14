package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Auto-match icons at import (phase 3.9 b6b; the matcher is icon_match.go). When the admin ticks it, each tile that
// came in with the plain icon (PlainIcon) gets the icon its name matches in this HOPS's library, inside the import's
// one transaction. The rule is the old matcher's (api applyIconMatching), unchanged:
//   - only link and script tiles: a note is drawn with no icon unless one is chosen for it, and a folder has its own;
//   - a tile with an icon of its own is never changed, nor one set to No icon;
//   - the library is HOPS's picks (set icons, no picture), then the app icons HOPS packages (pictures; never the light
//     or dark copy of one), then your icons (pictures), each by the name this HOPS shows (a built-in you renamed by
//     your name), read before the import adds the file's own. At one step a picture wins over a set icon, and among
//     pictures the first in that order: a built-in app icon before one of yours with the same name.
//   - A tile of an older file whose icon the conversion removed or couldn't read (its line says it shows the plain
//     icon) keeps the plain icon, as the old matcher left it: it was never "no icon" in the file.

// PlainIcon reports whether icon is the plain icon as the old matcher read it: nothing chosen, mdi:application (the
// converters' placeholder), mdi:link, or an mdi:help icon. No icon ("none") is a choice.
func PlainIcon(icon string) bool {
	return icon == "" || icon == "mdi:application" || icon == "mdi:link" || strings.HasPrefix(icon, "mdi:help")
}

// matchable: an item auto-match gives an icon to (a link or script tile with the plain icon).
func matchable(it *Item) bool {
	return (it.Kind == KindLink || it.Kind == KindScript) && PlainIcon(it.Icon)
}

// readIconLibrary is the library the matcher picks from (above), read through q.
func readIconLibrary(ctx context.Context, q querier) (*IconMatcher, error) {
	renamed := map[string]string{}
	rows, err := q.QueryContext(ctx, `SELECT builtin_key, name FROM icons WHERE builtin_key IS NOT NULL AND name IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key, name string
		if err := rows.Scan(&key, &name); err != nil {
			rows.Close()
			return nil, err
		}
		renamed[key] = name
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	shown := func(key, name string) string {
		if n, ok := renamed[key]; ok {
			return n
		}
		return name
	}
	var lib []MatchIcon
	for _, p := range database.BuiltInIconPicks {
		lib = append(lib, MatchIcon{ID: p.ID, Name: shown(p.Icon, p.Name), Ref: p.Icon})
	}
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		return nil, err
	}
	apps, err := readAppIcons(entries)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		file := strings.TrimPrefix(a.key, appPrefix)
		if lightOrDarkCopy(file) {
			continue
		}
		lib = append(lib, MatchIcon{ID: file, Name: shown(a.key, a.name), Ref: a.key, HasPicture: true})
	}
	rows, err = q.QueryContext(ctx, `SELECT id, name FROM icons WHERE picture_sha256 IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		lib = append(lib, MatchIcon{Name: name, Ref: YoursRef(id), HasPicture: true})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return NewIconMatcher(lib), nil
}

// lightOrDarkCopy: an app icon file that is the light or dark copy of another HOPS packages ("plex-light").
func lightOrDarkCopy(file string) bool {
	for _, suffix := range []string{"-dark", "-light"} {
		if base, ok := strings.CutSuffix(file, suffix); ok && base != "" && assets.ShipsDashboardIcon(base) {
			return true
		}
	}
	return false
}

// matchIcons counts each matchable tile of d whose name matches an icon, leaving out the tiles in keep (by pointer),
// and with apply gives it that icon.
func matchIcons(m *IconMatcher, d *Dashboard, keep map[*Item]bool, apply bool) int {
	n := 0
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if keep[it] || !matchable(it) {
			return
		}
		if hit, ok := m.Match(it.Name); ok {
			if apply {
				it.Icon = hit.Ref
			}
			n++
		}
	})
	return n
}

// startMatching reads the library for an import that asked for Auto-match. When it can't be read the import goes on
// without matching, and the result says so (IconMatchFailed), as the old import did.
func (im *importer) startMatching() {
	if !im.opts.MatchIcons {
		return
	}
	m, err := readIconLibrary(im.ctx, im.q)
	if err != nil {
		im.out.IconMatchFailed = "reading the icons to match: " + err.Error()
		return
	}
	im.matcher = m
}

// match gives d's plain tiles their matched icons (with Auto-match ticked and the library read).
func (im *importer) match(d *Dashboard) {
	if im.matcher != nil {
		im.out.IconsMatched += matchIcons(im.matcher, d, im.keptPlain, true)
	}
}

// keepIconsNotPlainInFile: the tiles of d (an export of this HOPS's, before its pointers are turned into this HOPS's)
// that didn't come in with the plain icon keep theirs, even when its picture wasn't in the file (then the plain icon,
// as the result says).
func (im *importer) keepIconsNotPlainInFile(d *Dashboard) {
	if im.matcher == nil {
		return
	}
	im.keptPlain = map[*Item]bool{}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if !matchable(it) {
			im.keptPlain[it] = true
		}
	})
}

// keepIconsTheConversionChanged: the tiles of ds whose icon the conversion listed (removed, couldn't read, not shown)
// keep what it left them.
func (im *importer) keepIconsTheConversionChanged(ds []*Dashboard, changes []Change) {
	ids := map[string]bool{}
	for _, c := range changes {
		if c.ID != "" && (c.Field == "icon" || c.Field == "iconUrl") {
			ids[c.ID] = true
		}
	}
	im.keptPlain = map[*Item]bool{}
	for _, d := range ds {
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if ids[it.ID] {
				im.keptPlain[it] = true
			}
		})
	}
}

// previewMatches counts, for the preview, the tiles of each dashboard auto-match would give an icon (nothing is
// written): an export of this HOPS's by its model, an older file's in its current form (CurrentForm), by the same
// rule. failed: the library couldn't be read (the counts are then 0).
func previewMatches(ctx context.Context, q querier, out *ImportPreview, file *Export, current []any) {
	m, err := readIconLibrary(ctx, q)
	if err != nil {
		out.IconMatchFailed = "reading the icons to match: " + err.Error()
		return
	}
	if file != nil {
		for i, d := range file.Dashboards {
			out.Dashboards[i].IconsMatched = matchIcons(m, d, nil, false)
		}
		return
	}
	// A script tile whose computer isn't paired here is left out by the import (dropUnpairedScripts), so it isn't
	// counted either: the preview's count is the import's.
	paired := map[string]bool{}
	pairedHere := func(computer string) bool {
		ok, seen := paired[computer]
		if !seen {
			var one int
			// A read that fails counts the tile: the import's own read then says what went wrong.
			ok = !errors.Is(q.QueryRowContext(ctx, `SELECT 1 FROM helpers WHERE id = ?`, computer).Scan(&one), sql.ErrNoRows)
			paired[computer] = ok
		}
		return ok
	}
	for i, x := range current {
		d, _ := x.(configdoc.Obj)
		n := 0
		configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, e configdoc.Obj) bool {
			if e["kind"] != "tile" || e["type"] == "note" || e["noIcon"] == true {
				return true
			}
			if configdoc.ItemKindOf(e) == "script" {
				computer, _ := e["computer"].(string)
				if !pairedHere(computer) {
					return true
				}
			}
			icon, _ := e["icon"].(string)
			url, _ := e["iconUrl"].(string)
			name, _ := e["name"].(string)
			if strings.TrimSpace(url) == "" && PlainIcon(strings.TrimSpace(icon)) {
				if _, ok := m.Match(name); ok {
					n++
				}
			}
			return true
		})
		out.Dashboards[i].IconsMatched = n
	}
}
