package discovery

import (
	"context"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
)

// Every built-in names a real app, carries an icon that is in the offline set,
// a known category and the default description.
func TestBuiltinFingerprintsWellFormed(t *testing.T) {
	keep, err := os.ReadFile("../../../frontend/scripts/icon-keep.txt")
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{}
	for _, l := range strings.Split(string(keep), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			kept[l] = true
		}
	}
	table := seedFaviconHashTable()
	if len(table) == 0 {
		t.Fatal("the built-in table is empty")
	}
	for h, m := range table {
		if strings.TrimSpace(m.Name) == "" {
			t.Errorf("%d: no name", h)
		}
		if !IsBuiltinCategory(m.Category) {
			t.Errorf("%d %s: unknown category %q", h, m.Name, m.Category)
		}
		if m.Desc != m.Name+" (favicon match)" {
			t.Errorf("%d %s: description %q, want %q", h, m.Name, m.Desc, m.Name+" (favicon match)")
		}
		switch {
		case m.Icon == "":
			t.Errorf("%d %s: no icon", h, m.Name)
		case strings.Contains(m.Icon, ":"):
			if !kept[m.Icon] {
				t.Errorf("%d %s: iconify icon %q not in frontend/scripts/icon-keep.txt", h, m.Name, m.Icon)
			}
		default:
			if _, err := fs.Stat(assets.DashboardIcons, "dashboard-icons/"+m.Icon+".svg"); err != nil {
				t.Errorf("%d %s: dashboard icon %q not bundled", h, m.Name, m.Icon)
			}
		}
	}
}

// No hash is listed twice: not inside the table (a Go map literal refuses a
// repeated key at compile time, so this checks names instead: one app, one
// row per distinct icon), and not against a bundled detector's own
// faviconHashes, which would make the two disagree about who owns it.
func TestBuiltinFingerprintsNoDuplicates(t *testing.T) {
	table := seedFaviconHashTable()
	byName := map[string]int32{}
	for h, m := range table {
		if prev, ok := byName[m.Name]; ok {
			t.Logf("%s has two hashes (%d, %d): fine only for light/dark or version variants", m.Name, prev, h)
		}
		byName[m.Name] = h
	}
	for _, d := range coreDetectors() {
		hp := d.(httpFingerprintDetector)
		for _, h := range hp.faviconHashes {
			if m, ok := table[h]; ok {
				t.Errorf("hash %d is both built-in fingerprint %s and detector %s's", h, m.Name, hp.id)
			}
		}
	}
}

// The favicons taken from real installs hash, with the scanner's own
// function (as a scan reads /favicon.ico), to the stored hash and app.
func TestBuiltinHashesOfLiveFavicons(t *testing.T) {
	for _, c := range []struct {
		file, contentType string
		hash              int32
		app               string
	}{
		{"live_audiobookshelf_1.ico", "image/x-icon", 1465395509, "Audiobookshelf"},
		{"live_proxmenux_4.ico", "image/x-icon", 1059828084, "ProxMenux"},
		{"live_proxmox_2.ico", "image/x-icon", 2017541283, "Proxmox"},
		{"live_reolink_3.ico", "image/x-icon", -1308238121, "Reolink"},
	} {
		got, ok := faviconHash(&HTTPSnapshot{Status: 200, Body: favicon(t, c.file),
			Headers: map[string]string{"content-type": c.contentType}})
		if !ok || got != c.hash {
			t.Errorf("%s: hash %d (%v), want %d", c.file, got, ok, c.hash)
			continue
		}
		if m, ok := seedFaviconHashTable()[got]; !ok || m.Name != c.app {
			t.Errorf("%s: built-in %+v (%v), want %s", c.file, m, ok, c.app)
		}
	}
}

// A built-in fingerprint beats an appearance match, and switching it off on the
// Icon fingerprints page really stops it matching: the same page is then only
// recognised by how its icon looks. Both the scan and the address lookup.
func TestBuiltinFingerprintBeatsLooksUntilSwitchedOff(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	icon := favicon(t, "sonarr.ico") // byte for byte what Sonarr serves at /favicon.ico
	hash := faviconHashOf(icon)
	if m, ok := seedFaviconHashTable()[hash]; !ok || m.Name != "Sonarr" {
		t.Fatalf("sonarr.ico (%d) is not the Sonarr built-in", hash)
	}
	srv := siteServing(t, "Admin", "", icon, "image/x-icon")
	u := mustURL(t, srv.URL)
	port, _ := strconv.Atoi(u.Port())

	scanRow := func(scanID string) *Result {
		t.Helper()
		if _, err := store.CreateScan(scanID, "192.0.2.0/30", "normal", "", "", 0); err != nil {
			t.Fatal(err)
		}
		o.probeHost(context.Background(), scanID, u.Hostname(), []int{port}, nil, coreDetectors(), o.loadFingerprintsForScan(scanID))
		rs, err := store.ListResults(scanID)
		if err != nil {
			t.Fatal(err)
		}
		if len(rs) != 1 {
			t.Fatalf("%s: %d rows, want 1", scanID, len(rs))
		}
		return rs[0]
	}
	lookup := func() LookupResult {
		return lookupOf(t, srv.URL, LookupDeps{Fingerprint: store.LookupFingerprint})
	}

	// On: the fingerprint wins.
	if r := scanRow("on"); r.DetectorID != "core/favicon" || r.SuggestedName != "Sonarr" || r.SuggestedIcon != "sonarr" || r.Category != CategoryDownloads {
		t.Fatalf("switched on: %s %q %q %s, want the built-in fingerprint", r.DetectorID, r.SuggestedName, r.SuggestedIcon, r.Category)
	}
	if r := lookup(); r.App != "Sonarr" || r.IconSource != IconFromApp || r.IconCheck != "" {
		t.Fatalf("lookup switched on: %+v, want the built-in fingerprint", r)
	}

	// Off: no fingerprint; the appearance match is what recognises it.
	if err := store.SetBuiltinOff(hash, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := o.loadFingerprintsForScan("x")[hash]; ok {
		t.Fatal("a switched-off built-in is still loaded for scans")
	}
	if r := scanRow("off"); r.DetectorID != DetectorLooks {
		t.Fatalf("switched off: %s %q, want the appearance match", r.DetectorID, r.SuggestedName)
	}
	if r := lookup(); r.IconSource == IconFromApp || r.IconCheck != LooksMatched {
		t.Fatalf("lookup switched off: source %q check %q, want the appearance match", r.IconSource, r.IconCheck)
	}

	// Back on: it matches again.
	if err := store.SetBuiltinOff(hash, false); err != nil {
		t.Fatal(err)
	}
	if r := scanRow("again"); r.DetectorID != "core/favicon" {
		t.Fatalf("switched back on: %s", r.DetectorID)
	}
	if w := o.Warnings("on"); len(w) != 0 {
		t.Errorf("warnings: %v", w)
	}
}

// A detector beats a built-in fingerprint: a Grafana page serving Sonarr's
// favicon (a built-in hash) is Grafana, in a scan and in the address lookup.
func TestDetectorBeatsBuiltinFingerprint(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	icon := favicon(t, "sonarr.ico")
	if _, ok := seedFaviconHashTable()[faviconHashOf(icon)]; !ok {
		t.Fatal("sonarr.ico is not a built-in hash")
	}
	srv := siteServing(t, "Grafana", `<script>window.grafanaBootData = {}</script>`, icon, "image/x-icon")
	u := mustURL(t, srv.URL)
	port, _ := strconv.Atoi(u.Port())

	// The bundled Grafana detector, on the test's random port.
	var dets []Detector
	for _, d := range coreDetectors() {
		if hp := d.(httpFingerprintDetector); hp.id == "core/grafana" {
			hp.ports = []int{port}
			dets = append(dets, hp)
		} else {
			dets = append(dets, d)
		}
	}
	if _, err := store.CreateScan("s1", "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	fps := o.loadFingerprintsForScan("s1")
	if _, ok := fps[faviconHashOf(icon)]; !ok {
		t.Fatal("the Sonarr built-in is not loaded for the scan")
	}
	o.probeHost(context.Background(), "s1", u.Hostname(), []int{port}, nil, dets, fps)
	rs, err := store.ListResults("s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].DetectorID != "core/grafana" {
		for _, r := range rs {
			t.Logf("row %s %q", r.DetectorID, r.SuggestedName)
		}
		t.Fatalf("scan: %d rows, want the Grafana detector's alone", len(rs))
	}
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors(), Fingerprint: store.LookupFingerprint})
	if r.App != "Grafana" {
		t.Fatalf("lookup: %+v, want Grafana by its detector", r)
	}
}
