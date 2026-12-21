package converters

import (
	"fmt"
	"strings"
	"testing"
)

// Task 5.A6b (O3): a Homer or Dashy header link takes the same address rule as a tile (TileAddressProblem, the rule a
// saved tile is checked by), so the same address is kept, or left out, in both places: a bare computer name or one
// with a port, a path, and the other schemes a tile opens are kept; a script address and a typo'd scheme are left out
// in both, each named.
func TestHeaderLinksTakeTheTileAddressRule(t *testing.T) {
	addresses := []struct {
		url  string
		kept bool
	}{
		{"docs.example.lan", true},
		{"nas.example.lan:5000", true},
		{"https://wiki.example.lan", true},
		{"ftp://files.example.lan", true},
		{"/local/path", true},
		{"javascript:alert(1)", false},
		{"vbscript:msgbox(1)", false},
		{"http//typo.example.lan", false},
	}
	for _, a := range addresses {
		homer := fmt.Sprintf("title: T\nlinks:\n  - name: Head\n    url: %q\nservices:\n  - name: G\n    items:\n      - name: Body\n        url: %q\n      - name: Other\n        url: https://other.example.lan\n", a.url, a.url)
		dashy := fmt.Sprintf("pageInfo:\n  title: T\n  navLinks:\n    - title: Head\n      path: %q\nsections:\n  - name: G\n    items:\n      - title: Body\n        url: %q\n      - title: Other\n        url: https://other.example.lan\n", a.url, a.url)
		for _, f := range []struct {
			format string
			file   string
			conv   func([]byte) ([]byte, []Note, error)
		}{{"Homer", homer, ConvertFromHomer}, {"Dashy", dashy, ConvertFromDashy}} {
			t.Run(f.format+" "+a.url, func(t *testing.T) {
				d, notes := convertFixtureBytes(t, []byte(f.file), f.conv)
				var head, body bool
				for _, g := range d.Tabs[0].Groups {
					for _, e := range g.Entries {
						head = head || (g.Name == "Links" && e.Name == "Head")
						body = body || (g.Name == "G" && e.Name == "Body")
					}
				}
				if body != a.kept {
					t.Fatalf("the tile with %q kept: %v, want %v", a.url, body, a.kept)
				}
				if head != body {
					t.Errorf("the header link with %q kept: %v, but the tile with the same address: %v", a.url, head, body)
				}
				if !a.kept {
					all := ""
					for _, n := range notes {
						all += n + "\n"
					}
					if !strings.Contains(all, `"Head"`) || !strings.Contains(all, `"Body"`) {
						t.Errorf("both left out, but not both named:\n%s", all)
					}
				}
			})
		}
	}
}
