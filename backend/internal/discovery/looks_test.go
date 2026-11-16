package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery/iconlooks"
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
	if got[0].SuggestedDesc != "" {
		t.Errorf("description %q: how it was recognised is not the tile's description", got[0].SuggestedDesc)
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

// siteWithIconHandler is a page titled "My Page" whose /favicon.ico is icon.
func siteWithIconHandler(t *testing.T, icon http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			icon(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head><title>My Page</title></head></html>"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// An icon that couldn't be fetched (an error answer, no answer in time) is its
// own state: never "the page has no icon".
func TestLookup_IconNotFetchedIsNotNoIcon(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"HTTP 500":  func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) },
		"HTTP 401":  func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusUnauthorized) },
		"no answer": func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	}
	for name, h := range cases {
		srv := siteWithIconHandler(t, h)
		r := lookupOf(t, srv.URL, LookupDeps{Timeout: 700 * time.Millisecond})
		if r.IconCheck != LooksUnfetched || r.Name != "My Page" {
			t.Errorf("%s: check %q name %q, want %q and the title", name, r.IconCheck, r.Name, LooksUnfetched)
		}
	}
	srv := siteWithIconHandler(t, http.NotFound)
	if r := lookupOf(t, srv.URL, LookupDeps{}); r.IconCheck != LooksNoIcon {
		t.Errorf("404: check %q, want %q", r.IconCheck, LooksNoIcon)
	}
}

// brokenTable makes the shipped fingerprints unreadable until the test ends.
func brokenTable(t *testing.T) {
	t.Helper()
	prev := closestIcon
	closestIcon = func(iconlooks.Features, float64) (iconlooks.Match, bool, error) {
		return iconlooks.Match{}, false, errors.New("the icon fingerprints are not in the expected format")
	}
	t.Cleanup(func() { closestIcon = prev })
}

// A table that can't be read is a warning in the lookup (and so in the
// dialog's "Not every check could run"), never "no match".
func TestLookup_BrokenTableWarns(t *testing.T) {
	brokenTable(t)
	srv := siteServing(t, "Admin", "", favicon(t, "pi-hole.ico"), "image/x-icon")
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
	if r.IconCheck != LooksUnavailable || r.IconSource == IconFromLooks {
		t.Fatalf("got %+v, want unavailable", r)
	}
	if len(r.Warnings) != 1 || r.Warnings[0] != LooksUnavailableWarning {
		t.Errorf("warnings %v", r.Warnings)
	}
}

// ... and a scan warning, with the generic rows stamped "unavailable".
func TestScan_BrokenTableWarns(t *testing.T) {
	brokenTable(t)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("s2", "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	for _, icon := range []string{"pi-hole.ico", "sonarr.ico"} {
		srv := siteServing(t, "Admin", "", favicon(t, icon), "image/x-icon")
		u := mustURL(t, srv.URL)
		port, _ := strconv.Atoi(u.Port())
		o.probeHost(context.Background(), "s2", u.Hostname(), []int{port}, nil, coreDetectors(), nil)
	}
	rs, err := store.ListResults("s2")
	if err != nil || len(rs) != 2 {
		t.Fatalf("results %d %v", len(rs), err)
	}
	for _, r := range rs {
		if r.DetectorID != "core/http-fallback" || r.RawFingerprint["icon_looks"] != LooksUnavailable {
			t.Errorf("row %s %v, want the generic row marked unavailable", r.DetectorID, r.RawFingerprint["icon_looks"])
		}
	}
	w := o.Warnings("s2")
	if len(w) != 1 || !strings.HasPrefix(w[0], LooksUnavailableWarning) {
		t.Errorf("warnings %v, want one", w)
	}
}

// The scan: an icon answered with HTTP 500 is "couldn't be fetched".
func TestScan_IconNotFetched(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("s3", "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	srv := siteWithIconHandler(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) })
	u := mustURL(t, srv.URL)
	port, _ := strconv.Atoi(u.Port())
	o.probeHost(context.Background(), "s3", u.Hostname(), []int{port}, nil, coreDetectors(), nil)
	rs, err := store.ListResults("s3")
	if err != nil || len(rs) != 1 || rs[0].RawFingerprint["icon_looks"] != LooksUnfetched {
		t.Fatalf("rows %+v %v, want the generic row marked unfetched", rs, err)
	}
}

// A scan follows an icon redirect once, on the same host and port; a redirect
// to another host is not followed (the icon couldn't be fetched).
func TestScan_IconRedirect(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("s4", "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	sonarr := favicon(t, "sonarr.ico")
	serveIcon := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "image/x-icon")
		_, _ = w.Write(sonarr)
	}
	same := siteWithIconHandler(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/favicon.ico", http.StatusFound)
	})
	sameMux := same.Config.Handler
	same.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/favicon.ico" {
			serveIcon(w)
			return
		}
		sameMux.ServeHTTP(w, r)
	})
	other := siteWithIconHandler(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://icons.example.lan/favicon.ico", http.StatusFound)
	})
	for _, srv := range []*httptest.Server{same, other} {
		u := mustURL(t, srv.URL)
		port, _ := strconv.Atoi(u.Port())
		o.probeHost(context.Background(), "s4", u.Hostname(), []int{port}, nil, coreDetectors(), nil)
	}
	rs, err := store.ListResults("s4")
	if err != nil {
		t.Fatal(err)
	}
	byPort := map[string]Result{}
	for _, r := range rs {
		byPort[strconv.Itoa(r.Port)] = *r
	}
	if r := byPort[mustURL(t, same.URL).Port()]; r.DetectorID != DetectorLooks || r.SuggestedIcon != "sonarr" {
		t.Errorf("same-host redirect: %s %q, want Sonarr matched by its icon", r.DetectorID, r.SuggestedIcon)
	}
	if r := byPort[mustURL(t, other.URL).Port()]; r.DetectorID != "core/http-fallback" || r.RawFingerprint["icon_looks"] != LooksUnfetched {
		t.Errorf("redirect to another host: %s %v, want the generic row marked unfetched", r.DetectorID, r.RawFingerprint["icon_looks"])
	}
}

// "Gone" is no icon; "forbidden" is an icon that couldn't be fetched.
func TestLookup_GoneAndForbidden(t *testing.T) {
	gone := siteWithIconHandler(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })
	if r := lookupOf(t, gone.URL, LookupDeps{}); r.IconCheck != LooksNoIcon {
		t.Errorf("410: %q, want %q", r.IconCheck, LooksNoIcon)
	}
	forbidden := siteWithIconHandler(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if r := lookupOf(t, forbidden.URL, LookupDeps{}); r.IconCheck != LooksUnfetched {
		t.Errorf("403: %q, want %q", r.IconCheck, LooksUnfetched)
	}
}

// A scan or lookup that ends while waiting to compare an icon never says the
// icon couldn't be read.
func TestLooks_EndedWhileWaitingIsNotUnreadable(t *testing.T) {
	for i := 0; i < cap(looksSlots); i++ {
		looksSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(looksSlots); i++ {
			<-looksSlots
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, state, err := matchByLooks(ctx, looksInput{pictures: [][]byte{favicon(t, "sonarr.ico")}}, nil, nil)
	if err != nil || state == LooksUnreadable || state == LooksMatched || state == LooksNoMatch {
		t.Errorf("state %q err %v, want not compared (unfetched)", state, err)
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
		if _, state, err := matchByLooks(context.Background(), looksInput{pictures: [][]byte{data}}, dets, nil); err != nil || state != LooksMatched {
			b.Fatal(state, err)
		}
	}
}
