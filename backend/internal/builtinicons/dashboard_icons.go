package builtinicons

import (
	"sort"
	"strings"
)

// CategoryKeywords maps category IDs to keywords for matching icon names
var CategoryKeywords = map[string][]string{
	"containers":     {"docker", "container", "kubernetes", "k8s", "k3s", "podman", "portainer", "rancher", "nomad", "swarm", "helm", "compose", "lxc", "lxd"},
	"media":          {"plex", "jellyfin", "emby", "kodi", "sonarr", "radarr", "lidarr", "bazarr", "tautulli", "overseerr", "ombi", "audiobookshelf", "navidrome", "music", "video", "stream", "media", "tv", "movie", "photo", "image", "gallery", "immich", "photoprism", "kavita", "stash", "youtube", "spotify", "netflix", "twitch"},
	"downloads":      {"torrent", "qbittorrent", "deluge", "transmission", "nzbget", "sabnzbd", "usenet", "download", "prowlarr", "jackett", "flaresolverr", "autobrr", "readarr", "whisparr", "mylar", "medusa", "sickgear", "rutorrent", "aria"},
	"monitoring":     {"grafana", "prometheus", "monitor", "alert", "metric", "log", "uptime", "kuma", "netdata", "zabbix", "nagios", "datadog", "elastic", "kibana", "splunk", "influx", "telegraf", "glances", "healthcheck", "statping", "gatus"},
	"storage":        {"nextcloud", "owncloud", "seafile", "syncthing", "storage", "backup", "nas", "minio", "s3", "ceph", "gluster", "duplicati", "restic", "borg", "kopia", "rclone", "filebrowser", "paperless", "calibre", "komga", "tandoor", "mealie", "grocy", "homebox"},
	"networking":     {"nginx", "traefik", "caddy", "haproxy", "proxy", "dns", "vpn", "wireguard", "openvpn", "tailscale", "zerotier", "cloudflare", "pihole", "adguard", "network", "firewall", "pfsense", "opnsense", "router", "unifi", "ubiquiti", "mikrotik", "cisco"},
	"databases":      {"postgres", "mysql", "mariadb", "mongo", "redis", "database", "db", "sql", "sqlite", "cassandra", "couchdb", "elasticsearch", "clickhouse", "timescale", "oracle", "mssql"},
	"development":    {"github", "gitlab", "gitea", "git", "code", "dev", "ci", "cd", "jenkins", "drone", "argo", "harbor", "npm", "yarn", "webpack", "vscode", "ide", "docker-registry", "sonar", "nexus", "artifactory"},
	"communication":  {"chat", "message", "mail", "email", "discord", "slack", "telegram", "matrix", "rocket", "mattermost", "teams", "zoom", "gotify", "ntfy", "pushover", "apprise", "smtp", "imap"},
	"automation":     {"homeassistant", "home-assistant", "nodered", "node-red", "n8n", "mqtt", "zigbee", "zwave", "esphome", "tasmota", "homebridge", "openhab", "domoticz", "frigate", "scrypted", "automation", "iot", "smart", "hass"},
	"os":             {"ubuntu", "debian", "fedora", "centos", "redhat", "arch", "linux", "windows", "macos", "freebsd", "alpine", "truenas", "openmediavault", "os", "operating"},
	"security":       {"auth", "vault", "bitwarden", "keepass", "password", "security", "encrypt", "ssl", "tls", "cert", "letsencrypt", "authelia", "keycloak", "crowdsec", "fail2ban", "2fa", "totp"},
	"cloud":          {"aws", "azure", "gcp", "google-cloud", "digitalocean", "linode", "vultr", "hetzner", "ovh", "cloud", "serverless", "lambda", "terraform", "ansible", "pulumi"},
	"hardware":       {"intel", "amd", "nvidia", "raspberry", "pi", "hp", "dell", "lenovo", "asus", "synology", "qnap", "cpu", "gpu", "hardware"},
	"virtualization": {"proxmox", "vmware", "esxi", "virtualbox", "kvm", "qemu", "hyper-v", "xen", "virtual", "vm", "hypervisor", "virt"},
}

// SpecificApps maps specific icon names to categories (overrides keyword matching)
var SpecificApps = map[string]string{
	// Automation (home automation that might otherwise match other categories)
	"home-assistant": "automation",
	"homeassistant":  "automation",
	"node-red":       "automation",
	"nodered":        "automation",
	"n8n":            "automation",
	"frigate":        "automation",
	"scrypted":       "automation",
	"double-take":    "automation",
	"compreface":     "automation",
	"zigbee2mqtt":    "automation",
	"zwave-js-ui":    "automation",
	"esphome":        "automation",
	"tasmota":        "automation",
	"homebridge":     "automation",
	"openhab":        "automation",
	"domoticz":       "automation",
	"hass":           "automation",

	// Media
	"plex":           "media",
	"jellyfin":       "media",
	"emby":           "media",
	"sonarr":         "media",
	"radarr":         "media",
	"lidarr":         "media",
	"bazarr":         "media",
	"tautulli":       "media",
	"overseerr":      "media",
	"ombi":           "media",
	"audiobookshelf": "media",
	"navidrome":      "media",
	"kavita":         "media",
	"stash":          "media",
	"immich":         "media",
	"photoprism":     "media",

	// Downloads
	"qbittorrent":  "downloads",
	"deluge":       "downloads",
	"transmission": "downloads",
	"prowlarr":     "downloads",
	"jackett":      "downloads",
	"flaresolverr": "downloads",
	"readarr":      "downloads",
	"whisparr":     "downloads",
	"nzbget":       "downloads",
	"sabnzbd":      "downloads",
	"rutorrent":    "downloads",
	"autobrr":      "downloads",

	// Networking
	"nginx":        "networking",
	"traefik":      "networking",
	"caddy":        "networking",
	"pihole":       "networking",
	"adguard-home": "networking",
	"adguard":      "networking",
	"pfsense":      "networking",
	"opnsense":     "networking",
	"unifi":        "networking",
	"wireguard":    "networking",
	"tailscale":    "networking",
	"zerotier":     "networking",
	"cloudflare":   "networking",
	"cloudflared":  "networking",

	// Containers
	"docker":     "containers",
	"portainer":  "containers",
	"rancher":    "containers",
	"kubernetes": "containers",

	// Security
	"vaultwarden": "security",
	"bitwarden":   "security",
	"authelia":    "security",
	"keycloak":    "security",
	"crowdsec":    "security",

	// Virtualization
	"proxmox":    "virtualization",
	"vmware":     "virtualization",
	"virtualbox": "virtualization",

	// Monitoring
	"hops":        "monitoring", // contains "os"; HOPS is a dashboard, not an OS
	"grafana":     "monitoring",
	"prometheus":  "monitoring",
	"uptime-kuma": "monitoring",
	"netdata":     "monitoring",

	// Storage
	"nextcloud":     "storage",
	"paperless":     "storage",
	"paperless-ngx": "storage",
	"filebrowser":   "storage",
}

// keywordCategoryOrder is the fixed order the keyword lists are tried in (Task 154: Go's map order
// is random, so the old guess could differ from one start to the next for a name that matches two
// lists). It is the order the categories are seeded in.
var keywordCategoryOrder = []string{
	"containers", "media", "downloads", "monitoring", "storage", "networking", "databases",
	"development", "communication", "automation", "os", "security", "cloud", "hardware", "virtualization",
}

// specificAppOrder is SpecificApps' names, longest first (then A–Z): a name that contains two of
// them takes the longer, more specific one ("home-assistant" before "hass").
var specificAppOrder = func() []string {
	names := make([]string, 0, len(SpecificApps))
	for n := range SpecificApps {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) > len(names[j])
		}
		return names[i] < names[j]
	})
	return names
}()

// keywordGuess is HOPS's own guess from an icon's name: an exact SpecificApps name, then a
// SpecificApps name at the start of one of its words, then the first keyword list (keywordCategoryOrder)
// with a keyword that really matches it (keywordIn). ok is false when nothing matched: there is no fallback here (until
// Task 154 everything unmatched went to Development).
func keywordGuess(iconName string) (category string, ok bool) {
	nameLower := strings.ToLower(iconName)
	if category, ok := SpecificApps[nameLower]; ok {
		return category, true
	}
	for _, appName := range specificAppOrder {
		// At the start of a word ("plexrequests", "whats-up-docker"), never inside one ("perplexity"
		// holds "plex"), and never the other way round (the old "box" → virtualbox).
		if strings.HasPrefix(nameLower, appName) || strings.Contains(nameLower, "-"+appName) {
			return SpecificApps[appName], true
		}
	}
	for _, category := range keywordCategoryOrder {
		for _, keyword := range CategoryKeywords[category] {
			if keywordIn(nameLower, keyword) {
				return category, true
			}
		}
	}
	// Last, a suffix keyword at a word's end ("nordvpn"): only when no keyword matched outright, so
	// "truenas-scale" stays with truenas (Operating Systems), not "nas".
	for _, category := range keywordCategoryOrder {
		for _, keyword := range CategoryKeywords[category] {
			if suffixKeywords[keyword] && endsAWord(nameLower, keyword) {
				return category, true
			}
		}
	}
	return "", false
}

// keywordIn: does the keyword really match the name? A short keyword hidden inside another word is
// not a match (Task 154: "pinterest" holds "pi", "costco" holds "os", "logitech" holds "log"). One of
// 3 letters or fewer must be a whole word of the name (words split at - and _); one of 4 letters a
// whole word or the name's start ("mailcow", "authentik"); a longer one may be anywhere in it.
// (keywordGuess then tries suffixKeywords at a word's end: "nordvpn".)
func keywordIn(name, keyword string) bool {
	switch {
	case len(keyword) <= 3:
		return hasWord(name, keyword)
	case len(keyword) == 4:
		return hasWord(name, keyword) || strings.HasPrefix(name, keyword)
	default:
		return strings.Contains(name, keyword)
	}
}

// suffixKeywords also match at the end of a word, where products put them ("nordvpn", "freenas",
// "zohomail", "snapchat", "fusionauth", "ddns"). Only these: "os", "db", "log" and "pi" end too many
// other names (thanos, tmdb, openchangelog, strapi), so those apps are named in appNames instead.
var suffixKeywords = map[string]bool{"vpn": true, "nas": true, "mail": true, "chat": true, "auth": true, "dns": true}

func endsAWord(name, suffix string) bool {
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' }) {
		if strings.HasSuffix(w, suffix) {
			return true
		}
	}
	return false
}

func hasWord(name, word string) bool {
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' }) {
		if w == word {
			return true
		}
	}
	return false
}

// LegacyGuesses is every category the importer before Task 154 could have given an icon called
// iconName: its guess walked Go maps in random order, sent anything unmatched to Development, and
// (before 3.0) had no "hops" entry in SpecificApps. A library row still in one of these was put there
// by HOPS, not by you.
func LegacyGuesses(iconName string) map[string]bool {
	out := map[string]bool{}
	nameLower := strings.ToLower(iconName)
	for _, withHops := range []bool{true, false} {
		if c, ok := SpecificApps[nameLower]; ok && (withHops || nameLower != "hops") {
			out[c] = true
			continue
		}
		found := false
		for appName, c := range SpecificApps {
			if !withHops && appName == "hops" {
				continue
			}
			if strings.Contains(nameLower, appName) || strings.Contains(appName, nameLower) {
				out[c] = true
				found = true
			}
		}
		if found {
			continue
		}
		for c, keywords := range CategoryKeywords {
			for _, k := range keywords {
				if strings.Contains(nameLower, k) {
					out[c] = true
					found = true
					break
				}
			}
		}
		if !found {
			out["development"] = true
		}
	}
	return out
}

// IconDisplayName is a built-in icon's name from its file or icon name: words split at - and _, each
// with a capital, as HOPS has always named its app icons. The data rework's built-in catalogue
// (store.BuiltInIcon) names every built-in icon with it.
func IconDisplayName(name string) string { return formatDisplayName(name) }

// formatDisplayName converts a filename to a display name
func formatDisplayName(filename string) string {
	// Replace hyphens and underscores with spaces
	name := strings.ReplaceAll(filename, "-", " ")
	name = strings.ReplaceAll(name, "_", " ")

	// Title case each word
	words := strings.Fields(name)
	for i, word := range words {
		if len(word) > 0 {
			words[i] = strings.ToUpper(string(word[0])) + strings.ToLower(word[1:])
		}
	}

	return strings.Join(words, " ")
}
