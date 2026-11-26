package hopstime

import "testing"

// The real TZ variable (tzenv.go) fills the computer's zone in, and never overrides a saved zone.
func TestTZVariableIsRead(t *testing.T) {
	withEtc(t, nil, "/usr/share/zoneinfo/Europe/London")
	lookupTZ = readTZ // withEtc cleared it; this is the one tzenv.go installs
	t.Setenv("TZ", "America/Denver")
	if n, from := ComputerZone(); n != "America/Denver" || from != "the TZ variable" {
		t.Fatalf("ComputerZone = %q from %q", n, from)
	}
	if st := Apply("Europe/Paris"); st.Name != "Europe/Paris" || st.Computer != "America/Denver" {
		t.Fatalf("TZ must never override the saved zone: %+v", st)
	}
}
