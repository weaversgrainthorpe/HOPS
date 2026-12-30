// Package settings is the one list of HOPS's admin-configurable runtime
// settings — port, log level, trusted proxies, rate limits, upload caps,
// status-check interval and timeouts, session lifetime, and HTTP server
// timeouts: each setting's key, kind, default, range and words (Definitions),
// and the one check of a value (CheckValue). It touches no database: the
// store keeps the values (store.LiveSettings, the one settings row of hops.db),
// and the upgrade reads an older release's app_settings table by these
// definitions.
//
// Every setting is GUI-set (Settings): the LOG_LEVEL and HOPS_TRUSTED_PROXIES
// environment variables and the --port CLI flag were dropped in v1.6.0.
package settings

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// Definition describes a single setting's contract — its key, type, default,
// validation, and whether changes take effect immediately or only after a
// server restart. The Definitions slice below enumerates every setting HOPS
// exposes; adding a new setting is a matter of adding an entry and consuming
// it where appropriate.
type Definition struct {
	// Key is the dotted identifier the API and the page name the setting by (and an older release's
	// app_settings table kept it under).
	Key string

	// Type is a hint used by the API and frontend to render the right input.
	// One of: "int", "duration_seconds", "duration_minutes", "duration_hours",
	// "bytes", "log_level", "enum", "cidr_list", "bool", "host" (a server
	// name or address, may be empty), "pem" (pasted certificates, may be empty),
	// "domain" (a bare domain name such as example.com, stored lower-cased; may be empty), "host_list" (host
	// names, kept one row each: Other names for HOPS).
	Type string

	// Default is the value HOPS uses while the admin hasn't saved one.
	Default string

	// RestartRequired is true if a change only takes effect after a server
	// restart (e.g. server port, HTTP timeouts). False if the consumer reads
	// the value live or subscribes to changes.
	RestartRequired bool

	// Description is shown in the admin UI next to the setting.
	Description string

	// Min / Max bound integer settings inclusively. Zero means "unbounded".
	Min int
	Max int

	// ZeroOff marks a numeric setting where 0 means "off" (stored as 0, no other change): the admin UI
	// shows it as a tick box that turns it on, and the amount only when ticked. Set explicitly, never
	// inferred from Min, so a future setting where 0 is a real value is not silently shown as a tick box.
	ZeroOff bool

	// Enum restricts string settings to a fixed set (e.g. log levels).
	Enum []string
}

// The values of the "Animations" setting.
const (
	AnimationsOn     = "on"
	AnimationsOff    = "off"
	AnimationsAlways = "always"
)

// The values of the "Date and time style" setting (display.date_style): how
// every date and time in HOPS looks. The browser formats them
// (frontend/src/lib/utils/dateTime.ts), in the HOPS time zone (tenet 13).
const (
	DateStyleNamed   = "named"   // 18 Nov 2026, 14:02
	DateStyleNumeric = "numeric" // 18/11/2026 14:02
	DateStyleISO     = "iso"     // 2026-11-18 14:02
	DateStyleUS      = "us"      // Nov 18, 2026, 2:02 PM
)

// The values of the "Listen on" setting (server.listen).
const (
	ListenAll   = "all"   // every network connection
	ListenLocal = "local" // this computer only (127.0.0.1)
)

// ListenHost is the address HOPS binds for a "Listen on" choice: "" (every
// network connection) or 127.0.0.1 (this computer only).
func ListenHost(choice string) string {
	if choice == ListenLocal {
		return "127.0.0.1"
	}
	return ""
}

// MB is one megabyte as HOPS shows it (1,048,576 bytes).
const MB = 1 << 20

// Setting keys. Keep these in sync with the Definitions slice below.
const (
	KeyServerPort                   = "server.port"
	KeyServerListen                 = "server.listen"
	KeyLogLevel                     = "log.level"
	KeyProxyTrustedCIDRs            = "proxy.trusted_cidrs"
	KeyServerOtherNames             = "server.other_names"
	KeyAuthLoginRateLimitPerMin     = "auth.login_rate_limit_per_min"
	KeyAuthSessionLifetimeHours     = "auth.session_lifetime_hours"
	KeyAuthSessionIdleHours         = "auth.session_idle_hours"
	KeyEditModeIdleTimeoutMinutes   = "editmode.idle_timeout_minutes"
	KeyStatusChecksEnabled          = "status.checks_enabled"
	KeyStatusCheckIntervalMinutes   = "status.check_interval_minutes"
	KeyStatusCheckTimeoutSeconds    = "status.check_timeout_seconds"
	KeyStatusDeadAfterHours         = "status.dead_after_hours"
	KeyUploadMaxBytesImport         = "upload.max_bytes_import"
	KeyUploadMaxBytesBackground     = "upload.max_bytes_background"
	KeyUploadMaxBytesIcon           = "upload.max_bytes_icon"
	KeyUploadMaxBytesBackup         = "upload.max_bytes_backup"
	KeyHTTPReadHeaderTimeoutSeconds = "http.read_header_timeout_seconds"
	KeyHTTPReadTimeoutSeconds       = "http.read_timeout_seconds"
	KeyHTTPWriteTimeoutSeconds      = "http.write_timeout_seconds" // #nosec G101 -- settings key name, not a credential
	KeyHTTPIdleTimeoutSeconds       = "http.idle_timeout_seconds"
	KeyDiscoveryMaxParallelProbes   = "discovery.max_parallel_probes"
	KeyDiscoveryPerHostTimeoutSecs  = "discovery.per_host_timeout_seconds"
	KeyDiscoveryMaxScanMinutes      = "discovery.max_scan_minutes"
	KeyDiscoveryDomain              = "discovery.domain"
	KeyFoldersAnimatedBackgrounds   = "folders.animated_backgrounds"
	KeyDisplayAnimations            = "display.animations"
	KeyDisplaySignedOutButtons      = "display.signed_out_buttons"
	KeyDisplayStickyBars            = "display.sticky_bars"
	KeyDisplayDateStyle             = "display.date_style"
	KeyTimeZone                     = "time.zone"
	KeyBackupCount                  = "backup.count"
	KeySyslogEnabled                = "syslog.enabled"
	KeySyslogServer                 = "syslog.server"
	KeySyslogPort                   = "syslog.port"
	KeySyslogProtocol               = "syslog.protocol"
	KeySyslogMinLevel               = "syslog.min_level"
	KeySyslogCertificate            = "syslog.tls_certificate"
)

// Definitions is the authoritative list of every setting HOPS exposes. Each
// Description is the text the admin UI shows under the setting (its label is
// the UI's, frontend/src/lib/settings/globalGroups.ts).
var Definitions = []Definition{
	{
		Key: KeyServerPort, Type: "int", Default: "8080", RestartRequired: true,
		Description: "The number after the colon in your HOPS address (http://your-server:8080). After you change it and restart HOPS, " +
			"open HOPS at the new number and update your bookmarks. Pick a number that nothing else on this computer uses. " +
			"Numbers from 1024 to 65535 need no special permission (lower ones may), though Windows keeps some of them for itself. " +
			"HOPS checks the number is free before saving it. " +
			"If HOPS still can't use it when it starts, it goes back to the last port that worked and says so at the top of this page.",
		Min: 1, Max: 65535,
	},
	{
		Key: KeyServerListen, Type: "enum", Default: ListenAll, RestartRequired: true,
		Enum: []string{ListenAll, ListenLocal},
		Description: "Every network connection: any device that can reach this computer can open HOPS. " +
			"This computer only: only programs on this computer can reach HOPS. Choose it only when you already open HOPS through a " +
			"reverse proxy on this computer (not one in Docker), set to forward to http://127.0.0.1 and the port above.",
	},
	{
		Key: KeyLogLevel, Type: "log_level", Default: "info",
		Description: "What HOPS records in Settings › Logs. Normal suits everyday use. Choose Everything for a while when you're " +
			"tracking down a problem (it writes much more). Changes apply at once.",
		Enum: []string{"debug", "info", "warn", "error"},
	},
	{
		Key: KeyProxyTrustedCIDRs, Type: "cidr_list", Default: "", RestartRequired: true, // a list: none
		Description: "Only if you reach HOPS through a reverse proxy (Nginx Proxy Manager, Traefik, Caddy…): add the proxy's address, " +
			"e.g. 192.168.1.5/32 for one machine or 172.17.0.0/16 for a Docker network. HOPS then believes what the proxy says about " +
			"the real visitor's address and whether they used https. Without it, HOPS treats every visitor as the proxy itself. " +
			"Leave empty if you open HOPS directly.",
	},
	// Task 5.A5c (owner, 2026-12-20): HOPS answers only to names it knows (api.HostCheck). A list, read live: a
	// name added works at once, and one removed is turned away at once.
	{
		Key: KeyServerOtherNames, Type: "host_list", Default: "", // a list: none
		Description: "HOPS opens only by a name it knows, so a website you visit can't reach HOPS through your browser. " +
			"It always opens by an IP address (like 192.168.1.10), and by localhost, this computer's name and the name in the HOPS " +
			"address for helpers. Add any other name you open HOPS by, such as a reverse proxy's name: type the name alone, " +
			"like hops.example.lan, or *.example.lan for every name in that domain.",
	},
	{
		Key: KeyAuthLoginRateLimitPerMin, Type: "int", Default: "20",
		Description: "How many wrong passwords one device can try each minute; after that it must wait a minute. Slows down anyone " +
			"guessing your password. Signing in successfully doesn't count. If HOPS is behind a reverse proxy that isn't listed under " +
			"Trusted proxy addresses (below), every device reaches HOPS through the proxy, so they all share one allowance: add the proxy there.",
		Min: 1, Max: 1000,
	},
	{
		Key: KeyAuthSessionLifetimeHours, Type: "duration_hours", Default: "8760",
		Description: "The longest you stay signed in on a browser before HOPS asks for your password again, however much you use " +
			"it. Applies the next time you sign in; browsers already signed in keep the time they had. Sign out on a browser to " +
			"end it sooner.",
		Min: 1, Max: 24 * 365 * 5,
	},
	{
		Key: KeyAuthSessionIdleHours, Type: "duration_hours", Default: "0",
		Description: "Ticked: a browser that hasn't saved, deleted or started anything for this long is signed out sooner. Just " +
			"looking at pages, and status dots updating, don't count. Unticked: only Stay signed in for applies.",
		Min: 0, Max: 24 * 365, ZeroOff: true,
	},
	{
		Key: KeyEditModeIdleTimeoutMinutes, Type: "duration_minutes", Default: "15",
		Description: "If you're editing a dashboard and don't use the page (mouse, keyboard or touch) for this long, HOPS leaves edit " +
			"mode, so nothing gets changed by accident later. Unsaved changes are never thrown away: HOPS asks whether to save " +
			"them, discard them or keep editing. You stay signed in. Unticked: you stay in edit mode until you leave it. A " +
			"dashboard can choose differently in its settings.",
		Min: 0, Max: 60 * 24, ZeroOff: true,
	},
	{
		Key: KeyStatusChecksEnabled, Type: "bool", Default: "true",
		Description: "Off: HOPS checks nothing anywhere, whatever each dashboard, tab, folder or tile says. On: a tile is checked " +
			"when its own status check is on and its dashboard, tab and folders don't turn checks off.",
	},
	{
		Key: KeyStatusCheckIntervalMinutes, Type: "duration_minutes", Default: "5",
		Description: "How often HOPS checks each tile. A tile that keeps failing is checked less and less often, so a broken service " +
			"doesn't slow the rest, but HOPS never waits more than an hour between its checks (or this long, if it is longer); once a " +
			"check finds it working, it's back to normal. A dashboard can choose differently in its settings.",
		Min: 1, Max: 60 * 24,
	},
	{
		Key: KeyStatusCheckTimeoutSeconds, Type: "duration_seconds", Default: "10",
		Description: "How long a check waits for the service to answer before counting it as down. Raise it for slow devices. " +
			"A dashboard can choose differently in its settings. A tile can set its own wait when you edit it.",
		Min: 1, Max: 120,
	},
	{
		Key: KeyStatusDeadAfterHours, Type: "duration_hours", Default: "168",
		Description: "A tile whose checks have failed non-stop for longer than this is listed in Settings › Dashboards › Dead links, " +
			"so you can fix or remove it.",
		Min: 1, Max: 24 * 365,
	},
	// Upload limits: the largest file each upload accepts. Shown and
	// typed in MB in the admin UI. The ceilings are sized for the Pi Zero
	// tenet, because import reads the whole file into memory; the floor is
	// 1 MB. A stored value outside the bounds is never used quietly: the
	// store says so (store.Settings.Unusable). Pictures inside an
	// import or an uploaded backup are limited by the background and icon
	// ceilings (Max), not by these settings.
	{
		Key: KeyUploadMaxBytesImport, Type: "bytes", Default: strconv.Itoa(50 * MB),
		Description: "Files bigger than this are refused when you import dashboards (Settings › Dashboards › Import) or check a " +
			"file on Settings › Discovery › Sites from a file. HOPS reads the whole file into memory, so keep it modest on a small " +
			"machine. To move a whole HOPS, use a backup instead.",
		Min: 1 * MB, Max: 200 * MB,
	},
	{
		Key: KeyUploadMaxBytesBackground, Type: "bytes", Default: strconv.Itoa(25 * MB),
		Description: "Backgrounds bigger than this are refused when you upload one. Backgrounds inside an import or a backup " +
			"aren't limited by this: they may be up to 100 MB.",
		Min: 1 * MB, Max: 100 * MB,
	},
	{
		Key: KeyUploadMaxBytesIcon, Type: "bytes", Default: strconv.Itoa(2 * MB),
		Description: "Icon files bigger than this are refused when you upload one. Icons are shrunk to 128×128, so a few MB is plenty. " +
			"Icons inside an import or a backup aren't limited by this: they may be up to 10 MB.",
		Min: 1 * MB, Max: 10 * MB,
	},
	// An uploaded backup is streamed to a temp file, never held in memory,
	// so its limit can be far above the import's: HOPS's own backup with
	// its pictures is often over 50 MB. The ceiling stays inside a 32-bit
	// int (Pi Zero builds).
	{
		Key: KeyUploadMaxBytesBackup, Type: "bytes", Default: strconv.Itoa(500 * MB),
		Description: "The biggest backup file that Add a backup from a file (Settings › Backups) accepts. Backups with icons and " +
			"backgrounds are often over 50 MB. If one of yours is refused as too big, raise this.",
		Min: 1 * MB, Max: 1024 * MB,
	},
	// Backup retention: one number (Task 172; since Task 187, how many
	// backups that aren't pinned HOPS keeps). The bounds are 3.1's "Never
	// keep more than" range; the upgrade from 3.0/3.1 sets it from their
	// three settings (OldBackupNumber).
	{
		Key: KeyBackupCount, Type: "int", Default: "100",
		Description: "How many backups HOPS keeps, not counting pinned ones. Pin a backup on Settings › Backups to keep it until " +
			"you delete it. When there are more, HOPS deletes the oldest unpinned ones after each new backup and once a day, or " +
			"when you click Clean up now on Settings › Backups.",
		Min: 3, Max: 1000,
	},
	{
		Key: KeyHTTPReadHeaderTimeoutSeconds, Type: "duration_seconds", Default: "10", RestartRequired: true,
		Description: "How long HOPS waits for a browser or app to start sending before it gives up on the connection. " +
			"Protects HOPS from connections that open and then send nothing. You shouldn't need to change this.",
		Min: 1, Max: 3600,
	},
	{
		Key: KeyHTTPReadTimeoutSeconds, Type: "duration_seconds", Default: "60", RestartRequired: true,
		Description: "How long HOPS gives a browser to send one page's worth or one change. Backups, imports and the icons and backgrounds you upload aren't limited by " +
			"this: HOPS gives each the time its size needs (2 minutes, plus about a minute for every 4 MB). Protects HOPS from " +
			"connections that send very slowly. You shouldn't need to change this.",
		Min: 1, Max: 3600,
	},
	{
		Key: KeyHTTPWriteTimeoutSeconds, Type: "duration_seconds", Default: "120", RestartRequired: true,
		Description: "How long HOPS has to send one reply to a browser. Backup downloads and exports aren't limited by this: HOPS " +
			"gives each the time its size needs. You shouldn't need to change this.",
		Min: 1, Max: 3600,
	},
	{
		Key: KeyHTTPIdleTimeoutSeconds, Type: "duration_seconds", Default: "120", RestartRequired: true,
		Description: "How long HOPS keeps a browser's idle connection open, so the next page loads faster. " +
			"You shouldn't need to change this.",
		Min: 1, Max: 3600,
	},
	{
		Key: KeyDiscoveryMaxParallelProbes, Type: "int", Default: "128",
		Description: "How many devices a network scan talks to at the same time. Higher finishes sooner but works your network and " +
			"HOPS harder; lower it on a Pi Zero or if your router struggles. 64 to 256 suits most home networks. Applies to the next scan.",
		Min: 1, Max: 1024,
	},
	{
		Key: KeyDiscoveryPerHostTimeoutSecs, Type: "duration_seconds", Default: "1",
		Description: "How long a scan waits for each service on each device to answer. 1 second is plenty on a wired home network; " +
			"try 2 or 3 on Wi-Fi if things you know are running are missed. Higher makes scans slower, because the scan waits this " +
			"long for every device that doesn't answer.",
		Min: 1, Max: 60,
	},
	{
		Key: KeyDiscoveryMaxScanMinutes, Type: "int", Default: "30",
		Description: "A network scan, or a check of the sites in a file (Sites from a file), that runs this long stops, keeps " +
			"what it found, and is marked as stopped early. A typical home network (up to 254 devices) takes well under a " +
			"minute; a much larger range, or a file with many sites, can take far longer.",
		Min: 1, Max: 240,
	},
	// Your domain (Tasks 138, 140): the domain the last network scan was
	// started with, remembered so the next New scan form starts filled with
	// it (empty = none). It is typed on Settings › Discovery › New scan and
	// written when a scan starts; it is not shown in Global settings. A scan
	// never reads it: each scan keeps its own (scans.domain_links), and its
	// checks are in discovery's domainlinks.go. The description is the New
	// scan box's help text.
	{
		Key: KeyDiscoveryDomain, Type: "domain", Default: "",
		Description: "If your sites are also reachable by name through your own domain (for example via a reverse proxy), " +
			"type the domain here. A scan then tries https://<machine name>.<your domain>/ for each machine it can name, " +
			"and uses that link when it's the same app.",
	},
	{
		Key: KeyFoldersAnimatedBackgrounds, Type: "bool", Default: "true",
		Description: "Lets a folder's slideshow move from background to background. Untick to show only the first background " +
			"of each folder slideshow, which is kinder to slow devices. A dashboard can choose differently in its settings.",
	},
	// Movement in HOPS: the editor's drop and merge animations, the
	// script-run and helper spinners, the HOPS helpers page flourishes and
	// the glide to a settings group. Read live by the editor through each
	// dashboard's computed display block.
	{
		Key: KeyDisplayAnimations, Type: "enum", Default: AnimationsOn,
		Enum: []string{AnimationsOff, AnimationsOn, AnimationsAlways},
		Description: "Movement in HOPS: tiles flying into folders while you edit, spinners while a script runs, pages gliding to a " +
			"section. On: plays them unless your device asks for less motion. Always: plays them even then. Off: never. " +
			"They never slow down a change.",
	},
	// Read live by the navbar, through the top-level signedOutButtons of every
	// public config read. It only tidies the bar: the server's auth never reads it.
	{
		Key: KeyDisplaySignedOutButtons, Type: "bool", Default: "true",
		Description: "The pencil and gear in the top bar when nobody is signed in. Untick for a tidier bar on a shared screen: it " +
			"only hides them, it doesn't lock anything. To sign in while they're hidden, go to your HOPS address followed by " +
			"/settings (e.g. http://hops.example.lan:8080/settings) and bookmark it. The installed HOPS app always shows the gear, since it has no address bar.",
	},
	// Read live by every dashboard, through each dashboard's computed display
	// block (stickyBars), so a viewer with no session follows it too.
	{
		Key: KeyDisplayStickyBars, Type: "bool", Default: "true",
		Description: "On a short screen (a phone, or a short window) only the tabs stay; Recently used " +
			"scrolls away to leave room for your tiles.",
	},
	// Read live by every page, through the top-level dateStyle of every public
	// config read, so a viewer with no session follows it too.
	{
		Key: KeyDisplayDateStyle, Type: "enum", Default: DateStyleNamed,
		Enum:        []string{DateStyleNamed, DateStyleNumeric, DateStyleISO, DateStyleUS},
		Description: "How every date and time in HOPS looks, for everyone, in the HOPS time zone (Time zone, below).",
	},
	// The HOPS time zone (tenet 13): every date and time HOPS shows is in it, for every viewer. Stored
	// empty until the admin saves one; meanwhile HOPS uses the zone of the computer it runs on
	// (hopstime.Apply). Read live by every page, through the top-level timeZone of every public config
	// read, so a viewer with no session follows it too.
	{
		Key: KeyTimeZone, Type: "time_zone", Default: "",
		Description: "The time zone HOPS shows every date and time in, for everyone. Choose yours under this row: click it " +
			"on the map, or choose it in the drop-down where the window is too narrow for the map; then click Save.",
	},
	// Send logs to a syslog server (Task 128): off by default; HOPS sends only
	// to the server typed here (internal/syslogsend). Every change applies at
	// once (main subscribes to each key).
	{
		Key: KeySyslogEnabled, Type: "bool", Default: "false",
		Description: "On: HOPS also sends each log line to your own syslog server (Server, below), as well as keeping it in " +
			"Settings › Logs. Off: HOPS sends its log nowhere. HOPS hides the passwords and keys it recognises " +
			"before it sends a line, but one in an unusual place can slip through. Settings › Logs shows whether sending works. " +
			"Each line's time is sent in UTC, as syslog servers expect, not in the HOPS time zone.",
	},
	{
		Key: KeySyslogServer, Type: "host", Default: "",
		Description: "Your syslog server's name or address, e.g. 192.168.1.5 or syslog.example.lan (OPNsense or pfSense: the " +
			"firewall's own address). HOPS sends only to this server.",
	},
	{
		Key: KeySyslogPort, Type: "int", Default: "514",
		Description: "The port your syslog server listens on: usually 514 for UDP and TCP, 6514 for TLS.",
		Min:         1, Max: 65535,
	},
	{
		// The same values as syslogsend.ProtoUDP/TCP/TLS (TestSyslogSettings checks).
		Key: KeySyslogProtocol, Type: "enum", Default: "udp",
		Enum: []string{"udp", "tcp", "tls"},
		Description: "UDP is the usual choice, but it can't tell whether a line arrived: if the server is down, lines are lost " +
			"and HOPS can only say they may have been. TCP: HOPS notices when the server can't be reached, says so, and keeps up " +
			"to 1,000 lines until it can. When the server's computer is switched off or loses its network, HOPS can take many " +
			"minutes to notice, and the lines it sends until then may be lost. TLS: TCP, encrypted, and HOPS checks the server's " +
			"certificate. Whichever you choose, each line is also in HOPS's own log, whose newest lines are on Settings › Logs.",
	},
	{
		Key: KeySyslogMinLevel, Type: "enum", Default: "info",
		Enum: []string{"debug", "info", "warn", "error"},
		Description: "The least important lines to send. HOPS only sends lines it records (How much HOPS writes to its log, " +
			"under Server), so a lower choice here sends nothing more.",
	},
	{
		Key: KeySyslogCertificate, Type: "pem", Default: "",
		Description: "Only for TLS, when your server's certificate isn't signed by an authority this computer already trusts " +
			"(true of most homelab servers): paste the server's certificate below, from -----BEGIN CERTIFICATE----- to " +
			"-----END CERTIFICATE-----, click Add, then Save. Get it from the server's own settings (OPNsense: System › Trust › Certificates, export " +
			"the certificate), or on any computer run openssl s_client -connect your-server:6514 -showcerts and copy the first " +
			"certificate. If you paste the server's own certificate, HOPS trusts exactly that certificate, even if it names " +
			"something else or has expired; when the server gets a new certificate, add the new one the same way. Never paste a private key. " +
			"A certificate is public, so backups include it.",
	},
}

// defByKey indexes Definitions by key for fast lookup.
var defByKey = func() map[string]Definition {
	m := make(map[string]Definition, len(Definitions))
	for _, d := range Definitions {
		m[d.Key] = d
	}
	return m
}()

// --- validation ---

func validate(def Definition, value string) error {
	switch def.Type {
	case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
		v, err := strconv.Atoi(value)
		if err != nil || v < def.Min || (def.Max != 0 && v > def.Max) {
			return errors.New(rangeText(def))
		}
	case "bool":
		if value != "true" && value != "false" {
			return errors.New("Choose On or Off.")
		}
	case "log_level":
		if !containsString(def.Enum, strings.ToLower(value)) {
			return errors.New(chooseFromList)
		}
	case "enum":
		// Exact match: no trimming or case folding, so "grid " and "Grid" fail.
		if !containsString(def.Enum, value) {
			return errors.New(chooseFromList)
		}
	case "host":
		if err := syslogsend.CheckHost(value); err != nil {
			return err
		}
	case "pem":
		if _, err := syslogsend.ParseCerts(value); err != nil {
			return err
		}
	case "domain":
		if err := CheckDomain(value); err != nil {
			return err
		}
	case "time_zone":
		// Empty: nothing chosen, so HOPS uses the zone of the computer it runs on (its default).
		if value != "" && !hopstime.Valid(value) {
			return errors.New("HOPS doesn't know that time zone. Choose yours under the Time zone row: click it on the map, or choose it in the drop-down.")
		}
	case "cidr_list", "host_list":
		// A list is kept one row for each entry, and checked entry by entry by CheckList: never as one value.
		return errors.New("this setting is a list: each entry is checked on its own (CheckList), never the list as one value")
	default:
		// Said where the page points (Settings › Logs), with the setting and its kind (fix round 1, M3).
		slog.Error("settings: a setting has a kind HOPS doesn't know", "component", "settings", "key", def.Key, "type", def.Type)
		// Where to report it, as its sisters say it (review 3.6e-h J6; R29 7).
		return errors.New("HOPS can't save this setting. " + plainerr.FaultInHOPS + ": please report it in " + plainerr.ReportWhere +
			". " + plainerr.LogsHaveReason + ".")
	}
	return nil
}

// The shortest and longest a trusted proxy entry can be, in characters, as typed (the longest range
// written in full, ffff:ffff:ffff:ffff:ffff:ffff:255.255.255.255/128, is 49). The trusted_proxies
// table holds the same bounds.
const (
	ProxyRangeMinChars = 3
	ProxyRangeMaxChars = 49
)

// ProxyRange is the one rule for a trusted proxy entry, for the settings page, the upgrade and the
// running HOPS alike: an address with a range, within the bounds above. false: it isn't one.
func ProxyRange(cidr string) (netip.Prefix, bool) {
	if len(cidr) < ProxyRangeMinChars || len(cidr) > ProxyRangeMaxChars {
		return netip.Prefix{}, false
	}
	p, err := netip.ParsePrefix(cidr)
	return p, err == nil
}

// checkCIDRs is the check of a list of trusted proxy addresses: each a ProxyRange.
func checkCIDRs(list []string) error {
	for _, cidr := range list {
		if _, ok := ProxyRange(cidr); !ok {
			return fmt.Errorf("%q isn't an address with a range. Write it like 192.168.1.5/32 (one machine) or 172.17.0.0/16 (a network).", cidr)
		}
	}
	return nil
}

// chooseFromList is the refusal for a choice that isn't one of the setting's own.
const chooseFromList = "Choose one of the options in the list."

// rangeText is the refusal for a number outside a setting's range, in the
// unit its row is typed in: never the setting's key.
func rangeText(def Definition) string {
	lo, hi := def.Min, def.Max
	unit := ""
	switch def.Type {
	case "bytes":
		return "Use a size from " + counted.Text(lo>>20) + " MB to " + counted.Text(hi>>20) + " MB."
	case "duration_seconds":
		unit = " of seconds"
	case "duration_minutes":
		unit = " of minutes"
	case "duration_hours":
		unit = " of hours"
	}
	off := ""
	if def.ZeroOff && lo <= 0 {
		// 0 is "off" (its row's tick box), not an amount.
		lo, off = 1, " (or switch it off)"
	}
	// A count in the one number style (Ruling R30: "1 to 8,760"); a port is a number, not a count, so it has no comma.
	num := counted.Text
	if def.Key == KeyServerPort || def.Key == KeySyslogPort {
		num = strconv.Itoa
	}
	if hi == 0 {
		return fmt.Sprintf("Use a whole number%s of at least %s%s.", unit, num(lo), off)
	}
	return fmt.Sprintf("Use a whole number%s from %s to %s%s.", unit, num(lo), num(hi), off)
}

func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
