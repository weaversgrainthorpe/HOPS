package store

import (
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// The Settings page's wire (phase 3.5): what GET /api/settings answers and what a save sends. The
// browser's types are generated from these (twinsgen), and it sends and receives them as they are.

// SettingRow is one setting on Settings › Global settings.
type SettingRow struct {
	Key string `json:"key"`
	// Type says which control the row has: "int", "duration_seconds", "duration_minutes",
	// "duration_hours", "bytes", "log_level", "enum", "bool", "host", "time_zone", "domain" (Discovery's Your
	// domain, which has no row there), or one of the three lists, "cidr_list" (trusted proxies), "host_list" (Other
	// names for HOPS) and "pem" (syslog certificates).
	Type string `json:"type"`
	// Value is the value in effect, as text: what the admin chose, else the default ("" for a list:
	// its entries are in List).
	Value string `json:"value"`
	// Chosen: a value is saved (even one equal to the default). Not chosen, the row says
	// "Default (N)" and a later HOPS's better default reaches it. For a list: it has entries.
	Chosen bool `json:"chosen"`
	// Default is the running HOPS's default, as text ("" for a list: none).
	Default         string   `json:"default"`
	RestartRequired bool     `json:"restartRequired"`
	Description     string   `json:"description"`
	Min             int      `json:"min,omitempty"`
	Max             int      `json:"max,omitempty"`
	Enum            []string `json:"enum,omitempty"`
	// ZeroOff: 0 means off; the row shows a tick box, then the amount.
	ZeroOff bool `json:"zeroOff,omitempty"`
	// List is a list setting's entries, in order (absent: none).
	List []SettingListEntry `json:"list,omitempty"`
	// Unusable says, in plain words, why the saved value can't be used (the default is used until
	// the setting is saved again); absent when it can.
	Unusable string `json:"unusable,omitempty"`
	// InUse (a setting that applies after a restart): the value the running HOPS uses, read when it
	// started (for the trusted proxies list: its addresses, with ", " between them; "" for none).
	// PendingRestart: what is saved differs from it.
	InUse          *string `json:"inUse,omitempty"`
	PendingRestart bool    `json:"pendingRestart,omitempty"`
	// The time zone (tenet 13). Zones: every zone it may be set to. Value is the zone in use and
	// Default the computer's (UTC when it can't be read). FromComputer: nothing is saved, so the
	// zone in use was taken from the computer; ComputerUnread: the computer's zone couldn't be read;
	// ConfirmZone: HOPS uses UTC without anyone having chosen it, so the admin is asked to choose.
	Zones          []string `json:"zones,omitempty"`
	FromComputer   bool     `json:"fromComputer,omitempty"`
	ComputerUnread bool     `json:"computerUnread,omitempty"`
	ConfirmZone    bool     `json:"confirmZone,omitempty"`
	// Other names for HOPS (Task 5.A5c). OwnNames: the names HOPS always answers to besides its addresses and
	// localhost (this computer's own names, the host of the HOPS address for helpers); OwnNamesUnread: this
	// computer's name couldn't be read. TurnedAway: the names HOPS turned away lately that it still doesn't
	// know, newest first (at most 20, in memory only, so a restart starts it again).
	OwnNames       []string         `json:"ownNames,omitempty"`
	OwnNamesUnread bool             `json:"ownNamesUnread,omitempty"`
	TurnedAway     []TurnedAwayName `json:"turnedAway,omitempty"`
}

// TurnedAwayName is one name HOPS turned away lately: the name, and the last time (UTC with a Z).
type TurnedAwayName struct {
	Name   string `json:"name"`
	LastAt string `json:"lastAt"`
}

// SettingListEntry is one entry of a list setting.
type SettingListEntry struct {
	// Value is the entry as saved: a trusted proxy's address with its range, a name, or one certificate (PEM).
	Value string `json:"value"`
	// Name (a certificate): who it was issued to. ExpiresAt: its last day, UTC with a Z.
	Name      string `json:"name,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

// ListenFallback says which address HOPS wanted at start, which it uses, and why.
type ListenFallback struct {
	WantedPort   int    `json:"wantedPort"`
	WantedListen string `json:"wantedListen"`
	UsingPort    int    `json:"usingPort"`
	UsingListen  string `json:"usingListen"`
	Reason       string `json:"reason"`
}

// RestartRuntime is how this HOPS runs, for the pages that tell the admin how to restart it by hand
// (Settings › Global settings and Settings › Backups send this one shape).
type RestartRuntime struct {
	// Container: HOPS runs in a Docker or Podman container.
	Container bool `json:"container"`
	// Os is the server's operating system ("linux", "windows", "darwin").
	Os string `json:"os"`
	// SystemdUnit is the systemd service HOPS runs as (absent when it isn't one); SystemdUser: a
	// per-user service.
	SystemdUnit string `json:"systemdUnit,omitempty"`
	SystemdUser bool   `json:"systemdUser,omitempty"`
}

// SettingsRuntime is what the running HOPS actually uses, beside the settings.
type SettingsRuntime struct {
	RestartRuntime
	// Port and Listen are what HOPS listens on now.
	Port   int    `json:"port"`
	Listen string `json:"listen"`
	// HostOverride: HOPS was started with --host, which decides where it listens.
	HostOverride string `json:"hostOverride,omitempty"`
	// PortMapped: HOPS runs in a container on the container's own network, so the container's port mapping decides
	// its port and who can reach it. On the host's own network (network_mode: host) there is no mapping.
	PortMapped bool `json:"portMapped"`
	// Fallback: the saved address couldn't be used at start (FallbackText says it in plain words).
	Fallback     *ListenFallback `json:"fallback,omitempty"`
	FallbackText string          `json:"fallbackText,omitempty"`
}

// SettingsAnswer is GET /api/settings.
type SettingsAnswer struct {
	Settings []SettingRow    `json:"settings"`
	Runtime  SettingsRuntime `json:"runtime"`
	// SyslogOn: HOPS sends its log to a syslog server (a server is saved; decision 4).
	SyslogOn bool `json:"syslogOn"`
}

// SettingSave is PUT /api/settings/{key}: Value for a setting with one value, List for a list
// setting (every entry; an empty list is none).
type SettingSave struct {
	Value *string  `json:"value,omitempty"`
	List  []string `json:"list,omitempty"`
}

// SettingSaved answers a save or a Reset that was stored.
type SettingSaved struct {
	Success bool `json:"success"`
	// Warning: stored, but HOPS couldn't start using it at once; what to do, in plain words.
	Warning string `json:"warning,omitempty"`
}

// Rows is the settings as the Settings page lists them, in the definitions' order: every setting
// with a column and the three lists. (Syslog's old On/Off has no row: it is On exactly when a server
// is saved.) The restart and time zone facts are the running server's to add.
func (f FreshSettings) Rows() []SettingRow {
	out := make([]SettingRow, 0, len(settings.Definitions))
	for _, d := range settings.Definitions {
		row := SettingRow{Key: d.Key, Type: d.Type, RestartRequired: d.RestartRequired, Description: d.Description,
			Min: d.Min, Max: d.Max, Enum: d.Enum, ZeroOff: d.ZeroOff}
		switch d.Key {
		case settings.KeyProxyTrustedCIDRs:
			for _, c := range f.TrustedProxies {
				row.List = append(row.List, SettingListEntry{Value: c})
			}
			row.Chosen = len(row.List) > 0
		case settings.KeyServerOtherNames:
			for _, n := range f.HostNames {
				row.List = append(row.List, SettingListEntry{Value: n})
			}
			row.Chosen = len(row.List) > 0
		case settings.KeySyslogCertificate:
			for _, p := range f.SyslogCertificates {
				row.List = append(row.List, certificateEntry(p))
			}
			row.Chosen = len(row.List) > 0
		default:
			v, ok := f.Settings.Get(d.Key)
			if !ok {
				continue // no column and not a list: syslog's old On/Off
			}
			row.Value, row.Default, row.Chosen, row.Unusable = v.Value, v.Default, v.Chosen, v.Unusable
		}
		out = append(out, row)
	}
	return out
}

// certificateEntry names a saved certificate: who it was issued to and its last day. One HOPS can't
// read (not written by HOPS) is still listed, by what it is, so it can be removed.
func certificateEntry(pemText string) SettingListEntry {
	e := SettingListEntry{Value: pemText}
	certs, err := syslogsend.ParseCerts(pemText)
	if err != nil || len(certs) != 1 {
		e.Name = "A certificate HOPS can't read"
		return e
	}
	c := certs[0]
	switch {
	case c.Subject.CommonName != "":
		e.Name = c.Subject.CommonName
	case len(c.DNSNames) > 0:
		e.Name = c.DNSNames[0]
	case len(c.Subject.Organization) > 0:
		e.Name = c.Subject.Organization[0]
	default:
		e.Name = "A certificate with no name"
	}
	e.ExpiresAt = hopstime.Stamp(c.NotAfter)
	return e
}
