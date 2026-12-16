package api

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// An item's iconUrl is shown as <img src>. HOPS itself writes an uploaded
// icon (/icons/<file>) and a packaged icon (/api/icons/dashboard/<file>);
// a data:image, a preset (/presets/<file>) and an uploaded background
// (/backgrounds/<file>) are accepted too. An address on another site is never
// kept (Task 195: copied in or removed when old data arrives; the tables' save refuses one,
// TestTablesSaveRefusesOutsidePictures). Anything else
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

// trunc shortens s to n runes for a message.
func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
