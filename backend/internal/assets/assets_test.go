package assets

import (
	"bytes"
	"compress/gzip"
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
// (A tiny icon that packing wouldn't make smaller stays plain.) Every icon
// must read as SVG text.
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
			var zb bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&zb, gzip.BestCompression)
			_, _ = zw.Write(stored)
			_ = zw.Close()
			if zb.Len() < len(stored) {
				t.Errorf("%s is stored plain (%d bytes, %d packed); pack it (see this test's comment)", n, len(stored), zb.Len())
				continue
			}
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

// Owner, 2026-12-09 ("ok"): the app icons folder holds only icons, and every one draws something. An empty icon (the
// old chrome-devtools.svg, a bare <svg …/>) showed a blank tile; a file that isn't an SVG (the old assetgrid.png) was
// never listed or served, so it only made the binary bigger.
func TestDashboardIconsAreOnlyIconsThatDrawSomething(t *testing.T) {
	entries, err := fs.ReadDir(DashboardIcons, "dashboard-icons")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".svg") {
			t.Errorf("%s is not an icon (only .svg files belong in dashboard-icons)", n)
			continue
		}
		b, err := DashboardIcons.ReadFile("dashboard-icons/" + n)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		read++
		s := string(b)
		start := strings.Index(s, "<svg")
		end := strings.Index(s[max(start, 0):], ">")
		if start < 0 || end < 0 || strings.HasSuffix(s[start:start+end], "/") || !strings.Contains(s[start+end:], "</svg>") ||
			strings.TrimSpace(s[start+end+1:strings.LastIndex(s, "</svg>")]) == "" {
			t.Errorf("%s draws nothing (an empty <svg>)", n)
		}
	}
	if read < 2000 {
		t.Fatalf("read only %d icons", read)
	}
}
