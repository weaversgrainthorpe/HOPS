package assets

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"
)

// HOPS ships its own logo as a packaged icon, so a tile can link to another HOPS.
func TestDashboardIconsIncludeHops(t *testing.T) {
	data, err := fs.ReadFile(DashboardIcons, "dashboard-icons/hops.svg")
	if err != nil {
		t.Fatalf("hops.svg missing from the packaged icons: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("hops.svg is empty")
	}
}

// Task 32: the icons are stored packed (gzip) to keep the binary small. A
// plain .svg added later (other than hops.svg, which scripts/build-icons.sh
// writes and checks) still works, but costs about 2.5 times the room: pack it
// with `node frontend/scripts/pack-gzip.mjs backend/internal/assets/dashboard-icons --ext .svg --keep hops.svg`.
// Every packed icon must unpack to SVG text.
func TestDashboardIconsStoredPacked(t *testing.T) {
	entries, err := fs.ReadDir(DashboardIcons, "dashboard-icons")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2000 {
		t.Fatalf("only %d packaged icons", len(entries))
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".svg") {
			continue
		}
		stored, packed, err := DashboardIcons.Stored("dashboard-icons/" + n)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if !packed && n != "hops.svg" {
			t.Errorf("%s is stored plain (%d bytes); pack it (see this test's comment)", n, len(stored))
			continue
		}
		b, err := DashboardIcons.ReadFile("dashboard-icons/" + n)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		if !bytes.Contains(b[:min(len(b), 4096)], []byte("<svg")) {
			t.Errorf("%s doesn't unpack to SVG text", n)
		}
	}
}
