package api

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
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

// cleanAddr is a stored address as a browser reads it (the WHATWG URL rule): tabs and line breaks
// dropped anywhere, and U+0000–U+0020 dropped at both ends. Nothing else is trimmed (U+FEFF and U+0085
// are kept, as a browser keeps them). frontend/src/lib/utils/hopsPicture.ts does exactly the same.
func cleanAddr(s string) string {
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	return strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 })
}

// isOutsidePicture reports whether a stored picture address (an iconUrl, a background picture, the icon
// library's or the backgrounds list's picture) points outside HOPS: one written with a scheme (http:,
// HTTPS:, https:host, ftp:, javascript:, …) other than a picture inside the page (data:image/…), or one
// that starts like a host ("//host", "/\host", "\\host"). A path on HOPS ("/icons/…", or a relative
// one a browser reads on HOPS) isn't: an internal address is a HOPS database matter (owner), which Check
// database's picture checks report. An unrecognised outside form counts as outside: removed and listed,
// never ignored.
func isOutsidePicture(s string) bool {
	c := cleanAddr(s)
	if c == "" {
		return false
	}
	for _, p := range []string{"//", `/\`, `\\`, `\/`} {
		if strings.HasPrefix(c, p) {
			return true
		}
	}
	if m := schemePrefix.FindString(c); m != "" {
		return !strings.HasPrefix(strings.ToLower(c), "data:image/")
	}
	return false
}

// schemePrefix is an address's scheme ("https:"), as a browser reads one.
var schemePrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// iconNameShape is an icon set's name (mdi:server, fa-brands:github): never an address.
var iconNameShape = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*:[a-z0-9]+(-[a-z0-9]+)*$`)

// isOutsideIconName reports whether a field that holds an icon NAME (mdi:server) or a HOPS picture path
// (a tile's, folder's or tab's icon; a detector's or category's icon) holds an outside picture address
// instead (isOutsidePicture), and not a name.
func isOutsideIconName(s string) bool {
	c := cleanAddr(s)
	if !isOutsidePicture(c) {
		return false
	}
	low := strings.ToLower(c)
	if strings.HasPrefix(low, "http:") || strings.HasPrefix(low, "https:") {
		return true
	}
	return !iconNameShape.MatchString(c)
}

// fetchableAddr turns any way of writing a web address into one HOPS can fetch (http:// or https://,
// a host, forward slashes), or false when it isn't a web address at all.
func fetchableAddr(s string) (string, bool) {
	c := cleanAddr(s)
	low := strings.ToLower(c)
	var scheme, rest string
	switch {
	case strings.HasPrefix(low, "https:"):
		scheme, rest = "https", c[len("https:"):]
	case strings.HasPrefix(low, "http:"):
		scheme, rest = "http", c[len("http:"):]
	case strings.HasPrefix(c, "//"), strings.HasPrefix(c, `\\`), strings.HasPrefix(c, `/\`), strings.HasPrefix(c, `\/`):
		// Written without a scheme: as the browser would have read it on a HOPS page (most are served
		// over http on a home network; a site that moved to https redirects, and redirects are followed).
		scheme, rest = "http", c
	default:
		return "", false
	}
	rest = strings.ReplaceAll(rest, `\`, "/") // browsers read a backslash as a slash in a web address
	rest = strings.TrimLeft(rest, "/")
	u := scheme + "://" + rest
	p, err := url.Parse(u)
	if err != nil || p.Hostname() == "" {
		return "", false
	}
	return u, true
}

// builtInIconFor is HOPS's own copy of an address that is one of the Dashboard Icons HOPS ships (Task
// 157: used in place, never fetched), in any form the address is written.
func builtInIconFor(raw string) (string, bool) {
	if b, ok := assets.BuiltInIconForAddress(raw); ok {
		return b, true
	}
	if f, ok := fetchableAddr(raw); ok {
		return assets.BuiltInIconForAddress(f)
	}
	return "", false
}

// shownAddr is an address as the list and its downloads show it: cleaned, with any password or key
// taken out (R17), cut to a bounded length.
func shownAddr(raw string) string {
	return trunc(configdoc.MaskURLSecrets(cleanAddr(raw)), 500)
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
	useIconLibrary     = "icon-library"     // one of Your icons (the icon library)
	useBackgroundLst   = "background-list"  // one of Your backgrounds (the backgrounds list)
	useDiscoveryResult = "discovery-result" // a Discovery scan's result, its saved Edit… icon (its scan id is in DashboardID)
)

// outsideFound is every outside picture found, by its stored address, with the places that use it.
type outsideFound struct {
	Icons       map[string][]iconUse
	Backgrounds map[string][]bgUse
	// screen is where each dashboard, tab, tile and folder found is on the screens (screenKey → its dashboard's
	// position, its tab's, then the item's in the order the tab shows them), so a copy is named after the first
	// place that uses it (copyName).
	screen map[string][]int
}

func newOutsideFound() outsideFound {
	return outsideFound{Icons: map[string][]iconUse{}, Backgrounds: map[string][]bgUse{}, screen: map[string][]int{}}
}

// screenKey is a place's key in outsideFound.screen: dashboards, tabs, and items (tiles and folders) by id.
func screenKey(kind, id string) string {
	switch kind {
	case "dashboard", "tab":
		return kind + "\x00" + id
	case "tile", "folder":
		return "item\x00" + id
	}
	return "" // not a place on a dashboard (your icon categories, Discovery's, the backgrounds list)
}

// copyName names the copy of the picture at addrs (one address, as each place stores it) after the first place on
// the screens that uses it as an icon (picture "icon") or as a background: a tile, folder, tab or dashboard (owner,
// 2026-12-09: "is icon_auto the best name we could come up with? was there a filename, if not tilename"). "" when no
// such place uses it, or that place has no name: the copy is then named after its address.
func (f outsideFound) copyName(picture string, addrs []string) string {
	var best []int
	name := ""
	consider := func(kind, id, n string) {
		at, ok := f.screen[screenKey(kind, id)]
		if !ok || (best != nil && slices.Compare(at, best) >= 0) {
			return
		}
		best, name = at, strings.TrimSpace(n)
	}
	for _, a := range addrs {
		if picture == "icon" {
			for _, u := range f.Icons[a] {
				consider(u.Kind, u.ID, u.Name)
			}
			continue
		}
		for _, u := range f.Backgrounds[a] {
			consider(u.Kind, u.ID, u.Name)
		}
	}
	return name
}

// noteScreenOrder records where each dashboard, tab and item of doc is on the screens (outsideFound.screen).
func noteScreenOrder(doc configdoc.Obj, f outsideFound) {
	dashes, _ := doc["dashboards"].([]any)
	for di, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		f.screen[screenKey("dashboard", useStr(dash, "id"))] = []int{di}
		tabs, _ := dash["tabs"].([]any)
		for ti, t := range tabs {
			if tab, _ := t.(configdoc.Obj); tab != nil {
				f.screen[screenKey("tab", useStr(tab, "id"))] = []int{di, ti}
			}
		}
	}
	seq := 0
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, _ []configdoc.Obj, node configdoc.Obj) bool {
		if at, ok := f.screen[screenKey("tab", useStr(tab, "id"))]; ok {
			f.screen[screenKey("tile", useStr(node, "id"))] = []int{at[0], at[1], seq}
		}
		seq++
		return true
	})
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
	noteScreenOrder(doc, f)
	for u, uses := range iconUsageByURL(doc) {
		if isOutsidePicture(u) {
			f.Icons[u] = append(f.Icons[u], uses...)
		}
	}
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		if u := useStr(dash, "icon"); isOutsideIconName(u) {
			f.Icons[u] = append(f.Icons[u], dashboardIconUse(dash))
		}
		tabs, _ := dash["tabs"].([]any)
		for _, t := range tabs {
			if tab, _ := t.(configdoc.Obj); tab != nil {
				if u := useStr(tab, "icon"); isOutsideIconName(u) {
					f.Icons[u] = append(f.Icons[u], tabIconUse(dash, tab))
				}
			}
		}
	}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if u := useStr(node, "icon"); isOutsideIconName(u) {
			f.Icons[u] = append(f.Icons[u], nodeIconUse(dash, tab, path, node))
		}
		return true
	})
	for u, uses := range backgroundUsageWith(doc, storedBackgroundPictures) {
		if isOutsidePicture(u) {
			f.Backgrounds[u] = append(f.Backgrounds[u], uses...)
		}
	}
}

// findOutsideKept adds every outside picture kept outside the dashboards: your icon categories,
// Discovery's categories and detectors, the icon library (read through q), and your background
// categories and backgrounds list (bg, read beforehand under bgMu; nil when there is none to read).
func findOutsideKept(q rowsQuerier, bg *BackgroundData, f outsideFound) error {
	for _, t := range []struct{ kind, query string }{
		{"icon-category", "SELECT id, name, icon FROM icon_categories WHERE is_preset = 0"},
		{"detector-category", "SELECT slug, name, icon FROM discovery_categories"},
		{"detector", "SELECT id, name, icon FROM user_detectors"},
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
			outside := isOutsideIconName(icon)
			if t.kind == useIconLibrary {
				outside = isOutsidePicture(icon)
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
	if err := findDiscoveryResultIcons(q, f); err != nil {
		return err
	}
	if bg != nil {
		for _, c := range bg.Categories {
			if isOutsideIconName(c.Icon) {
				f.Icons[c.Icon] = append(f.Icons[c.Icon], iconUse{Kind: "background-category", ID: c.ID, Name: c.Name})
			}
		}
		for _, im := range bg.Images {
			if isOutsidePicture(im.URL) {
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
	if s, ok := o["icon"].(string); ok && isOutsideIconName(s) {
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
// categories, Discovery's categories and detectors take the copy or no icon; an icon library entry at
// an outside address is removed either way (its copy is its own entry in Your icons › Uploads).
func changeKeptIcons(tx *sql.Tx, c pictureChange) error {
	set := func(from, to string) error {
		for _, q := range []string{
			"UPDATE icon_categories SET icon = ? WHERE icon = ? AND is_preset = 0",
			"UPDATE discovery_categories SET icon = ? WHERE icon = ?",
			"UPDATE user_detectors SET icon = ? WHERE icon = ?",
		} {
			if _, err := tx.Exec(q, to, from); err != nil {
				return fmt.Errorf("change an icon kept in the database: %w", err)
			}
		}
		if isOutsidePicture(from) {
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

// discoveryOverrides is a Discovery result's saved Edit… overrides with an icon in them (3.1 could store
// an outside address there; F10). A database without Discovery's tables has none.
type discoveryOverrides struct {
	id, scan, name string
	ov             map[string]any
}

func readDiscoveryOverrides(q rowsQuerier) ([]discoveryOverrides, error) {
	rows, err := q.Query(`SELECT id, scan_id, suggested_name, curate_overrides FROM scan_results WHERE curate_overrides LIKE '%icon%'`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, fmt.Errorf("read Discovery's results: %w", err)
	}
	defer rows.Close()
	var out []discoveryOverrides
	for rows.Next() {
		var d discoveryOverrides
		var raw string
		if err := rows.Scan(&d.id, &d.scan, &d.name, &raw); err != nil {
			return nil, fmt.Errorf("read Discovery's results: %w", err)
		}
		if json.Unmarshal([]byte(raw), &d.ov) != nil || d.ov == nil {
			continue // overrides it can't read are said by Discovery's own page (OverridesUnreadable)
		}
		if n, _ := d.ov["name"].(string); strings.TrimSpace(n) != "" {
			d.name = n
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// findDiscoveryResultIcons adds the Discovery results whose saved icon is an outside picture.
func findDiscoveryResultIcons(q rowsQuerier, f outsideFound) error {
	list, err := readDiscoveryOverrides(q)
	if err != nil {
		return err
	}
	for _, d := range list {
		use := iconUse{Kind: useDiscoveryResult, ID: d.id, Name: d.name, DashboardID: d.scan}
		if u, _ := d.ov["iconUrl"].(string); isOutsidePicture(u) {
			f.Icons[u] = append(f.Icons[u], use)
		}
		if u, _ := d.ov["icon"].(string); isOutsideIconName(u) {
			f.Icons[u] = append(f.Icons[u], use)
		}
	}
	return nil
}

// changeDiscoveryResultIcons applies c to Discovery's saved result icons, inside the pass's write: the
// copy goes in iconUrl; a removed one drops iconUrl and any leftover icon name (as an item does, Q3).
func changeDiscoveryResultIcons(tx *sql.Tx, c pictureChange) error {
	if len(c.IconCopy)+len(c.IconGone) == 0 {
		return nil
	}
	list, err := readDiscoveryOverrides(tx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if !changeItemIcon(configdoc.Obj(d.ov), c) {
			continue
		}
		b, err := json.Marshal(d.ov)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE scan_results SET curate_overrides = ? WHERE id = ?`, string(b), d.id); err != nil {
			return fmt.Errorf("change a Discovery result's icon: %w", err)
		}
	}
	return nil
}
