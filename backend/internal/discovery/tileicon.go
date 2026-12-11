package discovery

import (
	"net/url"
	"strings"
)

// One icon rule for every "new tile from an address" route (the tile dialog's
// lookup, Add to HOPS and Discovery's results): the recognised app's icon
// (a detector's), else a shipped icon named after a
// public site (PackagedIconForHost), else none. The icon is routed into a
// tile's two icon fields by RouteTileIcon.

// DashboardIconPrefix is where a packaged Dashboard Icon is served.
const DashboardIconPrefix = "/api/icons/dashboard/"

// RouteTileIcon routes a suggested icon into a tile's fields: an Iconify name
// ("mdi:server", anything with a colon) stays an icon; a picture HOPS serves
// ("/icons/…", "/api/icons/dashboard/….svg": what the icon editor stores for
// a detector, a fingerprint or a category) is the tile's picture as it is; a
// bare slug ("proxmox") is the packaged Dashboard Icon of that name. At most
// one of the two is set; "" gives neither.
func RouteTileIcon(icon string) (iconName, iconURL string) {
	switch {
	case icon == "":
		return "", ""
	case strings.HasPrefix(icon, "/"):
		// Only a picture HOPS serves: never "//host/…" (another site) or any other path.
		if IsServedIconPath(icon) {
			return "", icon
		}
		return "", ""
	case strings.HasPrefix(icon, "app:"):
		// A packaged Dashboard Icon by its pointer ("app:plex", how detectors name it).
		if name := strings.TrimPrefix(icon, "app:"); name != "" && !strings.ContainsAny(name, "/\\.") {
			return "", DashboardIconPrefix + name + ".svg"
		}
		return "", ""
	case strings.Contains(icon, ":"):
		return icon, ""
	default:
		// Packaged slugs are lower case ("Plex" from older data is plex.svg).
		return "", DashboardIconPrefix + strings.ToLower(icon) + ".svg"
	}
}

// IsServedIconPath reports whether p is a picture HOPS serves as an icon: an
// icon library picture (/icons/<file>) or a packaged Dashboard Icons picture
// (/api/icons/dashboard/<file>), one plain file name, no "..".
func IsServedIconPath(p string) bool {
	for _, prefix := range []string{"/icons/", DashboardIconPrefix} {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			return rest != "" && !strings.ContainsAny(rest, "/\\") && !strings.Contains(rest, "..")
		}
	}
	return false
}

// NormaliseIcon is how a detector's or fingerprint's icon is stored: a picture
// path as it is (a file name's case matters), anything else (an Iconify name
// or a packaged slug, which are lower case) trimmed and lower-cased.
func NormaliseIcon(icon string) string {
	icon = strings.TrimSpace(icon)
	if strings.HasPrefix(icon, "/") {
		return icon
	}
	return strings.ToLower(icon)
}

// SettleResultIcon is the icon a tile made from a scan result gets, by the
// lookup's order (LookupURL):
//  1. the identified app's icon (SuggestedIcon): by a detector, an icon
//     fingerprint, or how its favicon looks (a DetectorLooks row);
//  2. a shipped icon named after the public host of its address (has may be
//     nil: no guess);
//  3. the page's own favicon, fetched by the scan, as a data: address (a
//     candidate: Add saves it to the icon library and the tile uses that);
//  4. else none: the default icon.
//
// The results list shows exactly this icon, and Add creates the tile with it.
func SettleResultIcon(r *Result, has func(string) bool) (iconName, iconURL string) {
	if r == nil {
		return "", ""
	}
	if n, u := RouteTileIcon(r.SuggestedIcon); n != "" || u != "" {
		return n, u
	}
	if has != nil {
		if u, err := url.Parse(strings.TrimSpace(r.SuggestedURL)); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			if name := PackagedIconForHost(u.Hostname(), has); name != "" {
				return "", DashboardIconPrefix + name + ".svg"
			}
		}
	}
	if fav, _ := r.RawFingerprint["favicon_data_url"].(string); strings.HasPrefix(fav, "data:image/") {
		return "", fav
	}
	return "", ""
}
