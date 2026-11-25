// Package hopstime is HOPS's one time zone (TENETS.md tenet 13): the ONE place the Go code makes,
// stores, sends and words a moment.
//
//   - A moment is stored and sent as UTC, marked with a Z (RFC 3339): Stamp, SQLNow.
//   - A stored moment is read back in either form HOPS has written: the RFC 3339 one and SQLite's
//     older unmarked "2006-01-02 15:04:05", which is UTC (Parse, SentText).
//   - The HOPS time zone (Settings › Global settings › Time zone; filled in from the computer HOPS
//     runs on until the admin saves one) is used only when a moment is put into words for a person:
//     Clock, Words.
//   - A file name that carries a time carries UTC, with a Z (FileStamp).
//
// The server's own zone is never used: this package sets Go's local zone to UTC as the program
// starts, so a moment made anywhere in HOPS (time.Now) is a UTC one, and nothing formats a time in
// the server's zone by accident. The guard `one-time-zone` refuses the other ways.
package hopstime

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	// Every zone works on a computer with no zone database (a Pi Zero, a small container):
	// about 450 KB in the binary (tenet 2: one self-contained file).
	_ "time/tzdata"
)

func init() {
	// The server's zone is never used for anything (tenet 13): every moment HOPS makes is UTC.
	time.Local = time.UTC
}

// SQLNow is the one way SQL writes "now": UTC, RFC 3339 with a Z ("2026-11-25T04:20:57Z").
// SQLite's datetime('now') and CURRENT_TIMESTAMP write UTC with no marker, which a browser reads as
// its own local time; they are never used (the `one-time-zone` guard refuses them).
const SQLNow = "strftime('%Y-%m-%dT%H:%M:%SZ','now')"

// SQLNowDefault is SQLNow as a column's DEFAULT (an expression must be in brackets there).
const SQLNowDefault = "(" + SQLNow + ")"

// Now is the current moment, in UTC.
func Now() time.Time { return time.Now().UTC() }

// Stamp is a moment as HOPS stores and sends it: RFC 3339 in UTC, ending in Z. A zero moment is "".
func Stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// StampNano is Stamp to the nanosecond, for a moment kept to compare later ("2026-11-25T04:20:57.123456789Z";
// trailing zeros dropped, as RFC 3339 allows). A zero moment is "".
func StampNano(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// StampFixed is a moment for a column compared as text in SQL (expires_at > ?): UTC, always nine
// fraction digits, so text order is time order ("…57.500000000Z" > "…57.000000000Z"). RFC3339Nano drops
// trailing zeros, and "…57.5Z" would sort before "…57Z". A zero moment is "".
func StampFixed(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// StampMilli is Stamp to the millisecond, for log lines ("2026-11-25T04:20:57.123Z").
func StampMilli(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

// storedLayouts are the forms a stored moment may be in, newest first. The ones without a zone are
// SQLite's own (datetime('now'), CURRENT_TIMESTAMP), which are UTC.
var storedLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999 -0700 MST",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999",
}

// Parse reads a stored moment in any form HOPS has written; false when it isn't one. A form with no
// zone is SQLite's, which is UTC.
func Parse(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " m="); i > 0 { // a Go time's own text keeps its monotonic reading
		s = strings.TrimSpace(s[:i])
	}
	for _, layout := range storedLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// SentText is a stored moment as a page reads it: RFC 3339 in UTC, ending in Z, so no browser reads
// SQLite's unmarked form as its own local time. Text that isn't a moment is sent as it is (the page
// then says it can't read it: "an unknown time").
func SentText(s string) string {
	if t, ok := Parse(s); ok {
		return Stamp(t)
	}
	return s
}

// FileStamp is the time in a file name: UTC, marked with a Z, "2026-11-25_04-20-57Z".
func FileStamp(t time.Time) string { return t.UTC().Format(FileStampLayout) }

// CompactStamp is a time in a file name's suffix: UTC, marked with a Z, "20261125T042057Z".
func CompactStamp(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// FileStampLayout is FileStamp's layout (for reading a name back).
const FileStampLayout = "2006-01-02_15-04-05Z"

// ---------------------------------------------------------------------------------------------
// The HOPS time zone
// ---------------------------------------------------------------------------------------------

// State is the HOPS time zone in use and where it came from.
type State struct {
	// Name is the zone in use, e.g. "Europe/London"; "UTC" when nothing better could be read.
	Name string
	// Saved: the admin chose it in Settings › Global settings › Time zone.
	Saved bool
	// Computer is the zone of the computer HOPS runs on, "" when it can't be read.
	Computer string
	loc      *time.Location
	// applied: Apply has run (HOPS calls it as it starts, before it serves a page). Until then
	// nothing is known about the computer, so nothing is asked.
	applied bool
}

// UsesUTCByDefault: nothing was saved and the computer's zone is UTC or can't be read, so HOPS uses
// UTC without anyone having chosen it. The admin is asked to choose (the time-zone notice).
func (s State) UsesUTCByDefault() bool {
	return s.applied && !s.Saved && (s.Computer == "" || IsUTC(s.Computer))
}

var (
	mu      sync.RWMutex
	current = State{Name: "UTC", loc: time.UTC}
)

// Current is the HOPS time zone in use.
func Current() State {
	mu.RLock()
	defer mu.RUnlock()
	return current
}

// Restore puts back a state Current returned (a test that changed the zone puts it back after).
func Restore(st State) {
	mu.Lock()
	current = st
	mu.Unlock()
}

// Zone is the HOPS time zone's location, for putting a moment into words.
func Zone() *time.Location { return Current().loc }

// Apply sets the HOPS time zone from the saved setting ("" = nothing saved: the computer's zone) and
// returns what is now in use. A saved zone this HOPS doesn't know is never passed here: the settings
// load reports it (Adjustments: the admin sees a notice) and passes "" meanwhile; were one passed, it
// is logged and the computer's zone used.
func Apply(saved string) State {
	computer, from := ComputerZone()
	return ApplyWith(saved, computer, from)
}

// ApplyWith is Apply with the computer's zone already read (computer "" when it couldn't be; from
// says where it was read, for the log).
func ApplyWith(saved, computer, from string) State {
	st := State{Computer: computer, applied: true}
	if saved != "" {
		if loc, err := Load(saved); err == nil {
			st.Name, st.Saved, st.loc = saved, true, loc
		} else {
			slog.Warn("the saved time zone isn't one HOPS knows; using the computer's until one is chosen",
				"component", "settings", "saved", saved)
		}
	}
	if st.loc == nil {
		if loc, err := Load(computer); computer != "" && err == nil {
			st.Name, st.loc = computer, loc
		} else {
			st.Name, st.loc = "UTC", time.UTC
		}
	}
	switch {
	case st.Saved:
	case computer == "":
		slog.Warn("couldn't read the time zone of the computer HOPS runs on; using UTC until one is chosen in Settings › Global settings › Time zone",
			"component", "settings")
	default:
		slog.Info("time zone taken from the computer HOPS runs on", "component", "settings", "zone", computer, "from", from)
	}
	mu.Lock()
	current = st
	mu.Unlock()
	return st
}

// Load is time.LoadLocation for a zone NAME only: never "" or "Local" (which would be the server's own
// zone), never a path.
func Load(name string) (*time.Location, error) {
	if name == "" || name == "Local" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || strings.Contains(name, `\`) {
		return nil, errors.New("not a time zone name")
	}
	return time.LoadLocation(name)
}

// Valid reports whether name is a time zone HOPS can use.
func Valid(name string) bool {
	_, err := Load(name)
	return err == nil
}

// utcNames are the zone names that are UTC all year.
var utcNames = []string{"UTC", "Etc/UTC", "Etc/UCT", "UCT", "Etc/Universal", "Universal", "Etc/Zulu", "Zulu",
	"GMT", "Etc/GMT", "Etc/GMT0", "Etc/GMT+0", "Etc/GMT-0", "GMT0", "GMT+0", "GMT-0", "Etc/Greenwich", "Greenwich"}

// IsUTC reports whether a zone name is UTC all year (Europe/London isn't: it has summer time).
func IsUTC(name string) bool { return slices.Contains(utcNames, name) }

// Zones is every zone Settings › Global settings › Time zone offers, sorted.
func Zones() []string { return slices.Clone(zoneNames) }

// etcDir is where the computer's zone is read from (a variable so tests can use their own).
var etcDir = "/etc"

// lookupTZ reads the TZ variable: how Docker and systemd declare the zone of the computer (or
// container) HOPS runs on. It is deployment environment, never a setting: it only fills the zone in
// while nothing is saved, and never overrides a saved one (owner ruling, Task 170). Set in tzenv.go;
// nil means it isn't read. A variable so tests can give their own.
var lookupTZ func() (string, bool)

// windowsZone reads the zone Windows is set to, by its Windows name ("GMT Standard Time"). Set in
// zone_windows.go on Windows; nil elsewhere. A variable so tests can give their own.
var windowsZone func() (string, error)

// ComputerZone is the time zone of the computer HOPS runs on, and where it was read, in this order:
//   - the TZ variable (Docker, systemd), a zone name (":Europe/London" too) or a zone file's path;
//   - the zone file /etc/localtime links to (Linux, macOS);
//   - the name in /etc/timezone (Debian and Raspberry Pi OS, where /etc/localtime may be a copy);
//   - Windows' own zone, by its Windows name, through the CLDR mapping (windowsZones).
//
// A source that gives nothing HOPS knows (an empty TZ, a POSIX rule such as "AEST-10", a Windows zone
// with no mapping) is passed over for the next. "" when none gives a zone HOPS knows: HOPS then uses
// UTC and asks the admin to choose (the time-zone notice).
func ComputerZone() (name, from string) {
	if lookupTZ != nil {
		if tz, ok := lookupTZ(); ok {
			if n := zoneFromTZ(tz); n != "" {
				return n, "the TZ variable"
			}
		}
	}
	lt := filepath.Join(etcDir, "localtime")
	if target, err := os.Readlink(lt); err == nil {
		if n := zoneFromPath(target); n != "" && Valid(n) {
			return n, lt
		}
	}
	tzFile := filepath.Join(etcDir, "timezone")
	if b, err := os.ReadFile(tzFile); err == nil {
		line, _, _ := strings.Cut(string(b), "\n")
		if n := strings.TrimSpace(line); n != "" && Valid(n) {
			return n, tzFile
		}
	}
	if windowsZone != nil {
		win, err := windowsZone()
		if err != nil {
			slog.Warn("couldn't read Windows' time zone", "component", "settings", "error", err)
		} else if n := ZoneForWindows(win); n != "" {
			return n, "Windows (" + win + ")"
		} else {
			slog.Warn("Windows' time zone has no matching zone HOPS knows", "component", "settings", "windows_zone", win)
		}
	}
	return "", ""
}

// zoneFromTZ is the zone a TZ value names: "Europe/London", ":Europe/London" or a zone file's path
// ("/usr/share/zoneinfo/Europe/London"). "" when it names none HOPS knows (empty, or a POSIX rule).
func zoneFromTZ(tz string) string {
	tz = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tz), ":"))
	if tz == "" {
		return ""
	}
	if strings.HasPrefix(tz, "/") {
		if n := zoneFromPath(tz); n != "" && Valid(n) {
			return n
		}
		return ""
	}
	if Valid(tz) {
		return tz
	}
	return ""
}

// ZoneForWindows is the zone for a Windows time zone name ("GMT Standard Time" → "Europe/London"),
// from the CLDR mapping; "" when it has none HOPS knows.
func ZoneForWindows(win string) string {
	if n, ok := windowsZones[strings.TrimSpace(win)]; ok && Valid(n) {
		return n
	}
	return ""
}

// zoneFromPath is the zone name in a zone file's path: ".../zoneinfo/Europe/London" → "Europe/London"
// (the posix/ and right/ copies too). "" when the path isn't in a zone database.
func zoneFromPath(p string) string {
	p = filepath.ToSlash(p)
	i := strings.LastIndex(p, "zoneinfo/")
	if i < 0 {
		return ""
	}
	n := p[i+len("zoneinfo/"):]
	n = strings.TrimPrefix(strings.TrimPrefix(n, "posix/"), "right/")
	return n
}

// Clock is a moment's time of day in the HOPS time zone, "14:02": for a server message that names a
// moment (a notice's AtText, which the page replaces with the moment in the Date and time style).
func Clock(t time.Time) string { return t.In(Zone()).Format("15:04") }

// Words is a moment's date and time in the HOPS time zone, "25 Nov 2026 14:02:33 GMT": for a server
// message that names a moment with its date (the page replaces it the same way).
func Words(t time.Time) string { return t.In(Zone()).Format("2 Jan 2006 15:04:05 MST") }
