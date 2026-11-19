package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// Every site icon a scan shows has an icon number (iconNumber): /favicon.ico's
// hash when it has one, else the hash of the page icon shown. Fingerprints and
// detectors' faviconHashes match on that same number.

// A second fake icon, different bytes from fakeIcon.
var otherIcon = append([]byte("\x89PNG\r\n\x1a\n"), []byte(strings.Repeat("other-ico", 8))...)

// iconSite is a web page that declares /icon.png (served as fakeIcon) and
// answers /favicon.ico with fav (404 when nil).
func iconSite(t *testing.T, fav http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Photos</title><link rel="icon" href="/icon.png"></head><body></body></html>`))
		case "/icon.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(fakeIcon)
		case "/favicon.ico":
			if fav == nil {
				http.NotFound(w, r)
				return
			}
			fav(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// scanOne scans srv once as scanID and returns its single row.
func scanOne(t *testing.T, o *Orchestrator, store *Store, scanID string, srv *httptest.Server, dets []Detector, fps map[int32]Fingerprint) *Result {
	t.Helper()
	if _, err := store.CreateScan(scanID, "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	u := mustURL(t, srv.URL)
	port, _ := strconv.Atoi(u.Port())
	o.probeHost(context.Background(), scanID, u.Hostname(), []int{port}, nil, dets, fps)
	rs, err := store.ListResults(scanID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 {
		t.Fatalf("%s: %d rows, want 1", scanID, len(rs))
	}
	return rs[0]
}

// storedNumber is a row's favicon_mmh3 (a JSON number after the round trip).
func storedNumber(t *testing.T, r *Result) (int32, bool) {
	t.Helper()
	switch v := r.RawFingerprint["favicon_mmh3"].(type) {
	case float64:
		return int32(v), true
	case int32:
		return v, true
	case int:
		return int32(v), true
	case nil:
		return 0, false
	default:
		t.Fatalf("favicon_mmh3 is %T", v)
		return 0, false
	}
}

func TestIconNumber_FallbackStoredAndFingerprintMatches(t *testing.T) {
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	srv := iconSite(t, nil)
	want := faviconHashOf(fakeIcon)

	r := scanOne(t, o, store, "first", srv, coreDetectors(), o.loadFingerprintsForScan("first"))
	got, ok := storedNumber(t, r)
	if !ok || got != want {
		t.Fatalf("favicon_mmh3 %d (%v), want the hash of icon.png %d", got, ok, want)
	}
	if r.RawFingerprint["favicon_data_url"] != FaviconDataURL("image/png", fakeIcon) {
		t.Errorf("favicon_data_url %v, want icon.png", r.RawFingerprint["favicon_data_url"])
	}
	if _, has := r.RawFingerprint["favicon_failed"]; has {
		t.Errorf("favicon_failed stored for an icon that was read")
	}

	// A fingerprint with that number names the site on the next scan.
	if err := store.AddFingerprint(Fingerprint{Hash: got, Name: "My Photos", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	r = scanOne(t, o, store, "next", srv, coreDetectors(), o.loadFingerprintsForScan("next"))
	if r.DetectorID != "core/favicon" || r.SuggestedName != "My Photos" {
		t.Fatalf("next scan: %s %q, want the fingerprint", r.DetectorID, r.SuggestedName)
	}
	if n, _ := storedNumber(t, r); n != want {
		t.Errorf("fingerprint row number %d, want %d", n, want)
	}

	// The address lookup matches the same number.
	l := lookupOf(t, srv.URL, LookupDeps{Fingerprint: store.LookupFingerprint})
	if l.App != "My Photos" {
		t.Errorf("lookup: %+v, want the fingerprint", l)
	}
}

func TestIconNumber_FallbackMatchesDetectorFaviconHashes(t *testing.T) {
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	srv := iconSite(t, nil)
	dets := append(coreDetectors(), httpFingerprintDetector{
		id: "user/photos", name: "Photo Box", icon: "mdi:image", category: CategoryMedia,
		faviconHashes: []int32{faviconHashOf(fakeIcon)}, confidence: ConfidenceHigh,
	})
	r := scanOne(t, o, store, "s1", srv, dets, nil)
	if r.DetectorID != "user/photos" || r.SuggestedName != "Photo Box" {
		t.Fatalf("scan: %s %q, want the detector's faviconHashes match", r.DetectorID, r.SuggestedName)
	}
	if l := lookupOf(t, srv.URL, LookupDeps{Detectors: dets}); l.App != "Photo Box" {
		t.Errorf("lookup: %+v, want the detector", l)
	}
}

func TestIconNumber_FaviconIcoPreferred(t *testing.T) {
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	srv := iconSite(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(otherIcon)
	})
	r := scanOne(t, o, store, "s1", srv, coreDetectors(), nil)
	if got, ok := storedNumber(t, r); !ok || got != faviconHashOf(otherIcon) {
		t.Fatalf("favicon_mmh3 %d (%v), want /favicon.ico's %d", got, ok, faviconHashOf(otherIcon))
	}
	// The picture shown is still the declared icon (the one favicon rule).
	if r.RawFingerprint["favicon_data_url"] != FaviconDataURL("image/png", fakeIcon) {
		t.Errorf("favicon_data_url %v, want icon.png", r.RawFingerprint["favicon_data_url"])
	}
}

func TestIconNumber_FailedIconStored(t *testing.T) {
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	// No declared icon, and /favicon.ico answers HTTP 500: the icon couldn't
	// be read.
	broken := siteWithIconHandler(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	r := scanOne(t, o, store, "s1", broken, coreDetectors(), nil)
	if _, ok := storedNumber(t, r); ok {
		t.Errorf("an icon number stored for an icon that couldn't be read")
	}
	if r.RawFingerprint["favicon_failed"] != true {
		t.Errorf("favicon_failed %v, want true", r.RawFingerprint["favicon_failed"])
	}

	// A site with no icon at all (404): no number, and not a failure.
	none := siteWithIconHandler(t, http.NotFound)
	r = scanOne(t, o, store, "s2", none, coreDetectors(), nil)
	if _, ok := storedNumber(t, r); ok {
		t.Errorf("an icon number stored for a site with no icon")
	}
	if _, has := r.RawFingerprint["favicon_failed"]; has {
		t.Errorf("favicon_failed stored for a site with no icon")
	}
}
