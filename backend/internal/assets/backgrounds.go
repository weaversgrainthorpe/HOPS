package assets

// The built-in backgrounds (written once, here; design §4.8, direction item 5c). The browser's copy,
// frontend/src/lib/generated/backgrounds.ts, is generated from these lists (backend/cmd/twinsgen),
// and the server's background categories start from BuiltInBackgroundCategories
// (api.defaultCategories).
//
// An entry's id never changes (and a saved place keeps the picture's address), but its name and
// category may: each name says what its picture shows (Task 58), and no two names are the same,
// ignoring case. The group comments below say where an entry started, not where it is now.

// BuiltInBackground is one built-in background: its picture is File in Presets, offered at
// /presets/<File> (PresetFile finds the stored picture).
type BuiltInBackground struct {
	ID       string
	Name     string
	Category string
	File     string
}

// BuiltInBackgroundCategory is one of the built-in background categories.
type BuiltInBackgroundCategory struct {
	ID   string
	Name string
	Icon string
}

// BuiltInBackgrounds are the built-in backgrounds, in the order the lists show them.
var BuiltInBackgrounds = []BuiltInBackground{
	// Network themed
	{ID: "network-1", Name: "Dark server racks", Category: "network", File: "network-grid.jpg"},
	{ID: "network-2", Name: "Patch panel cables", Category: "network", File: "data-center.jpg"},
	{ID: "network-3", Name: "City lights from orbit", Category: "space", File: "fiber-optics.jpg"},
	{ID: "network-4", Name: "Wi-Fi router", Category: "network", File: "network-cables.jpg"},
	{ID: "network-5", Name: "Blue mesh wave", Category: "tech", File: "switch-panel.jpg"},
	{ID: "network-6", Name: "Blue cables", Category: "network", File: "blue-cables.jpg"},
	{ID: "network-7", Name: "Wiring a circuit board", Category: "homelab", File: "abstract-network.jpg"},
	{ID: "network-8", Name: "Code on a monitor", Category: "apps", File: "tech-lines.jpg"},
	// Server / Infrastructure themed
	{ID: "server-1", Name: "Server room", Category: "servers", File: "server-room.jpg"},
	{ID: "server-2", Name: "Soldering at the bench", Category: "homelab", File: "data-center-aisle.jpg"},
	{ID: "server-3", Name: "Cloud infrastructure", Category: "servers", File: "cloud-infrastructure.jpg"},
	{ID: "server-4", Name: "Fiber optics", Category: "network", File: "rack-servers.jpg"},
	{ID: "server-5", Name: "Processor in its socket", Category: "tech", File: "server-hardware.jpg"},
	{ID: "server-6", Name: "Blue server lights", Category: "servers", File: "blue-server-lights.jpg"},
	{ID: "server-7", Name: "Modern data center", Category: "servers", File: "modern-data-center.jpg"},
	{ID: "server-8", Name: "Red circuit board", Category: "tech", File: "server-closeup.jpg"},
	// Docker / Containers
	{ID: "docker-1", Name: "Container terminal from above", Category: "docker", File: "container-ship.jpg"},
	{ID: "docker-2", Name: "Shipping containers", Category: "docker", File: "shipping-containers.jpg"},
	{ID: "docker-3", Name: "Container stack", Category: "docker", File: "container-stack.jpg"},
	{ID: "docker-4", Name: "Container ship", Category: "docker", File: "blue-containers.jpg"},
	{ID: "docker-5", Name: "Warehouse shelves", Category: "storage", File: "container-port.jpg"},
	{ID: "docker-6", Name: "Red containers", Category: "docker", File: "red-containers.jpg"},
	{ID: "docker-7", Name: "Container yard", Category: "docker", File: "container-yard.jpg"},
	{ID: "docker-8", Name: "Ship deck", Category: "docker", File: "ship-deck.jpg"},
	// Homelab
	{ID: "homelab-1", Name: "Home server rack", Category: "homelab", File: "home-server-rack.jpg"},
	{ID: "homelab-2", Name: "Raspberry Pi cluster", Category: "homelab", File: "raspberry-pi.jpg"},
	{ID: "homelab-3", Name: "Engineering workshop", Category: "homelab", File: "electronics-workbench.jpg"},
	{ID: "homelab-4", Name: "Tech desk setup", Category: "homelab", File: "tech-desk.jpg"},
	{ID: "homelab-5", Name: "PC hardware", Category: "homelab", File: "pc-hardware.jpg"},
	{ID: "homelab-6", Name: "LED gaming setup", Category: "homelab", File: "led-gaming.jpg"},
	{ID: "homelab-7", Name: "Network equipment", Category: "homelab", File: "network-equipment.jpg"},
	{ID: "homelab-8", Name: "Home office tech", Category: "homelab", File: "home-office.jpg"},
	// Smart home themed
	{ID: "smarthome-1", Name: "Modern smart home", Category: "smarthome", File: "modern-smart-home.jpg"},
	{ID: "smarthome-2", Name: "Bright kitchen", Category: "smarthome", File: "home-automation.jpg"},
	{ID: "smarthome-3", Name: "Connected living", Category: "smarthome", File: "connected-living.jpg"},
	{ID: "smarthome-4", Name: "Smart lock and phone", Category: "smarthome", File: "smart-lighting.jpg"},
	{ID: "smarthome-5", Name: "Modern interior", Category: "smarthome", File: "modern-interior.jpg"},
	{ID: "smarthome-6", Name: "Open-plan living room", Category: "smarthome", File: "cozy-home.jpg"},
	{ID: "smarthome-7", Name: "Smart device", Category: "smarthome", File: "smart-device.jpg"},
	{ID: "smarthome-8", Name: "Voice assistant", Category: "smarthome", File: "voice-assistant.jpg"},
	// Tech / Abstract themed
	{ID: "tech-1", Name: "Circuit board", Category: "tech", File: "circuit-board.jpg"},
	{ID: "tech-2", Name: "Digital matrix", Category: "tech", File: "digital-matrix.jpg"},
	{ID: "tech-3", Name: "Code background", Category: "tech", File: "code-background.jpg"},
	{ID: "tech-4", Name: "Glowing circuit drawing", Category: "tech", File: "green-circuit.jpg"},
	{ID: "tech-5", Name: "Digital code", Category: "tech", File: "digital-code.jpg"},
	{ID: "tech-6", Name: "Desk in the dark", Category: "homelab", File: "binary-code.jpg"},
	{ID: "tech-7", Name: "Motherboard", Category: "tech", File: "motherboard.jpg"},
	{ID: "tech-8", Name: "VR headset", Category: "multimedia", File: "tech-abstract.jpg"},
	// Space / Futuristic themed
	{ID: "space-1", Name: "Night sky over hills", Category: "space", File: "starfield.jpg"},
	{ID: "space-2", Name: "Bubble nebula", Category: "space", File: "galaxy.jpg"},
	{ID: "space-3", Name: "Milky Way core", Category: "space", File: "nebula.jpg"},
	{ID: "space-4", Name: "Solar eclipse", Category: "space", File: "milky-way.jpg"},
	{ID: "space-5", Name: "Andromeda galaxy", Category: "space", File: "purple-nebula.jpg"},
	{ID: "space-6", Name: "Earth from space", Category: "space", File: "earth-from-space.jpg"},
	{ID: "space-7", Name: "Milky Way in blue", Category: "space", File: "cosmic-clouds.jpg"},
	{ID: "space-8", Name: "Pink nebula", Category: "space", File: "deep-space.jpg"},
	// Minimal / Clean themed
	{ID: "minimal-1", Name: "Teal to navy", Category: "minimal", File: "dark-gradient.jpg"},
	{ID: "minimal-2", Name: "Pink to orange", Category: "minimal", File: "blue-abstract.jpg"},
	{ID: "minimal-3", Name: "Indigo to pink", Category: "minimal", File: "purple-waves.jpg"},
	{ID: "minimal-4", Name: "Pastel blend", Category: "minimal", File: "soft-gradient.jpg"},
	{ID: "minimal-5", Name: "Pink fluid paint", Category: "minimal", File: "pink-gradient.jpg"},
	{ID: "minimal-6", Name: "Cyan to violet", Category: "minimal", File: "teal-flow.jpg"},
	{ID: "minimal-7", Name: "Orange glow", Category: "minimal", File: "orange-glow.jpg"},
	{ID: "minimal-8", Name: "Amber to red", Category: "minimal", File: "smooth-blue.jpg"},
	// Applications / Services themed
	{ID: "apps-1", Name: "Cloud services", Category: "apps", File: "apps-cloud-services.jpg"},
	{ID: "apps-2", Name: "Mobile apps", Category: "apps", File: "apps-mobile.jpg"},
	{ID: "apps-3", Name: "Dashboard", Category: "apps", File: "apps-dashboard.jpg"},
	{ID: "apps-4", Name: "Coding", Category: "apps", File: "apps-coding.jpg"},
	{ID: "apps-5", Name: "API services", Category: "apps", File: "apps-api.jpg"},
	{ID: "apps-6", Name: "Microservices", Category: "apps", File: "apps-microservices.jpg"},
	{ID: "apps-7", Name: "Web code badge", Category: "apps", File: "apps-devops.jpg"},
	{ID: "apps-8", Name: "Terminal", Category: "apps", File: "apps-terminal.jpg"},
	// Multimedia themed
	{ID: "media-1", Name: "Vinyl records", Category: "multimedia", File: "media-vinyl.jpg"},
	{ID: "media-2", Name: "Speakers", Category: "multimedia", File: "media-speakers.jpg"},
	{ID: "media-3", Name: "Headphones", Category: "multimedia", File: "media-headphones.jpg"},
	{ID: "media-4", Name: "Cinema", Category: "multimedia", File: "media-cinema.jpg"},
	{ID: "media-5", Name: "Streaming", Category: "multimedia", File: "media-streaming.jpg"},
	{ID: "media-6", Name: "DJ mixer", Category: "multimedia", File: "media-audio-waves.jpg"},
	{ID: "media-7", Name: "Studio", Category: "multimedia", File: "media-studio.jpg"},
	{ID: "media-8", Name: "TV screen", Category: "multimedia", File: "media-tv.jpg"},
	// Weather themed
	{ID: "weather-1", Name: "Clouds", Category: "weather", File: "weather-clouds.jpg"},
	{ID: "weather-2", Name: "Storm", Category: "weather", File: "weather-storm.jpg"},
	{ID: "weather-3", Name: "Sunset", Category: "weather", File: "weather-sunset.jpg"},
	{ID: "weather-4", Name: "Rain", Category: "weather", File: "weather-rain.jpg"},
	{ID: "weather-5", Name: "Lightning", Category: "weather", File: "weather-lightning.jpg"},
	{ID: "weather-6", Name: "Snow", Category: "weather", File: "weather-snow.jpg"},
	{ID: "weather-7", Name: "Fog", Category: "weather", File: "weather-fog.jpg"},
	{ID: "weather-8", Name: "Aurora", Category: "weather", File: "weather-aurora.jpg"},
	// Storage themed
	{ID: "storage-1", Name: "Hard drives", Category: "storage", File: "storage-hard-drives.jpg"},
	{ID: "storage-2", Name: "RGB water-cooled PC", Category: "homelab", File: "storage-ssd.jpg"},
	{ID: "storage-3", Name: "Server rack", Category: "storage", File: "storage-server-rack.jpg"},
	{ID: "storage-4", Name: "Blue-lit motherboard", Category: "tech", File: "storage-data-center.jpg"},
	{ID: "storage-5", Name: "NAS", Category: "storage", File: "storage-nas.jpg"},
	{ID: "storage-6", Name: "Cloud storage", Category: "storage", File: "storage-cloud.jpg"},
	{ID: "storage-7", Name: "Storage cables", Category: "storage", File: "storage-cables.jpg"},
	{ID: "storage-8", Name: "Backup systems", Category: "storage", File: "storage-backup.jpg"},
}

// BuiltInBackgroundCategories are the built-in categories every built-in background is in, in the
// order the lists show them. (Uploads, where an upload goes, is the server's own: api.defaultCategories.)
var BuiltInBackgroundCategories = []BuiltInBackgroundCategory{
	{ID: "network", Name: "Network", Icon: "mdi:network"},
	{ID: "servers", Name: "Servers", Icon: "mdi:server"},
	{ID: "docker", Name: "Docker", Icon: "mdi:docker"},
	{ID: "homelab", Name: "Homelab", Icon: "mdi:raspberry-pi"},
	{ID: "smarthome", Name: "Smart home", Icon: "mdi:home-automation"},
	{ID: "apps", Name: "Applications", Icon: "mdi:application"},
	{ID: "multimedia", Name: "Multimedia", Icon: "mdi:multimedia"},
	{ID: "weather", Name: "Weather", Icon: "mdi:weather-partly-cloudy"},
	{ID: "storage", Name: "Storage", Icon: "mdi:harddisk"},
	{ID: "tech", Name: "Technology", Icon: "mdi:chip"},
	{ID: "space", Name: "Space", Icon: "mdi:space-station"},
	{ID: "minimal", Name: "Minimal", Icon: "mdi:palette-outline"},
}

// UploadsBackgroundCategory is the built-in category an uploaded background goes into. Today's
// backgrounds code still keeps its own copy (api.builtInBackgroundCategories, with backgrounds.json);
// a test in api checks the two agree until the data rework switches that code onto this one (its
// phase 3.4), when api's copy goes.
var UploadsBackgroundCategory = BuiltInBackgroundCategory{ID: "uploaded", Name: "Uploads", Icon: "mdi:upload"}
