package settings

import (
	"strings"
	"testing"
)

// CheckValue is the one check of a value, shared by today's Set and the rework's settings row
// (store.SetSetting): the same normalised value and the same plain refusal as Set gives.
func TestCheckValueIsSetsCheck(t *testing.T) {
	cases := []struct {
		key, value, want, refusal string
	}{
		{KeyServerPort, "8123", "8123", ""},
		{KeyServerPort, "abc", "", "Use a whole number from 1 to 65535."},
		{KeyServerPort, "70000", "", "Use a whole number from 1 to 65535."},
		{KeyUploadMaxBytesIcon, "1", "", "Use a size from 1 MB to 10 MB."},
		// Ruling R30 (owner, 2026-12-09): 1,000 or more has its comma; a port is a number, not a count, so it has none.
		{KeyUploadMaxBytesBackup, "1", "", "Use a size from 1 MB to 1,024 MB."},
		{KeyBackupCount, "2", "", "Use a whole number from 3 to 1,000."},
		{KeyStatusChecksEnabled, "maybe", "", "Choose On or Off."},
		{KeyServerListen, "Local", "", chooseFromList},
		{KeyDiscoveryDomain, " Example.COM. ", "example.com", ""},
		{KeyDiscoveryDomain, "https://example.com", "", "Type only the domain"},
		{KeySyslogServer, "192.0.2.5", "192.0.2.5", ""},
		{KeySyslogServer, "http://192.0.2.5", "", "Type only the server's name or address"},
		{KeyTimeZone, "Europe/London", "Europe/London", ""},
		{KeyTimeZone, "Nowhere/Atlantis", "", "HOPS doesn't know that time zone."},
	}
	s := newTestService(t)
	for _, c := range cases {
		got, err := CheckValue(c.key, c.value)
		setErr := s.Validate(c.key, c.value)
		if c.refusal == "" {
			if err != nil || got != c.want {
				t.Errorf("CheckValue(%s, %q) = %q, %v; want %q", c.key, c.value, got, err, c.want)
			}
			if setErr != nil {
				t.Errorf("Set's check refuses %s %q (%v) but CheckValue takes it", c.key, c.value, setErr)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.refusal) {
			t.Errorf("CheckValue(%s, %q) = %q, %v; want the refusal %q", c.key, c.value, got, err, c.refusal)
			continue
		}
		if setErr == nil || setErr.Error() != err.Error() {
			t.Errorf("%s %q: Set's words %v differ from CheckValue's %v", c.key, c.value, setErr, err)
		}
	}
	if _, err := CheckValue("no.such.setting", "1"); err == nil {
		t.Error("an unknown setting was taken")
	}
}
