package converters

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
)

// Phase 3.9 b14 (6): a Dashy homelab icon whose name differs from HOPS's built-in only by dashes or underscores
// ("hl-pihole" for "pi-hole") gets that icon, by the one name-matching rule Heimdall's apps use (dashboardIconFor);
// an exact name still matches first.
func TestDashyHomelabIconIgnoresDashes(t *testing.T) {
	for ref, want := range map[string]string{
		"hl-pihole":        assets.DashboardIconURL("pi-hole"),
		"hl-pi_hole":       assets.DashboardIconURL("pi-hole"),
		"hl-pi-hole":       assets.DashboardIconURL("pi-hole"),
		"hl-HomeAssistant": assets.DashboardIconURL("home-assistant"),
	} {
		if _, url, ok := convertIcon(ref); !ok || url != want {
			t.Errorf("%s: %q (usable %v), want %q", ref, url, ok, want)
		}
	}
	if _, _, ok := convertIcon("hl-nothing-like-this-ships"); ok {
		t.Error("an icon HOPS doesn't ship was said usable")
	}
}

// No two built-in Dashboard Icons have names that differ only by dashes, underscores or case, so matching that ignores
// them never gives one icon for another.
func TestBuiltInIconNamesNeverMeetWithoutDashes(t *testing.T) {
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".svg")
		if !ok {
			continue
		}
		k := iconKey(n)
		if other, taken := seen[k]; taken {
			t.Errorf("%q and %q meet as %q", other, n, k)
		}
		seen[k] = n
	}
	if len(seen) < 2000 {
		t.Fatalf("read %d built-in icon names, want the whole set", len(seen))
	}
}
