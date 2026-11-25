package utcstamp

import (
	"testing"
	"time"
)

func TestStampsAreUTCWithAZ(t *testing.T) {
	at := time.Date(2026, 11, 25, 15, 20, 57, 0, time.FixedZone("AEDT", 11*3600))
	if got := Line(at); got != "2026-11-25T04:20:57Z" {
		t.Fatalf("Line = %q", got)
	}
	if got := Compact(at); got != "20261125T042057Z" {
		t.Fatalf("Compact = %q", got)
	}
}
