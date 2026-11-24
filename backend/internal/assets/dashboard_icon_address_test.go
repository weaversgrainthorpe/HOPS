package assets

import "testing"

// Task 157: the one recogniser of a Dashboard Icons web address HOPS ships.
func TestDashboardIconFromAddress(t *testing.T) {
	for _, c := range []struct {
		addr, want string // want "": not recognised
	}{
		// jsDelivr, each owner, each folder, http and https.
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", "jellyfin"},
		{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/svg/proxmox.svg", "proxmox"},
		{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/webp/radarr.webp", "radarr"},
		{"http://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", "jellyfin"},
		// @version (a tag, a branch, a commit).
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons@main/png/jellyfin.png", "jellyfin"},
		{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons@1.0.0/svg/plex.svg", "plex"},
		{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons@0a1b2c3/webp/plex.webp", "plex"},
		// GitHub Direct, any branch.
		{"https://raw.githubusercontent.com/walkxcode/dashboard-icons/main/png/jellyfin.png", "jellyfin"},
		{"https://raw.githubusercontent.com/homarr-labs/dashboard-icons/master/svg/proxmox.svg", "proxmox"},
		{"https://raw.githubusercontent.com/homarr-labs/dashboard-icons/refs/heads/main/png/jellyfin.png", "jellyfin"},
		{"https://raw.githubusercontent.com/walkxcode/dashboard-icons/refs/heads/dev/webp/radarr.webp", "radarr"},
		{"http://raw.githubusercontent.com/homarr-labs/dashboard-icons/main/webp/radarr.webp", "radarr"},
		// Host case, name case, query string and fragment don't matter; a shipped -light name is one.
		{"https://CDN.JSDELIVR.NET/gh/walkxcode/dashboard-icons/png/jellyfin.png", "jellyfin"},
		{"https://Raw.GitHubUserContent.com/walkxcode/dashboard-icons/main/png/Jellyfin.PNG", "jellyfin"},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png?v=2#x", "jellyfin"},
		{"  https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/svg/plex-light.svg  ", "plex-light"},
		// Not recognised: a name HOPS doesn't ship (a -light one too), another host with a shipped
		// name, another owner or repository, another folder, a folder and extension that differ, a
		// missing version, a path too short or too long, not a web address.
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/not-an-app-hops-ships.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin-light.png", ""},
		{"https://icons.example.com/png/jellyfin.png", ""},
		{"https://example.com/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/someone/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/other-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/npm/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/jpg/jellyfin.jpg", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.svg", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons@/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/x/jellyfin.png", ""},
		{"https://raw.githubusercontent.com/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net:8443/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://user@cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"ftp://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/..png", ""},
		// Path tricks never match: an encoded slash, dot segments, a trailing slash, a user-info @,
		// refs/heads with no branch or another refs kind.
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png%2Fjellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/..%2Fjellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/../png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/../walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png/", ""},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/./jellyfin.png", ""},
		{"https://cdn.jsdelivr.net@evil.example/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"http://evil.example@cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net./gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://cdn.jsdelivr.net.evil.example/gh/walkxcode/dashboard-icons/png/jellyfin.png", ""},
		{"https://raw.githubusercontent.com/walkxcode/dashboard-icons/refs/heads//png/jellyfin.png", ""},
		{"https://raw.githubusercontent.com/walkxcode/dashboard-icons/refs/tags/v1/png/jellyfin.png", ""},
		{"https://raw.githubusercontent.com/walkxcode/dashboard-icons/refs/heads/main/x/png/jellyfin.png", ""},
		{"", ""},
	} {
		got, ok := DashboardIconFromAddress(c.addr)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%q: got %q %v, want %q", c.addr, got, ok, c.want)
		}
		if u, ok := BuiltInIconForAddress(c.addr); c.want != "" && (!ok || u != "/api/icons/dashboard/"+c.want+".svg") {
			t.Errorf("%q: built-in address %q %v", c.addr, u, ok)
		}
	}
}
