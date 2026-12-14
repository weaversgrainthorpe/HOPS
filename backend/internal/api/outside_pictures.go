package api

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 195 (owner, 2026-11-27): outside pictures are copied in ONCE, when old data arrives, and never
// again by HOPS itself. "Outside picture" means an icon or a background picture whose stored address is
// not HOPS's own: a web address on another site written in any form (http://, HTTPS://, //host,
// https:\\host, https:host, …) or anything else that isn't a HOPS path or a picture inside the page
// (an unknown scheme, a non-image data: address, a bare host). PICTURES ONLY: a tile's address (where
// it goes) is never touched here.
//
// This file is the shared part: spotting them (every field that holds a picture, in the dashboards, the
// icon library, the backgrounds list, detectors and categories), and putting a copy in place or removing
// one. outside_pass.go runs the one pass; outside_pictures_api.go is the list, the notice and the
// Check database part.

// Spotting them, and the address to fetch, is the store's one rule (store.IsOutsidePicture, store.IsOutsideIconName,
// store.FetchableAddr, store.CleanAddr: phase 3.9 b12t), used by the upgrade, an import and this pass alike.

// builtInIconFor is HOPS's own copy of an address that is one of the Dashboard Icons HOPS ships (Task
// 157: used in place, never fetched), in any form the address is written.
func builtInIconFor(raw string) (string, bool) {
	if b, ok := assets.BuiltInIconForAddress(raw); ok {
		return b, true
	}
	if f, ok := store.FetchableAddr(raw); ok {
		return assets.BuiltInIconForAddress(f)
	}
	return "", false
}

// shownAddr is an address as the list and its downloads show it: cleaned, with any password or key
// taken out (R17), cut to a bounded length.
func shownAddr(raw string) string {
	return trunc(configdoc.MaskURLSecrets(store.CleanAddr(raw)), 500)
}

// outsideKey names one found address without quoting it (Check database's Remove them sends these
// back: never the address itself, which may hold a key).
func outsideKey(picture, raw string) string {
	sum := sha256.Sum256([]byte(picture + "\x00" + raw))
	return hex.EncodeToString(sum[:8])
}

// Where an outside picture is kept outside the dashboards: these kinds are added to the usage kinds
// (iconUse.Kind / bgUse.Kind) for the list's "where used".
const (
	useIconLibrary   = "icon-library"    // one of Your icons (the icon library)
	useBackgroundLst = "background-list" // one of Your backgrounds (the backgrounds list)
)

// outsideFound is every outside picture found, by its stored address, with the places that use it.
type outsideFound struct {
	Icons       map[string][]iconUse
	Backgrounds map[string][]bgUse
}

func newOutsideFound() outsideFound {
	return outsideFound{Icons: map[string][]iconUse{}, Backgrounds: map[string][]bgUse{}}
}

func (f outsideFound) count() int { return len(f.Icons) + len(f.Backgrounds) }

// storedBackgroundPictures is every picture address a background object holds, whatever its type says
// is drawn: its picture (unless it is a colour) and its slideshow's pictures. A switched-off picture
// (the inherit form) is still stored, so it counts.
func storedBackgroundPictures(raw any) ([]string, bool) {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return nil, false
	}
	off, _ := bg["inherit"].(bool)
	var out []string
	if bg["type"] != "color" {
		if s, ok := bg["value"].(string); ok && s != "" {
			out = append(out, s)
		}
	}
	if imgs, ok := bg["images"].([]any); ok {
		for _, im := range imgs {
			if s, ok := im.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	return out, off
}

// findOutsideInDoc adds every outside picture in doc's dashboards, tabs, folders, tiles and notes: icons
// (iconUrl, and an icon name field holding an address) and backgrounds (pictures and slideshows).
func findOutsideInDoc(doc configdoc.Obj, f outsideFound) {
	for u, uses := range iconUsageByURL(doc) {
		if store.IsOutsidePicture(u) {
			f.Icons[u] = append(f.Icons[u], uses...)
		}
	}
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		if u := useStr(dash, "icon"); store.IsOutsideIconName(u) {
			f.Icons[u] = append(f.Icons[u], dashboardIconUse(dash))
		}
		tabs, _ := dash["tabs"].([]any)
		for _, t := range tabs {
			if tab, _ := t.(configdoc.Obj); tab != nil {
				if u := useStr(tab, "icon"); store.IsOutsideIconName(u) {
					f.Icons[u] = append(f.Icons[u], tabIconUse(dash, tab))
				}
			}
		}
	}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if u := useStr(node, "icon"); store.IsOutsideIconName(u) {
			f.Icons[u] = append(f.Icons[u], nodeIconUse(dash, tab, path, node))
		}
		return true
	})
	for u, uses := range backgroundUsageWith(doc, storedBackgroundPictures) {
		if store.IsOutsidePicture(u) {
			f.Backgrounds[u] = append(f.Backgrounds[u], uses...)
		}
	}
}

// findOutsideKept adds every outside picture kept outside the dashboards: your icon categories, the icon
// library (read through q), and your background categories and backgrounds list (bg, read beforehand under
// bgMu; nil when there is none to read). Discovery's categories, detectors and results are in the tables,
// which can't hold one (an icon there is a pointer to one of HOPS's own; the store's Check database).
func findOutsideKept(q rowsQuerier, bg *BackgroundData, f outsideFound) error {
	for _, t := range []struct{ kind, query string }{
		{"icon-category", "SELECT id, name, icon FROM icon_categories WHERE is_preset = 0"},
		{useIconLibrary, "SELECT CAST(id AS TEXT), name, COALESCE(image_url, '') FROM icons WHERE is_preset = 0"},
	} {
		rows, err := q.Query(t.query)
		if err != nil {
			return fmt.Errorf("read the %ss' icons: %w", strings.ReplaceAll(t.kind, "-", " "), err)
		}
		for rows.Next() {
			var id, name, icon string
			if err := rows.Scan(&id, &name, &icon); err != nil {
				rows.Close()
				return fmt.Errorf("read the %ss' icons: %w", strings.ReplaceAll(t.kind, "-", " "), err)
			}
			outside := store.IsOutsideIconName(icon)
			if t.kind == useIconLibrary {
				outside = store.IsOutsidePicture(icon)
			}
			if outside {
				f.Icons[icon] = append(f.Icons[icon], iconUse{Kind: t.kind, ID: id, Name: name})
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fmt.Errorf("read the %ss' icons: %w", strings.ReplaceAll(t.kind, "-", " "), err)
		}
	}
	if bg != nil {
		for _, c := range bg.Categories {
			if store.IsOutsideIconName(c.Icon) {
				f.Icons[c.Icon] = append(f.Icons[c.Icon], iconUse{Kind: "background-category", ID: c.ID, Name: c.Name})
			}
		}
		for _, im := range bg.Images {
			if store.IsOutsidePicture(im.URL) {
				f.Backgrounds[im.URL] = append(f.Backgrounds[im.URL], bgUse{Kind: useBackgroundLst, ID: im.ID, Name: im.Name})
			}
		}
	}
	return nil
}

// pictureChange is what to do with each outside picture: put its copy in place (by its stored
// address), or remove it (gone).
type pictureChange struct {
	IconCopy map[string]string
	BgCopy   map[string]string
	IconGone map[string]bool
	BgGone   map[string]bool
}

func newPictureChange() pictureChange {
	return pictureChange{IconCopy: map[string]string{}, BgCopy: map[string]string{}, IconGone: map[string]bool{}, BgGone: map[string]bool{}}
}

func (c pictureChange) empty() bool {
	return len(c.IconCopy)+len(c.BgCopy)+len(c.IconGone)+len(c.BgGone) == 0
}

// changeItemIcon applies c to one dashboard's, tab's or item's icon fields. It reports whether it changed.
//
// Owner, 2026-11-27 (Q3): an item from old data holding both an outside picture (iconUrl) and a
// leftover icon name keeps neither leftover: copied, only the copy stays; removed, both go and it shows
// HOPS's plain icon (a folder or tab its no-icon look), "so nothing appears that you never saw".
// (The one test of what is outside is isOutsidePicture / isOutsideIconName, kept in one place.)
func changeItemIcon(o configdoc.Obj, c pictureChange) bool {
	changed := false
	if s, ok := o["iconUrl"].(string); ok {
		if to, ok := c.IconCopy[s]; ok {
			o["iconUrl"], changed = to, true
			delete(o, "icon") // the leftover name goes: only the copy is shown
		} else if c.IconGone[s] {
			delete(o, "iconUrl")
			delete(o, "icon") // the leftover name goes too: HOPS's plain icon
			changed = true
		}
	}
	if s, ok := o["icon"].(string); ok && store.IsOutsideIconName(s) {
		if to, ok := c.IconCopy[s]; ok {
			// A picture belongs in iconUrl: the copy goes there, unless the item already has its own.
			if cur, _ := o["iconUrl"].(string); cur == "" {
				o["iconUrl"] = to
			}
			delete(o, "icon")
			changed = true
		} else if c.IconGone[s] {
			delete(o, "icon")
			changed = true
		}
	}
	return changed
}

// pictureFields are a background's fields that describe its picture; what's behind it keeps the rest
// (its show-through and the overlay over the content).
var pictureFields = []string{"type", "value", "images", "interval", "fit", "transition", "transitionDuration"}

// changeBackground applies c to one background object: a copy is put in place; a removed single
// picture, or a slideshow left with none, makes the level show what's behind it (owner, 2026-11-27:
// "What's behind it"); a slideshow drops only the removed pictures and keeps playing the rest.
func changeBackground(raw any, c pictureChange) bool {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return false
	}
	changed, pictureGone := false, false
	if s, ok := bg["value"].(string); ok && bg["type"] != "color" {
		if to, ok := c.BgCopy[s]; ok {
			bg["value"], changed = to, true
		} else if c.BgGone[s] {
			delete(bg, "value")
			changed, pictureGone = true, true
		}
	}
	slideshowEmpty := false
	if imgs, ok := bg["images"].([]any); ok {
		kept := make([]any, 0, len(imgs))
		for _, im := range imgs {
			s, isStr := im.(string)
			switch {
			case !isStr:
				kept = append(kept, im)
			case c.BgGone[s]:
				changed = true
			default:
				if to, ok := c.BgCopy[s]; ok {
					im, changed = to, true
				}
				kept = append(kept, im)
			}
		}
		bg["images"] = kept
		slideshowEmpty = len(kept) == 0 && len(imgs) > 0
	}
	t, _ := bg["type"].(string)
	if (pictureGone && t != "slideshow") || (slideshowEmpty && t != "image") {
		for _, k := range pictureFields {
			delete(bg, k)
		}
		bg["inherit"] = true
	}
	return changed
}

// changeDashboard applies c to one dashboard: its own, its tabs' and its items' icons and backgrounds.
// It reports whether anything changed.
func changeDashboard(d configdoc.Obj, c pictureChange) bool {
	changed := changeItemIcon(d, c)
	if changeBackground(d["background"], c) {
		changed = true
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tab, ok := t.(configdoc.Obj); ok {
			if changeItemIcon(tab, c) {
				changed = true
			}
			if changeBackground(tab["background"], c) {
				changed = true
			}
		}
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if changeItemIcon(n, c) {
			changed = true
		}
		if n["kind"] == "folder" && changeBackground(n["background"], c) {
			changed = true
		}
		return true
	})
	return changed
}

// changeKeptIcons applies c to the icons kept in the database (inside the pass's transaction): your icon
// categories take the copy or no icon; an icon library entry at an outside address is removed either way
// (its copy is its own entry in Your icons › Uploads).
func changeKeptIcons(tx *sql.Tx, c pictureChange) error {
	set := func(from, to string) error {
		if _, err := tx.Exec("UPDATE icon_categories SET icon = ? WHERE icon = ? AND is_preset = 0", to, from); err != nil {
			return fmt.Errorf("change an icon kept in the database: %w", err)
		}
		if store.IsOutsidePicture(from) {
			if _, err := tx.Exec("DELETE FROM icons WHERE image_url = ? AND is_preset = 0", from); err != nil {
				return fmt.Errorf("remove an icon at another site's address from Your icons: %w", err)
			}
		}
		return nil
	}
	for _, from := range sortedAddrs(c.IconCopy) {
		if err := set(from, c.IconCopy[from]); err != nil {
			return err
		}
	}
	for _, from := range sortedAddrs(c.IconGone) {
		if err := set(from, ""); err != nil {
			return err
		}
	}
	return nil
}

// changeBackgroundData applies c to your background categories' icons and your backgrounds list (a
// picture at an outside address is removed from the list either way: its copy is its own entry).
// It reports whether anything changed.
func changeBackgroundData(data *BackgroundData, c pictureChange) bool {
	changed := false
	for i, cat := range data.Categories {
		if to, ok := c.IconCopy[cat.Icon]; ok {
			data.Categories[i].Icon, changed = to, true
		} else if c.IconGone[cat.Icon] {
			data.Categories[i].Icon, changed = "", true
		}
	}
	kept := make([]BackgroundImage, 0, len(data.Images))
	for _, im := range data.Images {
		_, copied := c.BgCopy[im.URL]
		if copied || c.BgGone[im.URL] {
			changed = true
			continue
		}
		kept = append(kept, im)
	}
	data.Images = kept
	return changed
}
