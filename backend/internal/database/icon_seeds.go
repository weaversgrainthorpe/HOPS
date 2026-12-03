package database

import (
	"database/sql"
	"fmt"
	"log/slog"
)

// UploadsCategoryID is the built-in category uploaded icons go into by default.
const UploadsCategoryID = "uploads"

// FoundIconsCategoryID is the built-in category a page's own icon (favicon)
// is saved into when a tile is made with it (the address lookup, Add to
// HOPS, Discovery).
const FoundIconsCategoryID = "found"

// FoundIconsCategoryName is that category's shown name (3.2: "Discovered").
const FoundIconsCategoryName = "Discovered"

// foundIconsCategoryOldName is the name installs seeded before 3.2 have.
const foundIconsCategoryOldName = "Found on your network"

// BuiltInIconCategory is one of the icon categories HOPS ships: its id, shown name, icon and order
// (-1: kept apart from the app categories).
type BuiltInIconCategory struct {
	ID    string
	Name  string
	Icon  string
	Order int
}

// BuiltInIconCategories are the icon categories HOPS ships, written once, here: seedIconData copies
// them into today's icon_categories table, and the data rework's built-in catalogue
// (store.BuiltInCategory) reads them from here, never from a copy.
var BuiltInIconCategories = []BuiltInIconCategory{
	// Where uploads go by default (Settings › Icons, the icon editor):
	// built in, so it can't be renamed or deleted; no app meaning.
	{UploadsCategoryID, "Uploads", "mdi:upload", -1},
	// Pages' own icons, saved when a tile is made with one: built in too.
	{FoundIconsCategoryID, FoundIconsCategoryName, "mdi:lan", -1},
	{"containers", "Containers", "mdi:docker", 0},
	{"media", "Media & Streaming", "mdi:play-circle", 1},
	{"downloads", "Downloads", "mdi:download", 2},
	{"monitoring", "Monitoring", "mdi:chart-line", 3},
	{"storage", "Storage & Cloud", "mdi:cloud", 4},
	{"networking", "Networking", "mdi:network", 5},
	{"databases", "Databases", "mdi:database", 6},
	{"development", "Development", "mdi:code-tags", 7},
	{"communication", "Communication", "mdi:forum", 8},
	{"automation", "Automation", "mdi:home-automation", 9},
	{"os", "Operating Systems", "mdi:desktop-tower", 10},
	{"security", "Security", "mdi:shield-lock", 11},
	{"cloud", "Cloud Providers", "mdi:cloud-outline", 12},
	{"hardware", "Hardware", "mdi:chip", 13},
	{"virtualization", "Virtualization", "mdi:server", 14},
	{"audio", "Audio", "mdi:waveform", 15},
	{"cameras", "Cameras & Surveillance", "mdi:cctv", 16},
	{"sensors", "Smart Home & Sensors", "mdi:home-thermometer", 17},
	// App icons no rule places (Task 154; ImportDashboardIcons).
	{OtherAppsCategoryID, OtherAppsCategoryName, "mdi:apps", 18},
}

// BuiltInIconPick is one of HOPS's picks: a Material Design icon HOPS puts in one of its own categories, under a
// name of its own (a fallback and representative for the category). ID is its row id in the old icons table.
type BuiltInIconPick struct {
	ID       string
	Name     string
	Icon     string
	Category string
}

// BuiltInIconPicks are HOPS's picks, written once, here: seedIconData copies them into today's icons table, and
// the data rework's built-in catalogue (store.BuiltInIcon) reads them from here, never from a copy (owner
// 2026-11-29: "HOPS's 18 categories for app logos and HOPS's picks"). App icons come from the embedded
// dashboard-icons files (ImportDashboardIcons).
var BuiltInIconPicks = []BuiltInIconPick{
	// Generic category icons - these serve as fallbacks and category representatives
	{"containers-generic", "Container", "mdi:package-variant-closed", "containers"},
	{"media-generic", "Media", "mdi:filmstrip", "media"},
	{"media-play", "Media Player", "mdi:play-circle", "media"},
	{"media-library", "Media Library", "mdi:movie-open", "media"},
	{"downloads-generic", "Downloads", "mdi:download", "downloads"},
	{"downloads-arrow", "Download Arrow", "mdi:arrow-down-bold-circle", "downloads"},
	{"monitoring-generic", "Monitoring", "mdi:chart-line", "monitoring"},
	{"monitoring-pulse", "Pulse", "mdi:pulse", "monitoring"},
	{"monitoring-gauge", "Gauge", "mdi:gauge", "monitoring"},
	{"monitoring-eye", "Eye Monitor", "mdi:eye", "monitoring"},
	{"storage-generic", "Storage", "mdi:nas", "storage"},
	{"storage-hdd", "Hard Drive", "mdi:harddisk", "storage"},
	{"storage-folder", "Folder Network", "mdi:folder-network", "storage"},
	{"storage-database", "Database Storage", "mdi:database", "storage"},
	{"networking-generic", "Network", "mdi:network", "networking"},
	{"networking-lan", "LAN", "mdi:lan", "networking"},
	{"networking-router", "Router", "mdi:router", "networking"},
	{"networking-ethernet", "Ethernet", "mdi:ethernet", "networking"},
	{"networking-wifi", "WiFi", "mdi:wifi", "networking"},
	{"networking-firewall", "Firewall", "mdi:wall-fire", "networking"},
	{"networking-switch", "Network Switch", "mdi:switch", "networking"},
	{"networking-vpn", "VPN", "mdi:vpn", "networking"},
	{"databases-generic", "Database", "mdi:database", "databases"},
	{"databases-server", "Database Server", "mdi:database-cog", "databases"},
	{"databases-sql", "SQL", "mdi:database-search", "databases"},
	{"databases-nosql", "NoSQL", "mdi:database-marker", "databases"},
	{"development-generic", "Development", "mdi:code-tags", "development"},
	{"development-code", "Code", "mdi:code-braces", "development"},
	{"development-terminal", "Terminal", "mdi:console", "development"},
	{"development-git", "Git", "mdi:git", "development"},
	{"development-api", "API", "mdi:api", "development"},
	{"communication-generic", "Communication", "mdi:forum", "communication"},
	{"communication-chat", "Chat", "mdi:chat", "communication"},
	{"communication-message", "Message", "mdi:message", "communication"},
	{"communication-email", "Email", "mdi:email", "communication"},
	{"communication-video", "Video Call", "mdi:video", "communication"},
	{"automation-generic", "Automation", "mdi:home-automation", "automation"},
	{"automation-robot", "Robot", "mdi:robot", "automation"},
	{"automation-workflow", "Workflow", "mdi:sitemap", "automation"},
	{"automation-script", "Script", "mdi:script-text", "automation"},
	{"os-generic", "Operating System", "mdi:desktop-tower", "os"},
	{"os-linux", "Linux", "mdi:linux", "os"},
	{"os-windows", "Windows", "mdi:microsoft-windows", "os"},
	{"os-apple", "Apple", "mdi:apple", "os"},
	{"os-server", "Server OS", "mdi:server", "os"},
	{"security-generic", "Security", "mdi:shield-lock", "security"},
	{"security-key", "Key", "mdi:key", "security"},
	{"security-password", "Password", "mdi:form-textbox-password", "security"},
	{"security-lock", "Lock", "mdi:lock", "security"},
	{"security-auth", "Authentication", "mdi:account-key", "security"},
	{"cloud-generic", "Cloud", "mdi:cloud", "cloud"},
	{"cloud-server", "Cloud Server", "mdi:cloud-outline", "cloud"},
	{"cloud-upload", "Cloud Upload", "mdi:cloud-upload", "cloud"},
	{"cloud-download", "Cloud Download", "mdi:cloud-download", "cloud"},
	{"cloud-sync", "Cloud Sync", "mdi:cloud-sync", "cloud"},
	{"hardware-generic", "Hardware", "mdi:chip", "hardware"},
	{"hardware-cpu", "CPU", "mdi:cpu-64-bit", "hardware"},
	{"hardware-memory", "Memory", "mdi:memory", "hardware"},
	{"hardware-ssd", "SSD", "mdi:harddisk", "hardware"},
	{"hardware-gpu", "GPU", "mdi:expansion-card", "hardware"},
	{"hardware-server", "Server Hardware", "mdi:server", "hardware"},
	{"virtualization-generic", "Virtualization", "mdi:server-network", "virtualization"},
	{"virtualization-vm", "Virtual Machine", "mdi:monitor-multiple", "virtualization"},
	{"virtualization-hypervisor", "Hypervisor", "mdi:layers", "virtualization"},
	{"virtualization-cluster", "Cluster", "mdi:server-network-outline", "virtualization"},

	// Audio - speakers, microphones, music, soundwaves
	{"audio-waveform", "Soundwave", "mdi:waveform", "audio"},
	{"audio-sine-wave", "Sine Wave", "mdi:sine-wave", "audio"},
	{"audio-ear", "Ear", "mdi:ear-hearing", "audio"},
	{"audio-music", "Music", "mdi:music", "audio"},
	{"audio-music-note", "Music Note", "mdi:music-note", "audio"},
	{"audio-music-circle", "Music Circle", "mdi:music-circle", "audio"},
	{"audio-music-clef-treble", "Treble Clef", "mdi:music-clef-treble", "audio"},
	{"audio-album", "Album", "mdi:album", "audio"},
	{"audio-playlist", "Playlist", "mdi:playlist-music", "audio"},
	{"audio-podcast", "Podcast", "mdi:podcast", "audio"},
	{"audio-radio", "Radio", "mdi:radio", "audio"},
	{"audio-radio-tower", "Radio Tower", "mdi:radio-tower", "audio"},
	{"audio-speaker", "Speaker", "mdi:speaker", "audio"},
	{"audio-speaker-wireless", "Wireless Speaker", "mdi:speaker-wireless", "audio"},
	{"audio-speaker-multiple", "Multi-Room Speakers", "mdi:speaker-multiple", "audio"},
	{"audio-microphone", "Microphone", "mdi:microphone", "audio"},
	{"audio-microphone-variant", "Microphone Variant", "mdi:microphone-variant", "audio"},
	{"audio-headphones", "Headphones", "mdi:headphones", "audio"},
	{"audio-headset", "Headset", "mdi:headset", "audio"},
	{"audio-volume-high", "Volume High", "mdi:volume-high", "audio"},
	{"audio-volume-medium", "Volume Medium", "mdi:volume-medium", "audio"},
	{"audio-volume-low", "Volume Low", "mdi:volume-low", "audio"},
	{"audio-volume-mute", "Volume Mute", "mdi:volume-mute", "audio"},
	{"audio-equalizer", "Equalizer", "mdi:equalizer", "audio"},
	{"audio-surround-sound", "Surround Sound", "mdi:surround-sound", "audio"},
	{"audio-bluetooth", "Bluetooth Audio", "mdi:bluetooth-audio", "audio"},
	{"audio-cast", "Cast Audio", "mdi:cast-audio", "audio"},
	{"audio-cassette", "Cassette", "mdi:cassette", "audio"},
	{"audio-metronome", "Metronome", "mdi:metronome", "audio"},
	{"audio-record-player", "Record Player", "mdi:record-player", "audio"},

	// Cameras & Surveillance - CCTV, NVR, security cameras, motion
	{"cameras-cctv", "CCTV Camera", "mdi:cctv", "cameras"},
	{"cameras-cctv-off", "CCTV Off", "mdi:cctv-off", "cameras"},
	{"cameras-video", "Video", "mdi:video", "cameras"},
	{"cameras-video-outline", "Video Outline", "mdi:video-outline", "cameras"},
	{"cameras-video-wireless", "Wireless Camera", "mdi:video-wireless", "cameras"},
	{"cameras-camera", "Camera", "mdi:camera", "cameras"},
	{"cameras-camera-outline", "Camera Outline", "mdi:camera-outline", "cameras"},
	{"cameras-camera-iris", "Camera Iris", "mdi:camera-iris", "cameras"},
	{"cameras-camera-front", "Front Camera", "mdi:camera-front", "cameras"},
	{"cameras-camera-rear", "Rear Camera", "mdi:camera-rear", "cameras"},
	{"cameras-doorbell", "Doorbell", "mdi:doorbell", "cameras"},
	{"cameras-doorbell-video", "Video Doorbell", "mdi:doorbell-video", "cameras"},
	{"cameras-webcam", "Webcam", "mdi:webcam", "cameras"},
	{"cameras-motion-sensor", "Motion Sensor", "mdi:motion-sensor", "cameras"},
	{"cameras-eye", "Eye / Watching", "mdi:eye", "cameras"},
	{"cameras-eye-outline", "Eye Outline", "mdi:eye-outline", "cameras"},
	{"cameras-eye-circle", "Eye Circle", "mdi:eye-circle", "cameras"},
	{"cameras-monitor", "Monitor", "mdi:monitor", "cameras"},
	{"cameras-monitor-multiple", "Multi-Monitor", "mdi:monitor-multiple", "cameras"},
	{"cameras-monitor-eye", "Monitor Eye", "mdi:monitor-eye", "cameras"},
	{"cameras-account-eye", "Watching Account", "mdi:account-eye", "cameras"},
	{"cameras-shield-account", "Shielded Account", "mdi:shield-account", "cameras"},
	{"cameras-shield-search", "Security Search", "mdi:shield-search", "cameras"},
	{"cameras-record-rec", "Recording", "mdi:record-rec", "cameras"},
	{"cameras-video-vintage", "Vintage Video", "mdi:video-vintage", "cameras"},
	{"cameras-image", "Image", "mdi:image", "cameras"},
	{"cameras-image-multiple", "Multiple Images", "mdi:image-multiple", "cameras"},
	{"cameras-alarm-light", "Alarm Light", "mdi:alarm-light", "cameras"},
	{"cameras-radar", "Radar", "mdi:radar", "cameras"},
	{"cameras-magnify-scan", "Scan", "mdi:magnify-scan", "cameras"},

	// Smart Home & Sensors - lights, switches, thermostats, doors, windows, env sensors
	{"sensors-thermometer", "Thermometer", "mdi:thermometer", "sensors"},
	{"sensors-thermostat", "Thermostat", "mdi:thermostat", "sensors"},
	{"sensors-thermostat-box", "Thermostat Box", "mdi:thermostat-box", "sensors"},
	{"sensors-home-thermometer", "Home Thermometer", "mdi:home-thermometer", "sensors"},
	{"sensors-lightbulb", "Lightbulb", "mdi:lightbulb", "sensors"},
	{"sensors-lightbulb-on", "Light On", "mdi:lightbulb-on", "sensors"},
	{"sensors-lightbulb-off", "Light Off", "mdi:lightbulb-off", "sensors"},
	{"sensors-light-switch", "Light Switch", "mdi:light-switch", "sensors"},
	{"sensors-toggle-switch", "Toggle Switch", "mdi:toggle-switch", "sensors"},
	{"sensors-ceiling-light", "Ceiling Light", "mdi:ceiling-light", "sensors"},
	{"sensors-lamp", "Lamp", "mdi:lamp", "sensors"},
	{"sensors-motion-sensor", "Motion Sensor", "mdi:motion-sensor", "sensors"},
	{"sensors-door", "Door (closed)", "mdi:door", "sensors"},
	{"sensors-door-open", "Door (open)", "mdi:door-open", "sensors"},
	{"sensors-window-closed", "Window (closed)", "mdi:window-closed", "sensors"},
	{"sensors-window-open", "Window (open)", "mdi:window-open", "sensors"},
	{"sensors-garage", "Garage", "mdi:garage", "sensors"},
	{"sensors-water", "Water", "mdi:water", "sensors"},
	{"sensors-water-percent", "Humidity / Water %", "mdi:water-percent", "sensors"},
	{"sensors-water-pump", "Water Pump", "mdi:water-pump", "sensors"},
	{"sensors-fire", "Fire", "mdi:fire", "sensors"},
	{"sensors-smoke-detector", "Smoke Detector", "mdi:smoke-detector", "sensors"},
	{"sensors-gas-cylinder", "Gas", "mdi:gas-cylinder", "sensors"},
	{"sensors-fan", "Fan", "mdi:fan", "sensors"},
	{"sensors-air-conditioner", "Air Conditioner", "mdi:air-conditioner", "sensors"},
	{"sensors-radiator", "Radiator", "mdi:radiator", "sensors"},
	{"sensors-blinds", "Blinds", "mdi:blinds", "sensors"},
	{"sensors-power-plug", "Power Plug", "mdi:power-plug", "sensors"},
	{"sensors-leaf", "Leaf / Eco", "mdi:leaf", "sensors"},
	{"sensors-weather-sunny", "Sunny", "mdi:weather-sunny", "sensors"},
}

// seedIconData seeds the database with icon categories and generic category icons.
// App-specific icons are loaded from the embedded filesystem by ImportDashboardIcons.
//
// This is idempotent: each row is INSERT OR IGNORE'd by primary key (id), so re-running
// on an existing install will pick up newly-added bundled icons without touching the
// user's existing entries or duplicating anything. This is what lets us ship new
// bundled icons in patch releases without a migration step.
func seedIconData(db *sql.DB) error {
	// Begin transaction for seeding
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Seed categories
	for _, cat := range BuiltInIconCategories {
		// Other apps (new in 3.2, Task 154) is added under its own name even when one of your categories is
		// already called that: the page then shows the built-in one as "Other apps (built-in)", the way it
		// shows Brands and Symbols, so nothing stays stored that a rename of yours would make wrong.
		_, err := tx.Exec(
			"INSERT OR IGNORE INTO icon_categories (id, name, icon, order_num, is_preset) VALUES (?, ?, ?, ?, 1)",
			cat.ID, cat.Name, cat.Icon, cat.Order,
		)
		if err != nil {
			return fmt.Errorf("failed to insert category %s: %w", cat.ID, err)
		}
	}

	// Seed ONLY generic category icons (HOPS's picks: fallback icons for each category)
	icons := BuiltInIconPicks

	for _, icon := range icons {
		_, err := tx.Exec(
			"INSERT OR IGNORE INTO icons (id, name, icon, category_id, is_preset) VALUES (?, ?, ?, ?, 1)",
			icon.ID, icon.Name, icon.Icon, icon.Category,
		)
		if err != nil {
			return fmt.Errorf("failed to insert icon %s: %w", icon.ID, err)
		}
	}

	// The old Virtual Machine icon never existed in the mdi package (it rendered broken); rows
	// seeded before the fix are repointed. (Name built in two parts so icons:check, which scans
	// this file for icon references, does not flag the retired name.) Preset rows only, so a user's own choice is untouched.
	for _, table := range []string{"icons", "icon_categories"} {
		if _, err := tx.Exec("UPDATE " + table + " SET icon = 'mdi:monitor-multiple' WHERE icon = 'mdi:'||'virtual-server' AND is_preset = 1"); err != nil { // #nosec G202 -- only ? placeholder lists or a fixed/quote-escaped table name, never user input
			return fmt.Errorf("failed to repair preset icon in %s: %w", table, err)
		}
	}

	// Icon audit (2026-11-16): the Workflow icon used an MDI alias and the Uploads category used a
	// cloud glyph. Rows seeded earlier are repointed to the canonical names (preset rows only, so a
	// user's own choice is untouched). Old names are built in two parts so icons:check, which scans
	// this file, does not treat them as live references.
	for _, table := range []string{"icons", "icon_categories"} {
		for _, r := range [][2]string{{"work" + "flow", "sitemap"}, {"cloud-" + "upload-outline", "upload"}} {
			if _, err := tx.Exec("UPDATE " + table + " SET icon = 'mdi:" + r[1] + "' WHERE icon = 'mdi:" + r[0] + "' AND is_preset = 1"); err != nil { // #nosec G202 -- fixed literals only, never user input
				return fmt.Errorf("failed to repoint preset icon in %s: %w", table, err)
			}
		}
	}

	// 3.2 renamed the built-in "Found on your network" category to "Discovered". The seed above is
	// INSERT OR IGNORE, so an existing install keeps the old name: rename it here, only the built-in
	// row and only while it still has the old name, so a name changed any other way is left alone.
	// Category names are unique (any case: the API refuses a second one), so if one of your own
	// categories is already called Discovered, the built-in keeps its old name and a warning says why.
	res, err := tx.Exec(`UPDATE icon_categories SET name = ? WHERE id = ? AND is_preset = 1 AND name = ?
		AND NOT EXISTS (SELECT 1 FROM icon_categories WHERE id <> ? AND lower(name) = lower(?))`,
		FoundIconsCategoryName, FoundIconsCategoryID, foundIconsCategoryOldName, FoundIconsCategoryID, FoundIconsCategoryName)
	if err != nil {
		return fmt.Errorf("failed to rename the %s icon category: %w", FoundIconsCategoryID, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		var taken string
		if err := tx.QueryRow(`SELECT name FROM icon_categories WHERE id <> ? AND lower(name) = lower(?) LIMIT 1`,
			FoundIconsCategoryID, FoundIconsCategoryName).Scan(&taken); err == nil {
			var stillOld int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM icon_categories WHERE id = ? AND is_preset = 1 AND name = ?`,
				FoundIconsCategoryID, foundIconsCategoryOldName).Scan(&stillOld); err == nil && stillOld > 0 {
				slog.Warn("the built-in icon category keeps its old name: one of your own categories already has the new one",
					"component", "icons", "builtin", foundIconsCategoryOldName, "wanted", FoundIconsCategoryName, "taken_by", taken)
			}
		}
	}

	// Commit transaction
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit icon seed data: %w", err)
	}

	return nil
}
