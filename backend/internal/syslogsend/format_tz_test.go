package syslogsend

import (
	"strings"
	"testing"
	"time"
)

// Task 170 (R4): a line's TIMESTAMP is UTC with milliseconds and a Z; a zero time is RFC 5424's NILVALUE
// "-", never an empty field that would break the line.
func TestLineTimestamp(t *testing.T) {
	at := time.Date(2026, 11, 25, 15, 20, 57, 123_000_000, time.FixedZone("AEDT", 11*3600))
	if got := string(Line(at, 6, "nas", 42, "hello", 0)); !strings.HasPrefix(got, "<30>1 2026-11-25T04:20:57.123Z nas hops 42 - - hello") {
		t.Fatalf("Line = %q", got)
	}
	if got := string(Line(time.Time{}, 6, "nas", 42, "hello", 0)); !strings.HasPrefix(got, "<30>1 - nas hops 42 - - hello") {
		t.Fatalf("Line with no time = %q", got)
	}
}
