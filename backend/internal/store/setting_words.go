package store

import "github.com/weaversgrainthorpe/HOPS/internal/settings"

// The words for each setting and each choice: the ONE list. The Settings page's rows are named from it
// (generated into the browser's lib/generated/settings.ts by twinsgen), and so is the upgrade's listing
// (R4: a setting is named as its row is, never by its key).

var settingLabels = map[string]string{
	"server.port":                        "Port HOPS answers on",
	"server.listen":                      "Listen on",
	"log.level":                          "How much HOPS writes to its log",
	"http.read_header_timeout_seconds":   "Wait for a browser to start sending",
	"http.read_timeout_seconds":          "Longest time for a browser to send",
	"http.write_timeout_seconds":         "Longest time to send a reply",
	"http.idle_timeout_seconds":          "Keep an idle connection open for",
	"backup.count":                       "Number of backups kept",
	"auth.session_lifetime_hours":        "Stay signed in for",
	"auth.session_idle_hours":            "Sign out when unused for",
	"auth.login_rate_limit_per_min":      "Failed sign-ins allowed per minute",
	"proxy.trusted_cidrs":                "Trusted proxy addresses",
	"server.other_names":                 "Other names for HOPS",
	"upload.max_bytes_background":        "Largest background",
	"upload.max_bytes_icon":              "Largest icon",
	"upload.max_bytes_import":            "Largest import file",
	"upload.max_bytes_backup":            "Largest backup you can upload",
	"editmode.idle_timeout_minutes":      "Leave edit mode after",
	"display.animations":                 "Animations",
	"display.date_style":                 "Date and time style",
	"time.zone":                          "Time zone",
	"display.signed_out_buttons":         "Show the edit and Settings buttons to visitors",
	"display.sticky_bars":                "Keep the tabs and Recently used at the top while scrolling",
	"folders.animated_backgrounds":       "Moving folder backgrounds",
	"status.checks_enabled":              "Check whether tiles are up",
	"status.check_interval_minutes":      "Check every",
	"status.check_timeout_seconds":       "Wait for an answer for",
	"status.dead_after_hours":            "Treat a link as dead after",
	"discovery.max_parallel_probes":      "Devices scanned at once",
	"discovery.per_host_timeout_seconds": "Time per port",
	"discovery.max_scan_minutes":         "Longest scan",
	"discovery.domain":                   "Your domain", // Settings › Discovery › New scan's box
	"syslog.enabled":                     "Send logs",
	"syslog.server":                      "Server",
	"syslog.port":                        "Port",
	"syslog.protocol":                    "Protocol",
	"syslog.min_level":                   "Lowest level to send",
	"syslog.tls_certificate":             "Server certificate",
}

// settingChoiceWords: each choice of a setting with a list, by stored value. The date style's are
// examples on the page (worked out there); here they are described.
var settingChoiceWords = map[string]map[string]string{
	"display.animations": {"on": "On", "off": "Off", "always": "Always"},
	"log.level":          {"debug": "Everything", "info": "Normal", "warn": "Warnings and errors", "error": "Errors only"},
	"server.listen":      {"all": "Every network connection", "local": "This computer only"},
	"syslog.protocol":    {"udp": "UDP", "tcp": "TCP", "tls": "TLS (TCP with TLS)"},
	"syslog.min_level":   {"debug": "Everything", "info": "Normal and above", "warn": "Warnings and errors", "error": "Errors only"},
	"display.date_style": {"named": "18 Nov 2026, 14:02", "numeric": "18/11/2026 14:02", "iso": "2026-11-18 14:02", "us": "Nov 18, 2026, 2:02 PM"},
}

// SettingLabel is a setting's name as its row on Settings › Global settings has it; a key with no
// label (never one of HOPS's own) reads as its key.
func SettingLabel(key string) string {
	if l, ok := settingLabels[key]; ok {
		return l
	}
	return key
}

// PageSettingLabels is the label of every setting that has a row on Settings › Global settings (a
// setting with a column, or one of the three lists), by key. Syslog's old On/Off has none: its label is
// kept above only for the upgrade's listing. Nor has Your domain: it is typed on Settings › Discovery › New scan.
func PageSettingLabels() map[string]string {
	out := map[string]string{}
	for k, v := range settingLabels {
		if subscribable(k) && k != settings.KeyDiscoveryDomain {
			out[k] = v
		}
	}
	return out
}

// PageChoiceWords is the words of each choice of every setting with a list of choices, by key then
// stored value. The date style has none here: the page shows each as the time now in that style.
func PageChoiceWords() map[string]map[string]string {
	out := map[string]map[string]string{}
	for k, v := range settingChoiceWords {
		if k != settings.KeyDisplayDateStyle {
			out[k] = v
		}
	}
	return out
}
