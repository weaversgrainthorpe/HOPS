package assets

import (
	"io/fs"
	"net/url"
	"strings"
)

// Task 157: the one recogniser of a Dashboard Icons web address. Homer, Dashy and other dashboards'
// files very often point at the Dashboard Icons project's online copy, and HOPS packages that whole
// set (DashboardIcons), so such an address uses HOPS's own copy: no fetch, no copy into Your icons.
// The importers (converters.convertIcon, and the HOPS-file import) and the icons' copy pass and Retry
// (api/icons_web_copy.go) all ask this one function.
//
// Recognised (host case ignored; query string and fragment ignored; http or https):
//
//	cdn.jsdelivr.net/gh/<owner>/dashboard-icons[@<version>]/<png|svg|webp>/<name>.<same>
//	raw.githubusercontent.com/<owner>/dashboard-icons/<branch>/<png|svg|webp>/<name>.<same>
//	raw.githubusercontent.com/<owner>/dashboard-icons/refs/heads/<branch>/<png|svg|webp>/<name>.<same>
//
// (the last is what GitHub's Raw button gives today)
// with <owner> walkxcode (the project's first home) or homarr-labs (its home now). These are the two
// hosts the project's README names (jsDelivr, and GitHub Direct); dashboardicons.com is its site for
// browsing, not an address icons are used from. The name, lower case, must be one HOPS ships; a name
// it doesn't (a -light or -dark one not packaged, say) isn't recognised. Never guessed from the file
// name alone: any other host is not recognised, whatever the name.

// dashboardIconOwners are the GitHub owners of the Dashboard Icons project.
var dashboardIconOwners = map[string]bool{"walkxcode": true, "homarr-labs": true}

// DashboardIconFromAddress is the built-in Dashboard Icons name an icon web address stands for, or
// ok false when it isn't one (see above).
func DashboardIconFromAddress(raw string) (name string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.User != nil {
		return "", false
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" {
		return "", false
	}
	// Split as written: an encoded character (%2F, %2E…) is never part of a Dashboard Icons address.
	escaped := u.EscapedPath()
	if strings.Contains(escaped, "%") {
		return "", false
	}
	segs := strings.Split(strings.TrimPrefix(escaped, "/"), "/")
	var owner, repo, folder, file string
	switch strings.ToLower(u.Hostname()) {
	case "cdn.jsdelivr.net":
		// gh/<owner>/dashboard-icons[@<version>]/<folder>/<file>
		if len(segs) != 5 || segs[0] != "gh" {
			return "", false
		}
		owner, repo, folder, file = segs[1], segs[2], segs[3], segs[4]
		if at := strings.IndexByte(repo, '@'); at >= 0 {
			if at == len(repo)-1 {
				return "", false
			}
			repo = repo[:at]
		}
	case "raw.githubusercontent.com":
		// <owner>/dashboard-icons/<branch>/<folder>/<file>, or .../refs/heads/<branch>/<folder>/<file>
		switch {
		case len(segs) == 5 && segs[2] != "":
			owner, repo, folder, file = segs[0], segs[1], segs[3], segs[4]
		case len(segs) == 7 && segs[2] == "refs" && segs[3] == "heads" && segs[4] != "":
			owner, repo, folder, file = segs[0], segs[1], segs[5], segs[6]
		default:
			return "", false
		}
	default:
		return "", false
	}
	if !dashboardIconOwners[strings.ToLower(owner)] || strings.ToLower(repo) != "dashboard-icons" {
		return "", false
	}
	folder = strings.ToLower(folder)
	if folder != "png" && folder != "svg" && folder != "webp" {
		return "", false
	}
	lower := strings.ToLower(file)
	if !strings.HasSuffix(lower, "."+folder) {
		return "", false
	}
	name = strings.TrimSuffix(lower, "."+folder)
	if !ShipsDashboardIcon(name) {
		return "", false
	}
	return name, true
}

// ShipsDashboardIcon reports whether HOPS ships the Dashboard Icon of this name (lower case, no
// extension): the one place that says which names are built in, for an address and for Dashy's hl-.
func ShipsDashboardIcon(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) || !fs.ValidPath("dashboard-icons/"+name+".svg") {
		return false
	}
	_, err := fs.Stat(DashboardIcons, "dashboard-icons/"+name+".svg")
	return err == nil
}

// DashboardIconURL is HOPS's own address of a built-in Dashboard Icon (served by /api/icons/dashboard/).
func DashboardIconURL(name string) string {
	return "/api/icons/dashboard/" + name + ".svg"
}

// BuiltInIconForAddress is HOPS's own address for an icon web address that is a Dashboard Icon it
// ships (DashboardIconFromAddress), or ok false.
func BuiltInIconForAddress(raw string) (string, bool) {
	if name, ok := DashboardIconFromAddress(raw); ok {
		return DashboardIconURL(name), true
	}
	return "", false
}
