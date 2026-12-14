package converters

import (
	"strings"
	"testing"
)

// Phase 3.9 b14 (4): a Dashy tile keeps the status check the admin had there: its own statusCheck, else appConfig's;
// Off only when Dashy didn't say (R16's default). Neither is listed as left out.
func TestDashyStatusChecksKeepWhatDashyHad(t *testing.T) {
	for name, tc := range map[string]struct {
		file string
		want map[string]bool
	}{
		"appConfig on": {"appConfig:\n  statusCheck: true\nsections:\n  - name: S\n    items:\n" +
			"      - title: A\n        url: http://a.example.com\n" +
			"      - title: B\n        url: http://b.example.com\n        statusCheck: false\n",
			map[string]bool{"A": true, "B": false}},
		"per tile": {"sections:\n  - name: S\n    items:\n" +
			"      - title: C\n        url: http://c.example.com\n        statusCheck: true\n" +
			"      - title: D\n        url: http://d.example.com\n",
			map[string]bool{"C": true, "D": false}},
	} {
		d, notes := convertFixtureBytes(t, []byte(tc.file), ConvertFromDashy)
		got := map[string]bool{}
		for _, g := range d.Tabs[0].Groups {
			for _, e := range g.Entries {
				if e.StatusCheck == nil || e.StatusCheck.Enabled == nil {
					t.Fatalf("%s: tile %q has no status check setting", name, e.Name)
				}
				got[e.Name] = *e.StatusCheck.Enabled
			}
		}
		for tile, on := range tc.want {
			if got[tile] != on {
				t.Errorf("%s: tile %q status check %v, want %v", name, tile, got[tile], on)
			}
		}
		for _, n := range notes {
			if strings.Contains(n, "status check") || strings.Contains(n, "app settings") {
				t.Errorf("%s: a status check brought in is listed: %q", name, n)
			}
		}
	}
}
