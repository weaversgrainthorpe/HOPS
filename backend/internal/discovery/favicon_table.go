package discovery

// Bundled favicon-hash → suggested-tile lookup table. After the
// specific fingerprint detectors run, the orchestrator computes a
// Shodan-style MMH3 hash of /favicon.ico on each unclaimed HTTP port
// and consults this table. A hit emits a Result with the table's
// suggested name + icon + category — useful for catching services
// hidden behind reverse proxies that strip identifying body content
// but still pass the favicon through.
//
// The built-in list is a small, checked starter set. An entry ships only if
// its hash was checked against what the real app actually serves at
// /favicon.ico: either taken from a real install, or fetched from the app's
// official container image run locally. The comment on each entry says which.
// A wrong entry gives a tile the wrong name and icon, which is worse than no
// entry, so apps whose favicon could not be checked are left out.
//
// The hash is faviconHash: signed 32-bit MMH3 of the base64 form of the
// first faviconReadCap bytes of the /favicon.ico answer. For icons up to
// 32 KB that equals the Shodan convention; a bigger icon hashes its first
// 32 KB, so a Shodan hash of a bigger file never matches.
//
// Each entry can be switched off on Settings › Discovery › Icon fingerprints.
//
// Adding more: an admin adds their own on the Icon fingerprints page (or
// imports a CSV there). With the log level at Debug, a scan logs the hash of
// every icon it sees as `discovery: favicon hashed` (the `mmh3` field). To add a
// built-in here, check the hash against the real app the same way and say how
// in the entry's comment.

// FaviconMatch is the tile suggestion attached to a known favicon
// hash. SuggestedDesc defaults to "<Name> (favicon match)" when blank.
type FaviconMatch struct {
	Name     string
	Icon     string
	Category string
	Desc     string
}

// faviconHashTable maps int32 MMH3 hashes to suggestions. A var so tests can
// mutate it without touching the seed function.
var faviconHashTable = seedFaviconHashTable()

// seedFaviconHashTable is the checked starter set. How each was checked:
// "live" = taken from a real install; "image" = the app's official container
// image, run locally, served exactly these bytes at /favicon.ico.
func seedFaviconHashTable() map[int32]FaviconMatch {
	m := func(name, icon, category string) FaviconMatch {
		return FaviconMatch{Name: name, Icon: icon, Category: category, Desc: name + " (favicon match)"}
	}
	return map[int32]FaviconMatch{
		1465395509:  m("Audiobookshelf", "audiobookshelf", CategoryMedia), // live + image ghcr.io/advplyr/audiobookshelf
		459794397:   m("FreshRSS", "freshrss", CategoryDocuments),         // image freshrss/freshrss
		-799972952:  m("Heimdall", "heimdall", CategoryOther),             // image lscr.io/linuxserver/heimdall
		-1476542683: m("Lidarr", "lidarr", CategoryDownloads),             // image lscr.io/linuxserver/lidarr
		152331619:   m("Mealie", "mealie", CategoryDocuments),             // image ghcr.io/mealie-recipes/mealie
		-1695395035: m("Overseerr", "overseerr", CategoryDownloads),       // image sctx/overseerr
		62727937:    m("Prowlarr", "prowlarr", CategoryDownloads),         // image lscr.io/linuxserver/prowlarr
		1059828084:  m("ProxMenux", "proxmenu", CategoryVirtualization),   // live
		2017541283:  m("Proxmox", "proxmox", CategoryVirtualization),      // live (a Proxmox VE install)
		-1852112545: m("Radarr", "radarr", CategoryDownloads),             // image lscr.io/linuxserver/radarr
		-1308238121: m("Reolink", "reolink", CategorySurveillance),        // live (a Reolink camera)
		-1939892142: m("SABnzbd", "sabnzbd", CategoryDownloads),           // image lscr.io/linuxserver/sabnzbd
		-783485946:  m("Sonarr", "sonarr", CategoryDownloads),             // image lscr.io/linuxserver/sonarr
		1752131761:  m("Traefik", "traefik", CategoryNetwork),             // image traefik (dashboard, --api.insecure)
		1866999254:  m("Uptime Kuma", "uptime-kuma", CategoryMonitoring),  // image louislam/uptime-kuma:1
		248264621:   m("wallabag", "wallabag", CategoryDocuments),         // image wallabag/wallabag (34 KB: first 32 KB hashed)
	}
}
