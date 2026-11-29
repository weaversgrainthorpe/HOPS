package hopstime

import "testing"

// A released backup's name carries the computer's local time: read in the computer's zone (summer time
// included), never guessed when the zone isn't known.
func TestParseOldLocalStamp(t *testing.T) {
	withEtc(t, nil, "")
	lookupTZ = func() (string, bool) { return "Europe/London", true }
	for s, want := range map[string]int64{
		"2026-07-01_12-00-00": 1782903600000, // 11:00Z, British summer time
		"2026-01-01_12-00-00": 1767268800000, // 12:00Z
	} {
		if got, ok := ParseOldLocalStamp(s); !ok || got != want {
			t.Errorf("%s: %d %v, want %d", s, got, ok, want)
		}
	}
	if _, ok := ParseOldLocalStamp("sometime"); ok {
		t.Error("not a time, read as one")
	}
	lookupTZ = nil
	if _, ok := ParseOldLocalStamp("2026-01-01_12-00-00"); ok {
		t.Error("read with no zone known")
	}
}
