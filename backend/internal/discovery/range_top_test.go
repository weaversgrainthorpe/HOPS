package discovery

import (
	"testing"
	"time"
)

// TestExpandRange_TopOfTheAddressSpaceEnds is Task 5.A5b item 2 (pen test F2):
// a range ending at 255.255.255.255 used to wrap its counter and never end,
// growing memory until HOPS was stopped. Each case must end, quickly, with
// exactly the addresses asked for.
func TestExpandRange_TopOfTheAddressSpaceEnds(t *testing.T) {
	cases := []struct {
		in    string
		count int
		first string
		last  string
	}{
		{"255.255.255.0-255", 256, "255.255.255.0", "255.255.255.255"},
		{"255.255.255.255-255.255.255.255", 1, "255.255.255.255", "255.255.255.255"},
		{"255.255.255.255-255", 1, "255.255.255.255", "255.255.255.255"},
		{"255.255.254.200-255.255.255.255", 312, "255.255.254.200", "255.255.255.255"},
		{"255.255.0.0-255.255.255.255", 65536, "255.255.0.0", "255.255.255.255"},
		{"255.254.255.250-255.255.0.5", 12, "255.254.255.250", "255.255.0.5"},
	}
	for _, c := range cases {
		done := make(chan []string, 1)
		errc := make(chan error, 1)
		go func(in string) {
			out, err := expandRange(in)
			if err != nil {
				errc <- err
				return
			}
			done <- out
		}(c.in)
		select {
		case out := <-done:
			if len(out) != c.count || out[0] != c.first || out[len(out)-1] != c.last {
				t.Errorf("%s: got %d addresses %q..%q, want %d %q..%q", c.in, len(out), out[0], out[len(out)-1], c.count, c.first, c.last)
			}
		case err := <-errc:
			t.Errorf("%s: refused: %v", c.in, err)
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: the range never ended (the counter wrapped)", c.in)
		}
	}
	// The whole address space is over the limit, never an empty list (the
	// size check itself must not wrap to 0).
	if out, err := expandRange("0.0.0.0-255.255.255.255"); err == nil {
		t.Errorf("0.0.0.0-255.255.255.255: accepted with %d addresses, want refused as too large", len(out))
	}
	// The scan's own check ends too, and refuses these addresses in words
	// (240.0.0.0/4 and the broadcast address are never scanned).
	for _, in := range []string{"255.255.255.0-255", "255.255.255.255"} {
		if err := ValidateTargets(in); err == nil {
			t.Errorf("ValidateTargets(%q): accepted, want refused", in)
		} else {
			t.Logf("ValidateTargets(%q): %v", in, err)
		}
	}
	// A /16 at the very top ends too (the CIDR form counts by offset already).
	out, err := expandCIDR("255.255.0.0/16")
	if err != nil || len(out) != 65534 || out[len(out)-1] != "255.255.255.254" {
		t.Errorf("255.255.0.0/16: got %d addresses, err %v", len(out), err)
	}
}
