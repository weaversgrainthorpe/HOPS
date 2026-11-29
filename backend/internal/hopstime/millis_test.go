package hopstime

import (
	"testing"
	"time"
)

// A moment in the database is a whole number of milliseconds since 1970, UTC (the data rework,
// fundamental 6); outside HOPS it is UTC text ending in Z.

func TestNowMillisIsHOPSClockInMilliseconds(t *testing.T) {
	before := time.Now().UnixMilli()
	got := NowMillis()
	after := time.Now().UnixMilli()
	if got < before || got > after {
		t.Fatalf("NowMillis() = %d, want between %d and %d", got, before, after)
	}
}

func TestMillisTextIsUTCEndingInZ(t *testing.T) {
	ms := moment.UnixMilli() + 123
	if got, want := MillisText(ms), "2026-11-25T04:20:57.123Z"; got != want {
		t.Errorf("MillisText(%d) = %q, want %q", ms, got, want)
	}
	// Whole seconds keep their three digits, so every text has one form.
	if got, want := MillisText(moment.UnixMilli()), "2026-11-25T04:20:57.000Z"; got != want {
		t.Errorf("MillisText(whole second) = %q, want %q", got, want)
	}
	// 1970 itself is a moment like any other (an unset moment is NULL in the database, never 0).
	if got, want := MillisText(0), "1970-01-01T00:00:00.000Z"; got != want {
		t.Errorf("MillisText(0) = %q, want %q", got, want)
	}
	// The HOPS time zone never reaches the text.
	saved := Current()
	defer Restore(saved)
	ApplyWith("America/New_York", "Australia/Sydney", "test")
	if got, want := MillisText(ms), "2026-11-25T04:20:57.123Z"; got != want {
		t.Errorf("MillisText in another HOPS zone = %q, want %q", got, want)
	}
}

func TestParseMillisTextRoundTrips(t *testing.T) {
	for _, ms := range []int64{0, 1, 999, moment.UnixMilli(), moment.UnixMilli() + 7, 253402300799999} {
		got, ok := ParseMillisText(MillisText(ms))
		if !ok || got != ms {
			t.Errorf("ParseMillisText(MillisText(%d)) = %d, %v; want %d, true", ms, got, ok, ms)
		}
	}
	for text, want := range map[string]int64{
		"2026-11-25T04:20:57Z":    moment.UnixMilli(),
		"2026-11-25T04:20:57.5Z":  moment.UnixMilli() + 500,
		"2026-11-25T04:20:57.12Z": moment.UnixMilli() + 120,
	} {
		if got, ok := ParseMillisText(text); !ok || got != want {
			t.Errorf("ParseMillisText(%q) = %d, %v; want %d, true", text, got, ok, want)
		}
	}
}

func TestParseMillisTextRefusesAnythingButUTCWithZ(t *testing.T) {
	for _, s := range []string{
		"",
		"2026-11-25T04:20:57",            // no zone: whose time?
		"2026-11-25 04:20:57",            // SQLite's unmarked form
		"2026-11-25T04:20:57+01:00",      // an offset, not UTC
		"2026-11-25T04:20:57+00:00",      // UTC, but not marked with a Z
		"2026-11-25T04:20:57z",           // a lower-case z
		"2026-11-25T04:20:57.1234Z",      // finer than a millisecond: the database can't keep it
		"2026-11-25T04:20:57.123456789Z", // likewise
		"1764044457123",                  // the number itself is not the text form
		"2026-11-25",                     // a date, not a moment
		" 2026-11-25T04:20:57.123Z",      // spaces are not trimmed away silently
	} {
		if got, ok := ParseMillisText(s); ok {
			t.Errorf("ParseMillisText(%q) = %d, true; want refused", s, got)
		}
	}
}

// A file name's time is read back as FileStamp wrote it, in UTC; anything else (no Z, a local time) is refused.
func TestParseFileStamp(t *testing.T) {
	at := time.Date(2026, 11, 29, 13, 4, 5, 0, time.UTC)
	if ms, ok := ParseFileStamp(FileStamp(at)); !ok || ms != at.UnixMilli() {
		t.Fatalf("%d %v", ms, ok)
	}
	for _, s := range []string{"2026-11-29_13-04-05", "2026-11-29T13:04:05Z", "", "2026-13-29_13-04-05Z"} {
		if _, ok := ParseFileStamp(s); ok {
			t.Errorf("%q read as a file stamp", s)
		}
	}
}
