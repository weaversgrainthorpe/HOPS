package hopstime

import (
	"regexp"
	"time"
)

// Moments in the database are whole numbers: milliseconds since 1970, UTC, from HOPS's own clock
// (the data rework, fundamental 6). Outside HOPS (to the browser, an export, a file) a moment is UTC
// text ending in Z, always with three fraction digits: "2026-11-25T04:20:57.123Z".

// MillisLayout is MillisText's layout.
const MillisLayout = "2006-01-02T15:04:05.000Z"

// NowMillis is "now" as the database stores it: milliseconds since 1970, UTC, from HOPS's clock.
// It is the one way a moment is made for the database; SQL never makes one (no DEFAULT, no 'now').
func NowMillis() int64 { return time.Now().UnixMilli() }

// MillisText is a stored moment as it leaves HOPS: UTC text ending in Z, to the millisecond.
func MillisText(ms int64) string { return time.UnixMilli(ms).UTC().Format(MillisLayout) }

// millisText is the text ParseMillisText takes: UTC, marked with a capital Z, with no fraction or
// one to three fraction digits (nothing finer than a millisecond, which the database can't keep).
var millisText = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,3})?Z$`)

// ParseMillisText reads a moment sent as UTC text ending in Z back into milliseconds; false when the
// text isn't one (no zone, an offset, a lower-case z, finer than a millisecond, or not a moment).
func ParseMillisText(s string) (int64, bool) {
	if !millisText.MatchString(s) {
		return 0, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0, false
	}
	return t.UnixMilli(), true
}

// oldFileStampLayout is the time a released HOPS (2.x to 3.1) wrote into a backup's file name.
const oldFileStampLayout = "2006-01-02_15-04-05"

// ParseOldLocalStamp reads the time a released HOPS (2.x to 3.1) wrote into a backup's file name
// ("2026-11-25_14-02-00"). That HOPS wrote the computer's own local time (the tenet 13 breach the data
// rework ends), so it is read in the computer's zone (ComputerZone), as milliseconds since 1970, UTC.
// False when the computer's zone isn't known or the text isn't such a time: the caller says so, never
// guessing a zone.
func ParseOldLocalStamp(s string) (int64, bool) {
	name, _ := ComputerZone()
	return ParseOldLocalStampIn(s, name)
}

// ParseOldLocalStampIn is ParseOldLocalStamp in the zone named zone (the one its caller decided on); false when
// zone is "" or not a zone.
func ParseOldLocalStampIn(s, zone string) (int64, bool) {
	name := zone
	if name == "" {
		return 0, false
	}
	loc, err := Load(name)
	if err != nil {
		return 0, false
	}
	t, err := time.ParseInLocation(oldFileStampLayout, s, loc)
	if err != nil {
		return 0, false
	}
	return t.UnixMilli(), true
}

// ParseFileStamp reads a time written into a file name by FileStamp ("2026-11-25_14-02-00Z", UTC), as
// milliseconds since 1970, UTC. False when the text isn't such a time.
func ParseFileStamp(s string) (int64, bool) {
	t, err := time.ParseInLocation(FileStampLayout, s, time.UTC)
	if err != nil {
		return 0, false
	}
	return t.UnixMilli(), true
}
