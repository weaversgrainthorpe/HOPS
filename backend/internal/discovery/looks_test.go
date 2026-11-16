package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
)

// Task 28: a page recognised by how its favicon looks. Local test servers
// only; the favicons are the iconlooks testdata (public app favicons).

func favicon(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("iconlooks/testdata/fav/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// siteServing is a web page with title, serving icon at /favicon.ico (404 when nil).
func siteServing(t *testing.T, title, body string, icon []byte, iconType string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/favicon.ico":
			if icon == nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", iconType)
			_, _ = w.Write(icon)
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><head><title>" + title + "</title></head><body>" + body + "</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLookup_RecognisedByItsIcon(t *testing.T) {
	srv := siteServing(t, "Admin", "nothing to see", favicon(t, "pi-hole.ico"), "image/x-icon")
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
	if r.NameSource != NameFromApp || r.App != "Pi-hole" || r.Name != "Pi-hole" {
		t.Fatalf("got %+v, want Pi-hole recognised by its icon (the detector's name)", r)
	}
	if r.IconSource != IconFromLooks || r.IconCheck != LooksMatched {
		t.Errorf("source %q check %q, want %q %q", r.IconSource, r.IconCheck, IconFromLooks, LooksMatched)
	}
	if r.IconURL != DashboardIconPrefix+"pi-hole.svg" {
		t.Errorf("icon %q", r.IconURL)
	}
}

func TestLookup_LooksNameFromIconLibrary(t *testing.T) {
	srv := siteServing(t, "Admin", "", favicon(t, "mealie.ico"), "image/x-icon")
	r := lookupOf(t, srv.URL, LookupDeps{IconName: func(id string) string {
		if id == "mealie" {
			return "Mealie Recipes"
		}
		return ""
	}})
	if r.App != "Mealie Recipes" || r.IconSource != IconFromLooks {
		t.Fatalf("got %+v, want the icon library's name", r)
	}
	r = lookupOf(t, srv.URL, LookupDeps{})
	if r.App != "Mealie" {
		t.Fatalf("got %q, want a name made from the icon's", r.App)
	}
}

// A detector's hit beats an appearance match: a Grafana page with Sonarr's favicon is Grafana.
func TestLookup_DetectorBeatsLooks(t *testing.T) {
	srv := siteServing(t, "Grafana", `<script>window.grafanaBootData = {}</script>`, favicon(t, "sonarr.ico"), "image/x-icon")
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
	if r.App != "Grafana" || r.IconSource != IconFromApp || r.IconCheck != "" {
		t.Fatalf("got %+v, want Grafana by its detector (the icon never compared)", r)
	}
}

// An icon fingerprint beats an appearance match.
func TestLookup_FingerprintBeatsLooks(t *testing.T) {
	icon := favicon(t, "sonarr.ico")
	srv := siteServing(t, "Admin", "", icon, "image/x-icon")
	want := faviconHashOf(icon)
	r := lookupOf(t, srv.URL, LookupDeps{Fingerprint: func(h int32) (Fingerprint, bool, error) {
		if h == want {
			return Fingerprint{Hash: h, Name: "Home Wiki", Icon: "mdi:book"}, true, nil
		}
		return Fingerprint{}, false, nil
	}})
	if r.App != "Home Wiki" || r.IconSource != IconFromApp || r.IconCheck != "" {
		t.Fatalf("got %+v, want the fingerprint's app", r)
	}
}

// Couldn't read the icon, no icon at all, and compared-but-no-match are each their own state.
func TestLookup_LooksStates(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="red"/></svg>`)
	for _, c := range []struct {
		name, ct string
		icon     []byte
		want     string
	}{
		{"an SVG", "image/svg+xml", svg, LooksUnreadable},
		{"a broken PNG", "image/png", fakeIcon, LooksUnreadable},
		{"no favicon", "", nil, LooksNoIcon},
		{"an unknown app", "image/x-icon", favicon(t, "wallabag.ico"), LooksNoMatch},
	} {
		srv := siteServing(t, "My Page", "", c.icon, c.ct)
		r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
		if r.IconCheck != c.want || r.NameSource != NameFromTitle || r.Name != "My Page" {
			t.Errorf("%s: check %q name %q (%s), want %q and the title", c.name, r.IconCheck, r.Name, r.NameSource, c.want)
		}
		if len(r.Warnings) != 0 {
			t.Errorf("%s: warnings %v (an unreadable icon is not an error)", c.name, r.Warnings)
		}
	}
}

// The scan: an unclaimed web port whose favicon looks like a shipped icon gets
// a low-confidence row naming that app (and no generic row); others get the
// generic row stamped with what the comparison found.
func TestScan_RecognisedByItsIcon(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("s1", "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT OR REPLACE INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('photoprism', 'PhotoPrism', '', (SELECT id FROM icon_categories LIMIT 1), '/api/icons/dashboard/photoprism.svg', 1)`); err != nil {
		t.Fatal(err)
	}
	// PhotoPrism has no detector: its name is the icon library's. Its favicon
	// is 100 KB, so the scan reads only its first 32 KB (smaller pictures).
	looksSite := siteServing(t, "Admin", "", favicon(t, "photoprism.ico"), "image/x-icon")
	svgSite := siteServing(t, "Other", "", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), "image/svg+xml")
	detSite := siteServing(t, "Grafana", `<script>window.grafanaBootData = {}</script>`, favicon(t, "mealie.ico"), "image/x-icon")

	// A detector for the test's random port, recognising the page by its body.
	detPort, _ := strconv.Atoi(mustURL(t, detSite.URL).Port())
	dets := append(coreDetectors(), httpFingerprintDetector{
		id: "test/wiki", name: "Home Wiki", icon: "mdi:book", category: CategoryDocuments,
		ports: []int{detPort}, bodyContains: []string{"grafanaBootData"}, confidence: ConfidenceHigh,
	})
	// An icon fingerprint for Sonarr's favicon, naming another app.
	fpSite := siteServing(t, "Admin", "", favicon(t, "sonarr.ico"), "image/x-icon")
	fps := map[int32]Fingerprint{faviconHashOf(favicon(t, "sonarr.ico")): {Name: "My Sonarr", Icon: "mdi:television", Category: CategoryMedia, Enabled: true}}
	for _, srv := range []*httptest.Server{looksSite, svgSite, detSite, fpSite} {
		u := mustURL(t, srv.URL)
		port, _ := strconv.Atoi(u.Port())
		o.probeHost(context.Background(), "s1", u.Hostname(), []int{port}, nil, dets, fps)
	}
	rs, err := store.ListResults("s1")
	if err != nil {
		t.Fatal(err)
	}
	byPort := map[string][]*Result{}
	for i := range rs {
		byPort[strconv.Itoa(rs[i].Port)] = append(byPort[strconv.Itoa(rs[i].Port)], rs[i])
	}
	portOf := func(s *httptest.Server) string { return mustURL(t, s.URL).Port() }

	got := byPort[portOf(looksSite)]
	if len(got) != 1 || got[0].DetectorID != DetectorLooks || got[0].SuggestedName != "PhotoPrism" || got[0].SuggestedIcon != "photoprism" || got[0].Category != CategoryOther ||
		got[0].Confidence != ConfidenceLow || got[0].RawFingerprint["method"] != MethodLooks {
		t.Fatalf("looks site rows: %+v", *got[0])
	}
	if got[0].RawFingerprint["favicon_data_url"] != "" {
		t.Errorf("a cut-off favicon is never shown: %.40v", got[0].RawFingerprint["favicon_data_url"])
	}
	if n, u := SettleResultIcon(got[0], nil); n != "" || u != DashboardIconPrefix+"photoprism.svg" {
		t.Errorf("tile icon %q %q", n, u)
	}

	got = byPort[portOf(svgSite)]
	if len(got) != 1 || got[0].DetectorID != "core/http-fallback" || got[0].RawFingerprint["icon_looks"] != LooksUnreadable {
		t.Fatalf("svg site rows: %+v", got)
	}

	got = byPort[portOf(detSite)]
	if len(got) != 1 || got[0].DetectorID != "test/wiki" {
		for _, r := range got {
			t.Logf("row %s %s %v", r.DetectorID, r.SuggestedName, r.RawFingerprint["method"])
		}
		t.Fatalf("detector site: %d rows, want the detector's alone (a detector beats an appearance match)", len(got))
	}
	got = byPort[portOf(fpSite)]
	if len(got) != 1 || got[0].DetectorID != "core/favicon" || got[0].SuggestedName != "My Sonarr" {
		t.Fatalf("fingerprint site rows: %d (an icon fingerprint beats an appearance match)", len(got))
	}
	if w := o.Warnings("s1"); len(w) != 0 {
		t.Errorf("warnings: %v", w)
	}
}

func TestDisplayNameFromIcon(t *testing.T) {
	for in, want := range map[string]string{"nginx-proxy-manager": "Nginx Proxy Manager", "home_assistant": "Home Assistant", "x": "X"} {
		if got := displayNameFromIcon(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// BenchmarkScanLooks is one unclaimed web port's appearance match as the scan
// runs it (decode, fingerprint, compare with every shipped icon).
func BenchmarkScanLooks(b *testing.B) {
	data, err := os.ReadFile("iconlooks/testdata/fav/sonarr.ico")
	if err != nil {
		b.Fatal(err)
	}
	dets := coreDetectors()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, state, err := matchByLooks([][]byte{data}, dets, nil); err != nil || state != LooksMatched {
			b.Fatal(state, err)
		}
	}
}
