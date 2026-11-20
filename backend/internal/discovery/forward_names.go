package discovery

import (
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
)

// forwardGuess is one name the home-domain step tries: Sub under the domain,
// and the bundled detector it hints at ("" when none).
type forwardGuess struct{ Sub, DetectorID string }

// curatedForwardGuesses are tried first, in this order. Each one that names a
// bundled detector lends that detector's icon, name and category to the tile
// (buildForwardEnumResult); a detector that matches the page itself still wins.
var curatedForwardGuesses = []forwardGuess{
	// One-to-one with bundled detectors.
	{"pihole", "core/pihole"},
	{"pi-hole", "core/pihole"},
	{"proxmox", "core/proxmox"},
	{"pve", "core/proxmox"},
	{"homeassistant", "core/homeassistant"},
	{"ha", "core/homeassistant"},
	{"hass", "core/homeassistant"},
	{"plex", "core/plex"},
	{"jellyfin", "core/jellyfin"},
	{"sonarr", "core/sonarr"},
	{"radarr", "core/radarr"},
	{"prowlarr", "core/prowlarr"},
	{"lidarr", "core/lidarr"},
	{"bazarr", "core/bazarr"},
	{"overseerr", "core/overseerr"},
	{"jellyseerr", "core/overseerr"},
	{"tautulli", "core/tautulli"},
	{"npm", "core/npm"},
	{"proxy", "core/npm"},
	{"portainer", "core/portainer"},
	{"cockpit", "core/cockpit"},
	{"adguard", "core/adguard"},
	{"grafana", "core/grafana"},
	{"uptime", "core/uptime-kuma"},
	{"kuma", "core/uptime-kuma"},
	{"vaultwarden", "core/vaultwarden"},
	{"bitwarden", "core/vaultwarden"},
	{"unifi", "core/unifi"},
	{"truenas", "core/truenas"},
	{"dozzle", "core/dozzle"},
	{"opnsense", "core/opnsense"},
	{"pfsense", "core/pfsense"},
	{"ntfy", "core/ntfy"},
	{"reolink", "core/reolink"},
	{"deco", "core/tplink-deco"},
	{"synology", "core/synology"},
	{"frigate", "core/frigate"},
	{"immich", "core/immich"},
	{"paperless", "core/paperless-ngx"},
	{"nextcloud", "core/nextcloud"},
	{"gitea", "core/gitea"},
	{"syncthing", "core/syncthing"},
	{"qbit", "core/qbittorrent"},
	{"qbittorrent", "core/qbittorrent"},
	{"transmission", "core/transmission"},
	{"qnap", "core/qnap"},

	// Newly-bundled HTTP detectors (Phase 3.1 expansion).
	{"audiobookshelf", "core/audiobookshelf"},
	{"abs", "core/audiobookshelf"},
	{"calibre", "core/calibre-web"},
	// "books" intentionally omitted — too ambiguous (could be
	// Calibre-web, Audiobookshelf, Kavita, Komga, BookStack, …).
	// The forward-enum probe will detect the actual service via
	// the response body and pick the right detector.
	{"navidrome", "core/navidrome"},
	{"music", "core/navidrome"},
	{"mealie", "core/mealie"},
	{"recipes", "core/mealie"},
	{"linkding", "core/linkding"},
	{"bookmarks", "core/linkding"},
	{"freshrss", "core/freshrss"},
	{"rss", "core/freshrss"},
	{"miniflux", "core/miniflux"},
	{"feeds", "core/miniflux"},
	{"mattermost", "core/mattermost"},
	{"chat", "core/mattermost"},
	{"rocketchat", "core/rocketchat"},
	{"seafile", "core/seafile"},
	{"owncloud", "core/owncloud"},
	{"vikunja", "core/vikunja"},
	{"tasks", "core/vikunja"},
	{"wiki", "core/wikijs"},
	{"wikijs", "core/wikijs"},
	{"bookstack", "core/bookstack"},
	{"docs", "core/bookstack"},
	{"minio", "core/minio"},
	{"s3", "core/minio"},
	{"prometheus", "core/prometheus"},
	{"prom", "core/prometheus"},
	{"alertmanager", "core/alertmanager"},
	{"loki", "core/loki"},
	{"traefik", "core/traefik"},
	{"caddy", "core/caddy"},
	{"jenkins", "core/jenkins"},
	{"gitlab", "core/gitlab"},
	{"woodpecker", "core/woodpecker"},
	{"n8n", "core/n8n"},
	{"workflow", "core/n8n"},
	{"guac", "core/guacamole"},
	{"guacamole", "core/guacamole"},
	{"filebrowser", "core/filebrowser"},
	{"files", "core/filebrowser"},

	// Database web-admin subdomains. HOPS surfaces the *web admin*
	// for a database (pgAdmin / phpMyAdmin / Adminer), not the
	// raw protocol port — protocol URLs aren't browser-clickable
	// and don't belong in a dashboard.
	{"postgres", "core/pgadmin"},
	{"postgresql", "core/pgadmin"},
	{"pgadmin", "core/pgadmin"},
	{"db", "core/pgadmin"},
	{"database", "core/pgadmin"},
	{"mysql", "core/phpmyadmin"},
	{"mariadb", "core/phpmyadmin"},
	{"phpmyadmin", "core/phpmyadmin"},
	{"adminer", "core/adminer"},

	// Generic-but-common homelab service names (no bundled detector).
	{"git", ""},
	{"ci", ""},
	{"drone", ""},
	{"swag", ""},
	{"registry", ""},
	{"drive", ""},
	{"photos", ""},
	{"vault", ""},
	{"dns", ""},
	{"router", ""},
	{"gateway", ""},
	{"nas", ""},
	{"docker", ""},
	{"k8s", ""},
	{"rancher", ""},
	{"dashy", ""},
	{"homepage", ""},
	{"heimdall", ""},
	{"organizr", ""},
	{"home", ""},
	{"hub", ""},
	{"dashboard", ""},
	{"status", ""}}

// forwardIconVariant matches the variant suffixes of a Dashboard Icons file
// name ("immich-dark", "2fauth-light", "foo-light-wordmark").
var forwardIconVariant = regexp.MustCompile(`(-(light|dark|white|alt|full|wordmark|legacy))+$`)

// forwardDNSLabel is a name that can be one DNS label.
var forwardDNSLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// forwardGuessSet is the built list of names, and the shipped icon for each
// name that has one.
type forwardGuessSet struct {
	names []forwardGuess
	icons map[string]string // name → Dashboard Icons slug
}

var forwardGuessesOnce = sync.OnceValue(buildForwardGuessNames)

// forwardGuessNames is every name the home-domain step tries, in order: the
// curated names first, then the name of each app HOPS ships an icon for, in
// alphabetical order. The caller may not change the slice it gets.
func forwardGuessNames() []forwardGuess {
	return slices.Clone(forwardGuessesOnce().names)
}

// forwardShippedIcon is the shipped Dashboard Icon for a guessed name, by the
// rule the guesses are made with: the icon of that name ("immich.svg"), else
// one of its variants ("immich-dark.svg"), first in alphabetical order. ""
// when HOPS ships none.
func forwardShippedIcon(sub string) string {
	return forwardGuessesOnce().icons[sub]
}

func buildForwardGuessNames() forwardGuessSet {
	out := slices.Clone(curatedForwardGuesses)
	seen := make(map[string]bool, len(out))
	for _, g := range out {
		seen[g.Sub] = true
	}
	icons := map[string]string{}
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		// The icons are built into HOPS, so this is a broken build;
		// TestForwardGuessNamesCount catches it before a release.
		slog.Error("discovery: can't list the built-in icons; the home-domain step tries only the curated names",
			"component", "discovery", "error", err)
		return forwardGuessSet{names: out, icons: icons}
	}
	var names []string
	for _, e := range entries { // ReadDir is in name order
		file := e.Name()
		stem := strings.TrimSuffix(file, path.Ext(file)) // a name with dots left is skipped below
		n := forwardIconVariant.ReplaceAllString(strings.ToLower(stem), "")
		if !forwardDNSLabel.MatchString(n) {
			continue
		}
		// Only an SVG is a packaged slug a tile can show (RouteTileIcon).
		if path.Ext(file) == ".svg" {
			if cur, ok := icons[n]; !ok || (cur != n && strings.ToLower(stem) == n) {
				icons[n] = stem
			}
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		out = append(out, forwardGuess{Sub: n})
	}
	return forwardGuessSet{names: out, icons: icons}
}

// forwardCountsWarning is the scan warning for how far the home-domain step
// got: names whose lookup failed, and, when budgetCut may be said (the scan
// itself wasn't stopped), names the time budget never reached. "" when every
// name was checked.
func forwardCountsWarning(c forwardEnumCounts, scanAlive bool) string {
	cut := scanAlive && c.Tried+c.Failed < c.Total
	const failedTail = " couldn't be checked (the DNS server didn't answer or refused). Try again later, or check your DNS server's rate limit."
	switch {
	case cut && c.Failed > 0:
		return fmt.Sprintf("Home domain: checked %d of %d names before time ran out, and %s", c.Tried, c.Total, forwardNameCount(c.Failed)) + failedTail
	case cut:
		return fmt.Sprintf("Home domain: checked %d of %d names before time ran out.", c.Tried, c.Total)
	case c.Failed > 0:
		return "Home domain: " + forwardNameCount(c.Failed) + failedTail
	}
	return ""
}

// forwardNameCount is "1 name" or "n names".
func forwardNameCount(n int) string {
	if n == 1 {
		return "1 name"
	}
	return fmt.Sprintf("%d names", n)
}
