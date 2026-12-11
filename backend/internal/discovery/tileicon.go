package discovery

import (
	"strings"
)

// One icon rule for every "new tile from an address" route (the tile dialog's
// lookup, Add to HOPS and Discovery's results): the recognised app's icon
// (a detector's), else a shipped icon named after a
// public site (PackagedIconForHost), else none. The icon is routed into a
// tile's two icon fields by RouteTileIcon.

// DashboardIconPrefix is where a packaged Dashboard Icon is served.
const DashboardIconPrefix = "/api/icons/dashboard/"

// RouteTileIcon routes a suggested icon into a tile's fields: a packaged
// Dashboard Icon's pointer ("app:proxmox", how detectors name it since the
// owner's ruling of 2026-12-11) is that icon's picture; any other name with a
// colon ("mdi:server") stays an icon; a picture HOPS serves ("/icons/…",
// "/api/icons/dashboard/….svg": what the old code's icon and background
// categories store) is the tile's picture as it is. Anything else, a bare name
// ("proxmox") included, gives neither: no icon is named that way any more (the
// one-off upgrade turns released data's bare names into "app:" pointers). At
// most one of the two is set; "" gives neither.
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
		return "", ""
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

// NormaliseIcon is how an icon of the old code's icon and background categories
// is checked and stored: a picture path as it is (a file name's case matters),
// anything else (an Iconify name, lower case) trimmed and lower-cased.
func NormaliseIcon(icon string) string {
	icon = strings.TrimSpace(icon)
	if strings.HasPrefix(icon, "/") {
		return icon
	}
	return strings.ToLower(icon)
}
