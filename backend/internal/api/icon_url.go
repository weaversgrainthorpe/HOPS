package api

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// An item's iconUrl is shown as <img src>. HOPS itself writes an uploaded
// icon (/icons/<file>) and a packaged icon (/api/icons/dashboard/<file>);
// a data:image, a preset (/presets/<file>) and an uploaded background
// (/backgrounds/<file>) are accepted too. An http(s) address is only ever one
// an import couldn't copy yet (kept for Retry, never drawn: Task 166); a save
// never adds one (newWebPictureError, below). Anything else
// (a path outside those, a ".." step, another scheme) is refused on import and
// save, so an imported file can't point a viewer's browser elsewhere.

// iconAssetPath is a packaged-icon or preset path: one file name, no subfolders.
var iconAssetPath = regexp.MustCompile(`^/(api/icons/dashboard|presets)/[A-Za-z0-9_-][A-Za-z0-9._-]{0,127}$`)

// iconURLProblem says why u can't be an icon address, or "" when it can.
func iconURLProblem(u string) string {
	s := strings.TrimSpace(u)
	lower := strings.ToLower(s)
	switch {
	case s == "":
		return ""
	case strings.HasPrefix(lower, "data:"):
		if strings.HasPrefix(lower, "data:image/") {
			return ""
		}
		return "a data: address that is not an image"
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		p, err := url.Parse(s)
		if err != nil || p.Host == "" {
			return "not a complete web address"
		}
		if hasDotDotSegment(p.Path) {
			return `it has a ".." step in its path`
		}
		return ""
	case strings.HasPrefix(s, "//"):
		return "an address without http:// or https://"
	case strings.HasPrefix(s, "/"):
		if hasDotDotSegment(s) {
			return `it has a ".." step in its path`
		}
		if name, ok := strings.CutPrefix(s, "/icons/"); ok && database.ValidImageName(name) {
			return ""
		}
		// An uploaded background is HOPS's own image too (backups and imports carry both).
		if name, ok := strings.CutPrefix(s, "/backgrounds/"); ok && database.ValidImageName(name) {
			return ""
		}
		if iconAssetPath.MatchString(s) && !strings.Contains(s, "..") {
			return ""
		}
		return "not an uploaded or packaged HOPS icon"
	}
	return "only http://, https:// and data:image addresses or HOPS's own icons can be used"
}

// hasDotDotSegment reports whether a path has a ".." segment.
func hasDotDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// storedIconURLs is every tab, folder and tile iconUrl in doc: one stored
// before the check is kept while it is unchanged.
func storedIconURLs(doc configdoc.Obj) map[string]bool {
	kept := map[string]bool{}
	forEachIconURL(doc, func(_, _, u string) bool {
		kept[u] = true
		return true
	})
	return kept
}

// forEachIconURL calls fn with each tab's, folder's and tile's iconUrl in doc,
// with the item's kind and name; fn returning false stops.
func forEachIconURL(doc configdoc.Obj, fn func(kind, name, u string) bool) {
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dm, _ := d.(configdoc.Obj)
		tabs, _ := dm["tabs"].([]any)
		for _, t := range tabs {
			tm, _ := t.(configdoc.Obj)
			if u, ok := tm["iconUrl"].(string); ok {
				name, _ := tm["name"].(string)
				if !fn("tab", name, u) {
					return
				}
			}
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		u, ok := n["iconUrl"].(string)
		if !ok {
			return true
		}
		kind := "tile"
		if n["kind"] == "folder" {
			kind = "folder"
		}
		name, _ := n["name"].(string)
		return fn(kind, name, u)
	})
}

// iconURLBoundsError refuses the first tab, folder or tile in d whose iconUrl
// can't be used (iconURLProblem), naming it, unless it is one of kept. A
// visible 400, nothing stored.
func iconURLBoundsError(d configdoc.Obj, kept map[string]bool) *apiError {
	var ae *apiError
	forEachIconURL(configdoc.Obj{"dashboards": []any{d}}, func(kind, name, u string) bool {
		if kept[u] {
			return true
		}
		if why := iconURLProblem(u); why != "" {
			ae = newAPIError(http.StatusBadRequest, fmt.Sprintf("The icon address of %s %q can't be used (%s): %q", kind, name, why, trunc(configdoc.MaskURLSecrets(u), 120)))
			return false
		}
		return true
	})
	return ae
}

// trunc shortens s to n runes for a message.
func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Task 166 (owner's ruling): every picture HOPS draws is HOPS's own copy. A save never ADDS a picture
// at a web address on another site, as an icon (a dashboard's, tab's, folder's or tile's iconUrl) or as
// a background (a dashboard's, tab's or folder's picture or slideshow pictures): the editor and Add to
// HOPS never set one, and an API client or an older page that tries is told how to copy it in. One
// already stored (an import whose copy failed) is kept while unchanged, so Retry can still copy it;
// it is never drawn (the page shows a placeholder).

// newWebPictureError refuses the first web-address icon or background in d that isn't one of the
// stored ones (keptIcons, keptBackgrounds); nil when there is none.
func newWebPictureError(d configdoc.Obj, keptIcons, keptBackgrounds map[string]bool) *apiError {
	doc := configdoc.Obj{"dashboards": []any{d}}
	icons := iconUsageByURL(doc)
	for _, u := range sortedAddrs(icons) {
		if !isWebBackground(u) || keptIcons[u] {
			continue
		}
		use := icons[u][0]
		return newAPIError(http.StatusBadRequest, fmt.Sprintf(
			"The icon of %s %q is a picture at a web address on another site, and HOPS only shows its own copy of a picture. "+
				"To use that picture, open Settings › Icons, click From address and paste the address, then choose the copy as the icon. Nothing was saved.",
			use.Kind, use.Name))
	}
	bgs := backgroundUsageByURL(doc)
	for _, u := range sortedAddrs(bgs) {
		if !isWebBackground(u) || keptBackgrounds[u] {
			continue
		}
		use := bgs[u][0]
		return newAPIError(http.StatusBadRequest, fmt.Sprintf(
			"The background of %s %q is a picture at a web address on another site, and HOPS only shows its own copy of a picture. "+
				"To use that picture, open Settings › Backgrounds, click From address and paste the address, then choose the copy as the background. Nothing was saved.",
			use.Kind, use.Name))
	}
	return nil
}

// storedWebPictures is every web-address icon and background stored in doc (kept while unchanged).
func storedWebPictures(doc configdoc.Obj) (icons, backgrounds map[string]bool) {
	icons, backgrounds = map[string]bool{}, map[string]bool{}
	for u := range webIconUses(doc) {
		icons[u] = true
	}
	for u := range webBackgroundUses(doc) {
		backgrounds[u] = true
	}
	return icons, backgrounds
}
