package store

import (
	"path"
	"strings"
)

// What released HOPS wrote by itself (phase 2.2): the facts the upgrade needs about each release and
// that no code of today's HOPS still holds, copied once from each release's own text (git tags, named
// beside each table) and never changed: a release is what it was. Today's code never reads them for
// anything but the upgrade.
//
//   - releasedSettingDefaults: decision 6 ("Equal to old default = not chosen"): a stored value equal to
//     the default of the release that wrote it becomes "not chosen".
//   - releasedIconCategorySeeds, releasedIconSeeds: the built-in icon categories and the generic icons
//     each release seeded into its icons tables, so a built-in copy is kept only where the admin changed
//     it (design §5.2 step 3). Where releases seeded different words, every one is listed.

// releasedSettingDefaults are the defaults each released form seeded into app_settings, by key, in the
// text form app_settings holds. A 3.2 development build's are today's (settings.Definitions): decision 11.
var releasedSettingDefaults = map[OldForm]map[string]string{
	// git show v2.2.1:backend/internal/settings/settings.go, lines 82-169 (Definitions). HOPS 2.0.0 to 2.1.1
	// seeded auth.session_lifetime_hours as "24", 2.1.2 to 2.2.1 as "8760": a stored "24" stays chosen (the
	// shorter sign-in is the safe side; controller, 2026-11-29, NC2).
	OldHOPS2: {
		"server.port": "8080", "log.level": "info", "proxy.trusted_cidrs": "[]",
		"auth.login_rate_limit_per_min": "20", "auth.session_lifetime_hours": "8760",
		"editmode.idle_timeout_minutes": "15", "status.checks_enabled": "true",
		"status.check_interval_minutes": "5", "status.check_timeout_seconds": "10",
		"upload.max_bytes_import": "52428800", "upload.max_bytes_background": "52428800",
		"upload.max_bytes_icon":            "8388608",
		"http.read_header_timeout_seconds": "10", "http.read_timeout_seconds": "60",
		"http.write_timeout_seconds": "120", "http.idle_timeout_seconds": "120",
		"discovery.max_parallel_probes": "128", "discovery.per_host_timeout_seconds": "1",
	},
	// git show v3.1.0:backend/internal/settings/settings.go, lines 103-266 (Definitions); v3.0.1 lines
	// 102-256 are the same, without display.signed_out_buttons (new in 3.1).
	OldHOPS3: {
		"server.port": "8080", "log.level": "info", "proxy.trusted_cidrs": "[]",
		"auth.login_rate_limit_per_min": "20", "auth.session_lifetime_hours": "8760",
		"auth.session_idle_hours": "0", "editmode.idle_timeout_minutes": "15",
		"status.checks_enabled": "true", "status.check_interval_minutes": "5",
		"status.check_timeout_seconds": "10", "status.dead_after_hours": "168",
		"upload.max_bytes_import": "52428800", "upload.max_bytes_background": "26214400",
		"upload.max_bytes_icon": "2097152", "upload.max_bytes_backup": "524288000",
		"backup.keep_count": "10", "backup.keep_days": "0", "backup.max_count": "100",
		"http.read_header_timeout_seconds": "10", "http.read_timeout_seconds": "60",
		"http.write_timeout_seconds": "120", "http.idle_timeout_seconds": "120",
		"discovery.max_parallel_probes": "128", "discovery.per_host_timeout_seconds": "1",
		"discovery.max_scan_minutes": "30", "folders.animated_backgrounds": "true",
		"display.animations": "on", "display.signed_out_buttons": "true",
	},
}

// releasedSeed is what releases seeded for one built-in row: every name and icon some release gave it
// (and, for an icon, its category).
type releasedSeed struct {
	names, icons []string
	category     string
}

// releasedIconCategorySeeds: git show <tag>:backend/internal/database/icon_seeds.go (seedIconData's
// categories) for every tag from v2.0.0 to v3.1.0, and the 3.2 development builds' (uploads' icon,
// found, other-apps: database.BuiltInIconCategories, icon_seeds.go's repairs).
var releasedIconCategorySeeds = map[string]releasedSeed{
	// 3.2 development builds only.
	"found":          {names: []string{"Discovered", "Found on your network"}, icons: []string{"mdi:lan"}},
	"other-apps":     {names: []string{"Other apps"}, icons: []string{"mdi:apps"}},
	"containers":     {names: []string{"Containers"}, icons: []string{"mdi:docker"}},
	"media":          {names: []string{"Media & Streaming"}, icons: []string{"mdi:play-circle"}},
	"downloads":      {names: []string{"Downloads"}, icons: []string{"mdi:download"}},
	"monitoring":     {names: []string{"Monitoring"}, icons: []string{"mdi:chart-line"}},
	"storage":        {names: []string{"Storage & Cloud"}, icons: []string{"mdi:cloud"}},
	"networking":     {names: []string{"Networking"}, icons: []string{"mdi:network"}},
	"databases":      {names: []string{"Databases"}, icons: []string{"mdi:database"}},
	"development":    {names: []string{"Development"}, icons: []string{"mdi:code-tags"}},
	"communication":  {names: []string{"Communication"}, icons: []string{"mdi:forum"}},
	"automation":     {names: []string{"Automation"}, icons: []string{"mdi:home-automation"}},
	"os":             {names: []string{"Operating Systems"}, icons: []string{"mdi:desktop-tower"}},
	"security":       {names: []string{"Security"}, icons: []string{"mdi:shield-lock"}},
	"cloud":          {names: []string{"Cloud Providers"}, icons: []string{"mdi:cloud-outline"}},
	"hardware":       {names: []string{"Hardware"}, icons: []string{"mdi:chip"}},
	"virtualization": {names: []string{"Virtualization"}, icons: []string{"mdi:server"}},
	"audio":          {names: []string{"Audio"}, icons: []string{"mdi:waveform"}},
	"cameras":        {names: []string{"Cameras & Surveillance"}, icons: []string{"mdi:cctv"}},
	"sensors":        {names: []string{"Smart Home & Sensors"}, icons: []string{"mdi:home-thermometer"}},
	"uploads":        {names: []string{"Uploads"}, icons: []string{"mdi:cloud-upload-outline", "mdi:upload"}},
}

// releasedIconSeeds: the same files' generic icons (seedIconData's icons), v2.0.0 to v3.1.0, and the 3.2 development
// builds' repair of the Workflow icon.
var releasedIconSeeds = map[string]releasedSeed{
	"containers-generic":        {names: []string{"Container"}, icons: []string{"mdi:package-variant-closed"}, category: "containers"},
	"media-generic":             {names: []string{"Media"}, icons: []string{"mdi:filmstrip"}, category: "media"},
	"media-play":                {names: []string{"Media Player"}, icons: []string{"mdi:play-circle"}, category: "media"},
	"media-library":             {names: []string{"Media Library"}, icons: []string{"mdi:movie-open"}, category: "media"},
	"downloads-generic":         {names: []string{"Downloads"}, icons: []string{"mdi:download"}, category: "downloads"},
	"downloads-arrow":           {names: []string{"Download Arrow"}, icons: []string{"mdi:arrow-down-bold-circle"}, category: "downloads"},
	"monitoring-generic":        {names: []string{"Monitoring"}, icons: []string{"mdi:chart-line"}, category: "monitoring"},
	"monitoring-pulse":          {names: []string{"Pulse"}, icons: []string{"mdi:pulse"}, category: "monitoring"},
	"monitoring-gauge":          {names: []string{"Gauge"}, icons: []string{"mdi:gauge"}, category: "monitoring"},
	"monitoring-eye":            {names: []string{"Eye Monitor"}, icons: []string{"mdi:eye"}, category: "monitoring"},
	"storage-generic":           {names: []string{"Storage"}, icons: []string{"mdi:nas"}, category: "storage"},
	"storage-hdd":               {names: []string{"Hard Drive"}, icons: []string{"mdi:harddisk"}, category: "storage"},
	"storage-folder":            {names: []string{"Folder Network"}, icons: []string{"mdi:folder-network"}, category: "storage"},
	"storage-database":          {names: []string{"Database Storage"}, icons: []string{"mdi:database"}, category: "storage"},
	"networking-generic":        {names: []string{"Network"}, icons: []string{"mdi:network"}, category: "networking"},
	"networking-lan":            {names: []string{"LAN"}, icons: []string{"mdi:lan"}, category: "networking"},
	"networking-router":         {names: []string{"Router"}, icons: []string{"mdi:router"}, category: "networking"},
	"networking-ethernet":       {names: []string{"Ethernet"}, icons: []string{"mdi:ethernet"}, category: "networking"},
	"networking-wifi":           {names: []string{"WiFi"}, icons: []string{"mdi:wifi"}, category: "networking"},
	"networking-firewall":       {names: []string{"Firewall"}, icons: []string{"mdi:wall-fire"}, category: "networking"},
	"networking-switch":         {names: []string{"Network Switch"}, icons: []string{"mdi:switch"}, category: "networking"},
	"networking-vpn":            {names: []string{"VPN"}, icons: []string{"mdi:vpn"}, category: "networking"},
	"databases-generic":         {names: []string{"Database"}, icons: []string{"mdi:database"}, category: "databases"},
	"databases-server":          {names: []string{"Database Server"}, icons: []string{"mdi:database-cog"}, category: "databases"},
	"databases-sql":             {names: []string{"SQL"}, icons: []string{"mdi:database-search"}, category: "databases"},
	"databases-nosql":           {names: []string{"NoSQL"}, icons: []string{"mdi:database-marker"}, category: "databases"},
	"development-generic":       {names: []string{"Development"}, icons: []string{"mdi:code-tags"}, category: "development"},
	"development-code":          {names: []string{"Code"}, icons: []string{"mdi:code-braces"}, category: "development"},
	"development-terminal":      {names: []string{"Terminal"}, icons: []string{"mdi:console"}, category: "development"},
	"development-git":           {names: []string{"Git"}, icons: []string{"mdi:git"}, category: "development"},
	"development-api":           {names: []string{"API"}, icons: []string{"mdi:api"}, category: "development"},
	"communication-generic":     {names: []string{"Communication"}, icons: []string{"mdi:forum"}, category: "communication"},
	"communication-chat":        {names: []string{"Chat"}, icons: []string{"mdi:chat"}, category: "communication"},
	"communication-message":     {names: []string{"Message"}, icons: []string{"mdi:message"}, category: "communication"},
	"communication-email":       {names: []string{"Email"}, icons: []string{"mdi:email"}, category: "communication"},
	"communication-video":       {names: []string{"Video Call"}, icons: []string{"mdi:video"}, category: "communication"},
	"automation-generic":        {names: []string{"Automation"}, icons: []string{"mdi:home-automation"}, category: "automation"},
	"automation-robot":          {names: []string{"Robot"}, icons: []string{"mdi:robot"}, category: "automation"},
	"automation-workflow":       {names: []string{"Workflow"}, icons: []string{"mdi:sitemap", "mdi:workflow"}, category: "automation"},
	"automation-script":         {names: []string{"Script"}, icons: []string{"mdi:script-text"}, category: "automation"},
	"os-generic":                {names: []string{"Operating System"}, icons: []string{"mdi:desktop-tower"}, category: "os"},
	"os-linux":                  {names: []string{"Linux"}, icons: []string{"mdi:linux"}, category: "os"},
	"os-windows":                {names: []string{"Windows"}, icons: []string{"mdi:microsoft-windows"}, category: "os"},
	"os-apple":                  {names: []string{"Apple"}, icons: []string{"mdi:apple"}, category: "os"},
	"os-server":                 {names: []string{"Server OS"}, icons: []string{"mdi:server"}, category: "os"},
	"security-generic":          {names: []string{"Security"}, icons: []string{"mdi:shield-lock"}, category: "security"},
	"security-key":              {names: []string{"Key"}, icons: []string{"mdi:key"}, category: "security"},
	"security-password":         {names: []string{"Password"}, icons: []string{"mdi:form-textbox-password"}, category: "security"},
	"security-lock":             {names: []string{"Lock"}, icons: []string{"mdi:lock"}, category: "security"},
	"security-auth":             {names: []string{"Authentication"}, icons: []string{"mdi:account-key"}, category: "security"},
	"cloud-generic":             {names: []string{"Cloud"}, icons: []string{"mdi:cloud"}, category: "cloud"},
	"cloud-server":              {names: []string{"Cloud Server"}, icons: []string{"mdi:cloud-outline"}, category: "cloud"},
	"cloud-upload":              {names: []string{"Cloud Upload"}, icons: []string{"mdi:cloud-upload"}, category: "cloud"},
	"cloud-download":            {names: []string{"Cloud Download"}, icons: []string{"mdi:cloud-download"}, category: "cloud"},
	"cloud-sync":                {names: []string{"Cloud Sync"}, icons: []string{"mdi:cloud-sync"}, category: "cloud"},
	"hardware-generic":          {names: []string{"Hardware"}, icons: []string{"mdi:chip"}, category: "hardware"},
	"hardware-cpu":              {names: []string{"CPU"}, icons: []string{"mdi:cpu-64-bit"}, category: "hardware"},
	"hardware-memory":           {names: []string{"Memory"}, icons: []string{"mdi:memory"}, category: "hardware"},
	"hardware-ssd":              {names: []string{"SSD"}, icons: []string{"mdi:harddisk"}, category: "hardware"},
	"hardware-gpu":              {names: []string{"GPU"}, icons: []string{"mdi:expansion-card"}, category: "hardware"},
	"hardware-server":           {names: []string{"Server Hardware"}, icons: []string{"mdi:server"}, category: "hardware"},
	"virtualization-generic":    {names: []string{"Virtualization"}, icons: []string{"mdi:server-network"}, category: "virtualization"},
	"virtualization-vm":         {names: []string{"Virtual Machine"}, icons: []string{"mdi:monitor-multiple", "mdi:virtual-server"}, category: "virtualization"},
	"virtualization-hypervisor": {names: []string{"Hypervisor"}, icons: []string{"mdi:layers"}, category: "virtualization"},
	"virtualization-cluster":    {names: []string{"Cluster"}, icons: []string{"mdi:server-network-outline"}, category: "virtualization"},
	"audio-waveform":            {names: []string{"Soundwave"}, icons: []string{"mdi:waveform"}, category: "audio"},
	"audio-sine-wave":           {names: []string{"Sine Wave"}, icons: []string{"mdi:sine-wave"}, category: "audio"},
	"audio-ear":                 {names: []string{"Ear"}, icons: []string{"mdi:ear-hearing"}, category: "audio"},
	"audio-music":               {names: []string{"Music"}, icons: []string{"mdi:music"}, category: "audio"},
	"audio-music-note":          {names: []string{"Music Note"}, icons: []string{"mdi:music-note"}, category: "audio"},
	"audio-music-circle":        {names: []string{"Music Circle"}, icons: []string{"mdi:music-circle"}, category: "audio"},
	"audio-music-clef-treble":   {names: []string{"Treble Clef"}, icons: []string{"mdi:music-clef-treble"}, category: "audio"},
	"audio-album":               {names: []string{"Album"}, icons: []string{"mdi:album"}, category: "audio"},
	"audio-playlist":            {names: []string{"Playlist"}, icons: []string{"mdi:playlist-music"}, category: "audio"},
	"audio-podcast":             {names: []string{"Podcast"}, icons: []string{"mdi:podcast"}, category: "audio"},
	"audio-radio":               {names: []string{"Radio"}, icons: []string{"mdi:radio"}, category: "audio"},
	"audio-radio-tower":         {names: []string{"Radio Tower"}, icons: []string{"mdi:radio-tower"}, category: "audio"},
	"audio-speaker":             {names: []string{"Speaker"}, icons: []string{"mdi:speaker"}, category: "audio"},
	"audio-speaker-wireless":    {names: []string{"Wireless Speaker"}, icons: []string{"mdi:speaker-wireless"}, category: "audio"},
	"audio-speaker-multiple":    {names: []string{"Multi-Room Speakers"}, icons: []string{"mdi:speaker-multiple"}, category: "audio"},
	"audio-microphone":          {names: []string{"Microphone"}, icons: []string{"mdi:microphone"}, category: "audio"},
	"audio-microphone-variant":  {names: []string{"Microphone Variant"}, icons: []string{"mdi:microphone-variant"}, category: "audio"},
	"audio-headphones":          {names: []string{"Headphones"}, icons: []string{"mdi:headphones"}, category: "audio"},
	"audio-headset":             {names: []string{"Headset"}, icons: []string{"mdi:headset"}, category: "audio"},
	"audio-volume-high":         {names: []string{"Volume High"}, icons: []string{"mdi:volume-high"}, category: "audio"},
	"audio-volume-medium":       {names: []string{"Volume Medium"}, icons: []string{"mdi:volume-medium"}, category: "audio"},
	"audio-volume-low":          {names: []string{"Volume Low"}, icons: []string{"mdi:volume-low"}, category: "audio"},
	"audio-volume-mute":         {names: []string{"Volume Mute"}, icons: []string{"mdi:volume-mute"}, category: "audio"},
	"audio-equalizer":           {names: []string{"Equalizer"}, icons: []string{"mdi:equalizer"}, category: "audio"},
	"audio-surround-sound":      {names: []string{"Surround Sound"}, icons: []string{"mdi:surround-sound"}, category: "audio"},
	"audio-bluetooth":           {names: []string{"Bluetooth Audio"}, icons: []string{"mdi:bluetooth-audio"}, category: "audio"},
	"audio-cast":                {names: []string{"Cast Audio"}, icons: []string{"mdi:cast-audio"}, category: "audio"},
	"audio-cassette":            {names: []string{"Cassette"}, icons: []string{"mdi:cassette"}, category: "audio"},
	"audio-metronome":           {names: []string{"Metronome"}, icons: []string{"mdi:metronome"}, category: "audio"},
	"audio-record-player":       {names: []string{"Record Player"}, icons: []string{"mdi:record-player"}, category: "audio"},
	"cameras-cctv":              {names: []string{"CCTV Camera"}, icons: []string{"mdi:cctv"}, category: "cameras"},
	"cameras-cctv-off":          {names: []string{"CCTV Off"}, icons: []string{"mdi:cctv-off"}, category: "cameras"},
	"cameras-video":             {names: []string{"Video"}, icons: []string{"mdi:video"}, category: "cameras"},
	"cameras-video-outline":     {names: []string{"Video Outline"}, icons: []string{"mdi:video-outline"}, category: "cameras"},
	"cameras-video-wireless":    {names: []string{"Wireless Camera"}, icons: []string{"mdi:video-wireless"}, category: "cameras"},
	"cameras-camera":            {names: []string{"Camera"}, icons: []string{"mdi:camera"}, category: "cameras"},
	"cameras-camera-outline":    {names: []string{"Camera Outline"}, icons: []string{"mdi:camera-outline"}, category: "cameras"},
	"cameras-camera-iris":       {names: []string{"Camera Iris"}, icons: []string{"mdi:camera-iris"}, category: "cameras"},
	"cameras-camera-front":      {names: []string{"Front Camera"}, icons: []string{"mdi:camera-front"}, category: "cameras"},
	"cameras-camera-rear":       {names: []string{"Rear Camera"}, icons: []string{"mdi:camera-rear"}, category: "cameras"},
	"cameras-doorbell":          {names: []string{"Doorbell"}, icons: []string{"mdi:doorbell"}, category: "cameras"},
	"cameras-doorbell-video":    {names: []string{"Video Doorbell"}, icons: []string{"mdi:doorbell-video"}, category: "cameras"},
	"cameras-webcam":            {names: []string{"Webcam"}, icons: []string{"mdi:webcam"}, category: "cameras"},
	"cameras-motion-sensor":     {names: []string{"Motion Sensor"}, icons: []string{"mdi:motion-sensor"}, category: "cameras"},
	"cameras-eye":               {names: []string{"Eye / Watching"}, icons: []string{"mdi:eye"}, category: "cameras"},
	"cameras-eye-outline":       {names: []string{"Eye Outline"}, icons: []string{"mdi:eye-outline"}, category: "cameras"},
	"cameras-eye-circle":        {names: []string{"Eye Circle"}, icons: []string{"mdi:eye-circle"}, category: "cameras"},
	"cameras-monitor":           {names: []string{"Monitor"}, icons: []string{"mdi:monitor"}, category: "cameras"},
	"cameras-monitor-multiple":  {names: []string{"Multi-Monitor"}, icons: []string{"mdi:monitor-multiple"}, category: "cameras"},
	"cameras-monitor-eye":       {names: []string{"Monitor Eye"}, icons: []string{"mdi:monitor-eye"}, category: "cameras"},
	"cameras-account-eye":       {names: []string{"Watching Account"}, icons: []string{"mdi:account-eye"}, category: "cameras"},
	"cameras-shield-account":    {names: []string{"Shielded Account"}, icons: []string{"mdi:shield-account"}, category: "cameras"},
	"cameras-shield-search":     {names: []string{"Security Search"}, icons: []string{"mdi:shield-search"}, category: "cameras"},
	"cameras-record-rec":        {names: []string{"Recording"}, icons: []string{"mdi:record-rec"}, category: "cameras"},
	"cameras-video-vintage":     {names: []string{"Vintage Video"}, icons: []string{"mdi:video-vintage"}, category: "cameras"},
	"cameras-image":             {names: []string{"Image"}, icons: []string{"mdi:image"}, category: "cameras"},
	"cameras-image-multiple":    {names: []string{"Multiple Images"}, icons: []string{"mdi:image-multiple"}, category: "cameras"},
	"cameras-alarm-light":       {names: []string{"Alarm Light"}, icons: []string{"mdi:alarm-light"}, category: "cameras"},
	"cameras-radar":             {names: []string{"Radar"}, icons: []string{"mdi:radar"}, category: "cameras"},
	"cameras-magnify-scan":      {names: []string{"Scan"}, icons: []string{"mdi:magnify-scan"}, category: "cameras"},
	"sensors-thermometer":       {names: []string{"Thermometer"}, icons: []string{"mdi:thermometer"}, category: "sensors"},
	"sensors-thermostat":        {names: []string{"Thermostat"}, icons: []string{"mdi:thermostat"}, category: "sensors"},
	"sensors-thermostat-box":    {names: []string{"Thermostat Box"}, icons: []string{"mdi:thermostat-box"}, category: "sensors"},
	"sensors-home-thermometer":  {names: []string{"Home Thermometer"}, icons: []string{"mdi:home-thermometer"}, category: "sensors"},
	"sensors-lightbulb":         {names: []string{"Lightbulb"}, icons: []string{"mdi:lightbulb"}, category: "sensors"},
	"sensors-lightbulb-on":      {names: []string{"Light On"}, icons: []string{"mdi:lightbulb-on"}, category: "sensors"},
	"sensors-lightbulb-off":     {names: []string{"Light Off"}, icons: []string{"mdi:lightbulb-off"}, category: "sensors"},
	"sensors-light-switch":      {names: []string{"Light Switch"}, icons: []string{"mdi:light-switch"}, category: "sensors"},
	"sensors-toggle-switch":     {names: []string{"Toggle Switch"}, icons: []string{"mdi:toggle-switch"}, category: "sensors"},
	"sensors-ceiling-light":     {names: []string{"Ceiling Light"}, icons: []string{"mdi:ceiling-light"}, category: "sensors"},
	"sensors-lamp":              {names: []string{"Lamp"}, icons: []string{"mdi:lamp"}, category: "sensors"},
	"sensors-motion-sensor":     {names: []string{"Motion Sensor"}, icons: []string{"mdi:motion-sensor"}, category: "sensors"},
	"sensors-door":              {names: []string{"Door (closed)"}, icons: []string{"mdi:door"}, category: "sensors"},
	"sensors-door-open":         {names: []string{"Door (open)"}, icons: []string{"mdi:door-open"}, category: "sensors"},
	"sensors-window-closed":     {names: []string{"Window (closed)"}, icons: []string{"mdi:window-closed"}, category: "sensors"},
	"sensors-window-open":       {names: []string{"Window (open)"}, icons: []string{"mdi:window-open"}, category: "sensors"},
	"sensors-garage":            {names: []string{"Garage"}, icons: []string{"mdi:garage"}, category: "sensors"},
	"sensors-water":             {names: []string{"Water"}, icons: []string{"mdi:water"}, category: "sensors"},
	"sensors-water-percent":     {names: []string{"Humidity / Water %"}, icons: []string{"mdi:water-percent"}, category: "sensors"},
	"sensors-water-pump":        {names: []string{"Water Pump"}, icons: []string{"mdi:water-pump"}, category: "sensors"},
	"sensors-fire":              {names: []string{"Fire"}, icons: []string{"mdi:fire"}, category: "sensors"},
	"sensors-smoke-detector":    {names: []string{"Smoke Detector"}, icons: []string{"mdi:smoke-detector"}, category: "sensors"},
	"sensors-gas-cylinder":      {names: []string{"Gas"}, icons: []string{"mdi:gas-cylinder"}, category: "sensors"},
	"sensors-fan":               {names: []string{"Fan"}, icons: []string{"mdi:fan"}, category: "sensors"},
	"sensors-air-conditioner":   {names: []string{"Air Conditioner"}, icons: []string{"mdi:air-conditioner"}, category: "sensors"},
	"sensors-radiator":          {names: []string{"Radiator"}, icons: []string{"mdi:radiator"}, category: "sensors"},
	"sensors-blinds":            {names: []string{"Blinds"}, icons: []string{"mdi:blinds"}, category: "sensors"},
	"sensors-power-plug":        {names: []string{"Power Plug"}, icons: []string{"mdi:power-plug"}, category: "sensors"},
	"sensors-leaf":              {names: []string{"Leaf / Eco"}, icons: []string{"mdi:leaf"}, category: "sensors"},
	"sensors-weather-sunny":     {names: []string{"Sunny"}, icons: []string{"mdi:weather-sunny"}, category: "sensors"},
}

// The prefixes released HOPS put on the id (and file name) of a picture of yours to say how it came in
// (api/icons_found.go foundIconPrefix and addressIconPrefix, api/backgrounds_from_address.go
// addressBackgroundPrefix; the browser's tag, frontend/src/lib/icons/iconManage.ts iconSourceTag). An
// upload's id has no prefix of these ("upload-1", or random hex for a background).
const (
	oldFoundPrefix   = "found-"
	oldAddressPrefix = "addr-"
)

// oldPictureOrigin is how a picture of yours with old id came in, read exactly as today's tag reads it:
// found- = Discovery, addr- = From address, anything else = an upload.
func oldPictureOrigin(oldID string) string {
	switch {
	case strings.HasPrefix(oldID, oldFoundPrefix):
		return AddedByDiscovery
	case strings.HasPrefix(oldID, oldAddressPrefix):
		return AddedByAddress
	}
	return AddedByUpload
}

// originOf is how the picture at an old address came into list ("icons" or "backgrounds"): the one rule for every
// phase (batch-2 review, W1). A picture at another website came from an address; a picture kept inside the data
// was an upload; a picture of yours is read from its old id as today's tag reads it (oldPictureOrigin). A
// background never came by Discovery (it finds only icons), so a background on a found file is an upload.
func originOf(list, address string) string {
	lower := strings.ToLower(strings.TrimSpace(address))
	o := AddedByUpload
	switch {
	case isOutside(address):
		o = AddedByAddress
	case strings.HasPrefix(lower, "data:"):
	default:
		base := path.Base(strings.SplitN(strings.SplitN(address, "?", 2)[0], "#", 2)[0])
		o = oldPictureOrigin(strings.TrimSuffix(base, path.Ext(base)))
	}
	if list == "backgrounds" && !contains(BackgroundOrigins, o) {
		return AddedByUpload
	}
	return o
}
