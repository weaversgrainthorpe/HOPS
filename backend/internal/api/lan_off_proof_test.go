package api

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Decision 5 (Task R3.7b): a scan started through the API in a test sends nothing onto the LAN. Every LAN
// question it asks (mDNS, SSDP, SNMP, names) reaches a refusing stand-in (lan_off_test.go), on either build.
func TestATestScanThroughTheAPISendsNothingOntoTheLAN(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	before := len(lanSendsRefused())
	code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": "192.0.2.0/30", "intensity": "passive"})
	if code != 201 && code != 200 {
		t.Fatalf("create: %d %v", code, resp)
	}
	t.Cleanup(r.discoveryOrch.Stop) // the scan ends with the test

	wants := []string{"mDNS question", "SSDP search", "name question for 192.0.2.", "SNMP question to 192.0.2."}
	missing := func() []string {
		asked := lanSendsRefused()[before:]
		var out []string
		for _, want := range wants {
			if !slices.ContainsFunc(asked, func(s string) bool { return strings.HasPrefix(s, want) }) {
				out = append(out, want)
			}
		}
		return out
	}
	timeout := time.After(30 * time.Second)
	for len(missing()) > 0 {
		select {
		case <-lanAsked: // another question refused: look again
		case <-timeout:
			t.Fatalf("no refused send starting %q; the scan's LAN questions were:\n%s", missing(), lanSendsSince(before))
		}
	}
}
