package store

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The settings table (design §2.7): one row, one typed column per setting, built from the settings
// definitions (settings.Definitions: type, limits, choices), so each limit is written once. Empty
// means "the default of the running HOPS"; a value means the admin chose it.

// settingColumns is each setting's column. The design's names don't follow from the keys, so they
// are listed; a definition with neither a column here nor a place in settingsElsewhere stops the
// table being built, so a new setting can't be forgotten.
var settingColumns = map[string]string{
	settings.KeyServerPort:                   "server_port",
	settings.KeyServerListen:                 "server_listen",
	settings.KeyLogLevel:                     "log_level",
	settings.KeyAuthLoginRateLimitPerMin:     "login_rate_limit_per_min",
	settings.KeyAuthSessionLifetimeHours:     "session_lifetime_hours",
	settings.KeyAuthSessionIdleHours:         "session_idle_hours",
	settings.KeyEditModeIdleTimeoutMinutes:   "edit_idle_minutes",
	settings.KeyStatusChecksEnabled:          "status_checks_enabled",
	settings.KeyStatusCheckIntervalMinutes:   "status_interval_minutes",
	settings.KeyStatusCheckTimeoutSeconds:    "status_timeout_seconds",
	settings.KeyStatusDeadAfterHours:         "status_dead_after_hours",
	settings.KeyUploadMaxBytesImport:         "upload_max_import_bytes",
	settings.KeyUploadMaxBytesBackground:     "upload_max_background_bytes",
	settings.KeyUploadMaxBytesIcon:           "upload_max_icon_bytes",
	settings.KeyUploadMaxBytesBackup:         "upload_max_backup_bytes",
	settings.KeyBackupCount:                  "backup_count",
	settings.KeyHTTPReadHeaderTimeoutSeconds: "http_read_header_timeout_seconds",
	settings.KeyHTTPReadTimeoutSeconds:       "http_read_timeout_seconds",
	settings.KeyHTTPWriteTimeoutSeconds:      "http_write_timeout_seconds",
	settings.KeyHTTPIdleTimeoutSeconds:       "http_idle_timeout_seconds",
	settings.KeyDiscoveryMaxParallelProbes:   "discovery_max_parallel_probes",
	settings.KeyDiscoveryPerHostTimeoutSecs:  "discovery_per_host_timeout_seconds",
	settings.KeyDiscoveryMaxScanMinutes:      "discovery_max_scan_minutes",
	settings.KeyDiscoveryDomain:              "discovery_domain",
	settings.KeyFoldersAnimatedBackgrounds:   "animated_folder_backgrounds",
	settings.KeyDisplayAnimations:            "animations",
	settings.KeyDisplaySignedOutButtons:      "signed_out_buttons",
	settings.KeyDisplayStickyBars:            "sticky_bars",
	settings.KeyDisplayDateStyle:             "date_style",
	settings.KeyTimeZone:                     "time_zone",
	settings.KeySyslogServer:                 "syslog_server",
	settings.KeySyslogPort:                   "syslog_port",
	settings.KeySyslogProtocol:               "syslog_protocol",
	settings.KeySyslogMinLevel:               "syslog_min_level",
}

// settingsElsewhere are the settings with no column, and where each one is instead.
var settingsElsewhere = map[string]string{
	settings.KeyProxyTrustedCIDRs: "a list: one row each in trusted_proxies",
	settings.KeyServerOtherNames:  "a list: one row each in host_names",
	settings.KeySyslogCertificate: "a list: one row each in syslog_certificates",
	settings.KeySyslogEnabled:     "decision 4: syslog is On exactly when syslog_server is set",
}

// helpersAddress is the settings table's one column with no definition: the address the HOPS
// helpers page gives a helper to reach HOPS. It is set from that page, not from Settings › Global
// settings, so it has no entry in settings.Definitions (owner, 2026-11-28: its own column, explained).
var helpersAddress = notEmpty("helpers_address", "TEXT")

func definitionFor(key string) (settings.Definition, bool) {
	for _, d := range settings.Definitions {
		if d.Key == key {
			return d, true
		}
	}
	return settings.Definition{}, false
}

func missingDefinition(col, key string) error {
	return fmt.Errorf("column %s: there is no setting %s to take its type and limits from", col, key)
}

func settingsTable() (Table, error) { return settingsTableFrom(settings.Definitions) }

// settingsTableFrom builds the settings table from a list of definitions.
func settingsTableFrom(defs []settings.Definition) (Table, error) {
	cols := []Col{oneRow()}
	for _, d := range defs {
		name, ok := settingColumns[d.Key]
		if !ok {
			if settingsElsewhere[d.Key] != "" {
				continue
			}
			return Table{}, fmt.Errorf("setting %s has no column in the settings table and no other place: add it to settingColumns or settingsElsewhere", d.Key)
		}
		c, err := settingCol(name, d)
		if err != nil {
			return Table{}, err
		}
		cols = append(cols, c)
	}
	cols = append(cols, helpersAddress)
	return Table{Name: "settings", Cols: cols, Seed: []string{"INSERT INTO settings (id) VALUES (1)"}}, nil
}

// settingCol is one setting's column: its type and its rule from the definition. Every column
// allows empty (the default).
func settingCol(name string, d settings.Definition) (Col, error) {
	switch d.Type {
	case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
		if d.Min == 0 && d.Max == 0 {
			return Col{}, fmt.Errorf("setting %s is a number with no limits, so its column %s would have no rule", d.Key, name)
		}
		return between(name, "INTEGER", float64(d.Min), float64(d.Max)), nil
	case "bool":
		return yesNo(name, "INTEGER"), nil
	case "enum", "log_level":
		if len(d.Enum) == 0 {
			return Col{}, fmt.Errorf("setting %s is a choice with no list, so its column %s would have no rule", d.Key, name)
		}
		return choice(name, "TEXT", d.Enum), nil
	case "host", "domain", "time_zone":
		return notEmpty(name, "TEXT"), nil
	}
	return Col{}, fmt.Errorf("setting %s is of type %q, which the settings table can't hold as a column", d.Key, d.Type)
}
