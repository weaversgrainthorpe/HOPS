package database

import (
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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

// ImportDashboardIcons keeps the app-icon library rows in step with the Dashboard Icons that ship
// with HOPS. It runs on every start (an upgraded install gets the icons a newer release packages):
//
//  1. Import (one transaction; a failure is returned and stops the start, as before): each shipped
//     logo with no row gets one, in the category the rules give it (appIconRules). A light or dark
//     copy (name-dark / name-light whose name is shipped too) gets no row: it is listed with its
//     logo. An existing icon with the same id (including a user's own) is left alone.
//  2. Re-sort (Task 154; its own transaction): each row HOPS made and you haven't changed (untouched)
//     moves to the category the rules give it now; a copy's row to its logo's built-in row's category.
//     Rows you changed or made are never touched. It logs "Re-sorted n app icons: …" and how many
//     were left alone. A failure here does NOT stop HOPS: it is rolled back (every row keeps the
//     category it had), logged as an error, and returned as `notice`.
//
// notice is a sentence for the admin ("" when there is nothing to say): the re-sort failed, or the
// built-in Other apps category can't be used. Initialize shows it as a warning until a start without it.
// Pass an fs.FS rooted at the directory holding the .svg files (the embedded dashboard-icons).
func ImportDashboardIcons(db *sql.DB, iconsFS fs.FS) (notice string, err error) {
	data, err := dashboardCategoryData()
	if err != nil {
		return "", err
	}
	entries, err := fs.ReadDir(iconsFS, ".")
	if err != nil {
		return "", fmt.Errorf("failed to read dashboard icons filesystem: %w", err)
	}
	shipped := map[string]bool{}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".svg") {
			continue
		}
		n := strings.TrimSuffix(e.Name(), ".svg")
		shipped[n] = true
		files = append(files, n)
	}
	sort.Strings(files)

	rules, err := importAppIcons(db, data, files, shipped)
	if err != nil {
		return "", err
	}
	if !rules.otherApps {
		notice = otherAppsUnusableNotice(rules.cats)
		slog.Warn(notice, "component", "icons", "category", OtherAppsCategoryID)
	}
	if rerr := resortAppIcons(db, rules, files, shipped); rerr != nil {
		slog.Error("the app icons couldn't be re-sorted; they keep the categories they had", "component", "icons", "error", rerr)
		failed := "HOPS couldn't sort its app icons into categories when it started (" + rerr.Error() + "). They keep the categories " +
			"they had, and HOPS tries again at the next start. " + plainerr.LogsHaveReason
		if notice != "" {
			notice += ". " + failed
		} else {
			notice = failed
		}
	}
	return notice, nil
}

// otherAppsUnusableNotice: the built-in Other apps category is missing, or its id is one of your own
// categories (HOPS 1 and 2 let you type a category's id).
func otherAppsUnusableNotice(cats map[string]iconCategoryRow) string {
	if c, ok := cats[OtherAppsCategoryID]; ok && !c.preset {
		return fmt.Sprintf("Your icon category %q uses the id HOPS needs for its built-in Other apps category, so app icons HOPS "+
			"can't place stay where they are. To fix it, delete %q in Settings › Icons › Manage categories (move its icons to "+
			"another category when asked); HOPS adds Other apps at the next start", c.name, c.name)
	}
	return "HOPS's built-in Other apps icon category is missing, so app icons HOPS can't place stay where they are. HOPS adds it again at the next start"
}

// importAppIcons is step 1: a row for each shipped logo that has none.
func importAppIcons(db *sql.DB, data map[string][]string, files []string, shipped map[string]bool) (appIconRules, error) {
	tx, err := db.Begin()
	if err != nil {
		return appIconRules{}, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned

	cats, err := readIconCategories(tx)
	if err != nil {
		return appIconRules{}, err
	}
	rules := newAppIconRules(data, cats)
	rows, err := readAppIconRows(tx)
	if err != nil {
		return appIconRules{}, err
	}
	imported, copies := 0, 0
	for _, f := range files {
		if _, ok := copyBase(f, shipped); ok {
			copies++
			continue
		}
		id := strings.ToLower(f)
		if _, ok := rows[id]; ok {
			continue
		}
		category, ok := rules.category(f)
		if !ok {
			// Only when Other apps can't be used (the notice says so): where HOPS always put them.
			category = "development"
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 1)`,
			id, formatDisplayName(f), category, dashboardImageURL(f)); err != nil {
			return appIconRules{}, fmt.Errorf("failed to add the %s icon: %w", f, err)
		}
		imported++
	}
	if err := tx.Commit(); err != nil {
		return appIconRules{}, fmt.Errorf("failed to commit dashboard icons: %w", err)
	}
	if imported > 0 {
		slog.Info("imported dashboard icons", "component", "icons", "imported", imported, "copies_with_their_logo", copies)
	}
	return rules, nil
}

// resortAppIcons is step 2, all or nothing.
func resortAppIcons(db *sql.DB, rules appIconRules, files []string, shipped map[string]bool) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't start: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path every change is undone

	rows, err := readAppIconRows(tx)
	if err != nil {
		return err
	}
	moved := map[string]int{}
	resorted, leftAlone := 0, 0
	for _, f := range files { // sorted: a logo ("foo") always before its copies ("foo-dark")
		r, ok := rows[strings.ToLower(f)]
		if !ok || !r.preset || r.imageURL != dashboardImageURL(f) {
			continue
		}
		want, ok := rules.category(f)
		if base, isCopy := copyBase(f, shipped); isCopy {
			if b, has := rows[strings.ToLower(base)]; has && b.preset {
				want, ok = b.category, true // its logo's built-in row, even in a category you chose
			} else {
				want, ok = rules.category(base) // never a row of your own
			}
		}
		if !ok || r.category == want {
			continue
		}
		if !rules.untouched(r, f) {
			leftAlone++
			continue
		}
		if _, err := tx.Exec(`UPDATE icons SET category_id = ? WHERE id = ? AND is_preset = 1`, want, r.id); err != nil {
			return fmt.Errorf("the %s icon: %w", f, err)
		}
		r.category = want
		rows[r.id] = r
		moved[want]++
		resorted++
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("couldn't save: %w", err)
	}
	if resorted > 0 {
		slog.Info(resortSummary(resorted, moved, rules.cats), "component", "icons", "left_alone", leftAlone)
	}
	if leftAlone > 0 {
		slog.Info(fmt.Sprintf("Left %d app %s in a category you chose (HOPS only moves the ones it filed itself)", leftAlone, plural(leftAlone, "icon", "icons")),
			"component", "icons", "left_alone", leftAlone)
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// resortSummary is the log line: "Re-sorted 1,215 app icons: 640 to Other apps, 120 to Media & Streaming, …"
// (largest first, then by name).
func resortSummary(n int, moved map[string]int, cats map[string]iconCategoryRow) string {
	ids := make([]string, 0, len(moved))
	for id := range moved {
		ids = append(ids, id)
	}
	name := func(id string) string {
		if c, ok := cats[id]; ok {
			return c.name
		}
		return id
	}
	sort.Slice(ids, func(i, j int) bool {
		if moved[ids[i]] != moved[ids[j]] {
			return moved[ids[i]] > moved[ids[j]]
		}
		return name(ids[i]) < name(ids[j])
	})
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("%d to %s", moved[id], name(id))
	}
	return fmt.Sprintf("Re-sorted %d app %s: %s", n, plural(n, "icon", "icons"), strings.Join(parts, ", "))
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

// legacyGuesses is every category the importer before Task 154 could have given an icon called
// iconName: its guess walked Go maps in random order, sent anything unmatched to Development, and
// (before 3.0) had no "hops" entry in SpecificApps. A library row still in one of these was put there
// by HOPS, not by you.
func legacyGuesses(iconName string) map[string]bool {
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
