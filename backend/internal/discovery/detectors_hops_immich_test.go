package discovery

import (
	"context"
	_ "embed"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"strings"
	"testing"
)

// Task 110: Discovery recognises HOPS (on any open web port) and Immich (by
// its ping answer, which doesn't say "Immich").

// hopsPageHead is the start of the page a HOPS server serves at / without
// signing in, captured (read-only GET) from a dev server. It has
// no <title>: the dashboard sets its own once its script runs.
//
//go:embed testdata/files/hops-root-head.html
var hopsPageHead string

func hopsRoot() fxResp {
	return fxResp{body: hopsPageHead + "\n\t</head>\n\t<body><div style=\"display: contents\"></div></body>\n</html>\n"}
}

var hopsImmichFixtures = []fixture{
	{name: "hops on 8080 (its default)", port: 8080, want: "core/hops", root: hopsRoot()},
	{name: "hops on another web port", port: 8099, want: "core/hops", root: hopsRoot()},
	{name: "hops on 80", port: 80, want: "core/hops", root: hopsRoot()},
	{name: "hops look-alike: a page titled HOPS", port: 8099,
		root: fxResp{body: html("HOPS", `<p>Home Operations</p><meta name="application-name" content="HOPS">`)}},
	{name: "a dashboard with tiles naming HOPS and Immich", port: 8099,
		root: fxResp{body: html("My Lab", `<a href="http://192.0.2.5:8080/">HOPS - Home Operations Portal System</a><a href="http://192.0.2.6:2283/">Immich</a>`)}},

	{name: "immich by its ping (a bare app shell at /)", port: 2283, want: "core/immich",
		root:  fxResp{body: html("", `<script type="module" src="/_app/immutable/entry/start.js"></script>`)},
		paths: map[string]fxResp{"/api/server/ping": {headers: map[string]string{"Content-Type": "application/json"}, body: `{"res":"pong"}`}}},
	{name: "immich look-alike: another app's pong", port: 2283,
		root:  fxResp{body: html("", `<script src="/app.js"></script>`)},
		paths: map[string]fxResp{"/api/server/ping": {body: `{"res":"pong","app":"other"}`}}},
	{name: "immich look-alike: a gallery on 3000 with no ping", port: 3000,
		root: fxResp{headers: map[string]string{"X-Powered-By": "Express"}, body: html("Loading..", `<script>var ServerInject = {user: null};</script>`)}},
}

func TestHOPSAndImmichFingerprints(t *testing.T) {
	if !strings.Contains(hopsPageHead, hopsPageMark) {
		t.Fatal("the captured HOPS page lacks the mark")
	}
	for _, f := range hopsImmichFixtures {
		ids, hits := firing(t, f)
		want := []string{}
		if f.want != "" {
			want = []string{f.want}
		}
		if strings.Join(ids, ",") != strings.Join(want, ",") {
			t.Errorf("%s: fired %v, want %v", f.name, ids, want)
			continue
		}
		if f.want != "" && hits[f.want].Port != f.port {
			t.Errorf("%s: hit on port %d, want %d", f.name, hits[f.want].Port, f.port)
		}
	}
}

// The HOPS detector names the tile "HOPS" with the HOPS icon, in the
// dashboards' category, not "Apps" or "Hops" from the host name.
func TestHOPSHit(t *testing.T) {
	p := probeFor(fixture{port: 8099, root: hopsRoot()})
	p.Hostname = "apps.example.lan"
	var got []EmittedHit
	for _, d := range coreDetectors() {
		if d.ID() == "core/hops" {
			got = d.Run(context.Background(), p)
		}
	}
	if len(got) != 1 || got[0].SuggestedName != "HOPS" || got[0].SuggestedIcon != "app:hops" || got[0].Category != CategoryOther {
		t.Fatalf("hit = %+v", got)
	}
	if got[0].SuggestedURL != "http://"+fxHost+":8099/" && got[0].SuggestedURL != "http://"+fxHost+":8099" {
		t.Errorf("url = %q", got[0].SuggestedURL)
	}
}

// An app listed on a different port with a similar page is never taken for
// HOPS by the any-port rule: only HOPS's own mark counts, and a detector
// without an any-port rule still runs only on its listed ports.
func TestAnyPortOnlyForItsOwnRule(t *testing.T) {
	// Homepage's own page, on a port Homepage doesn't list: not Homepage (no any-port rule), not HOPS.
	f := fixture{port: 8099, root: fxResp{body: `<html><head><title>Homepage</title><meta name="description" content="A highly customizable homepage (or startpage / application dashboard) with Docker and service API integrations."/></head></html>`}}
	if ids, _ := firing(t, f); len(ids) != 0 {
		t.Errorf("fired %v on an unlisted port, want none", ids)
	}
	// An error answer carrying the mark (a proxy's 502 page copying it) is no match.
	f = fixture{port: 8099, root: fxResp{status: 502, body: hopsPageHead}}
	if ids, _ := firing(t, f); len(ids) != 0 {
		t.Errorf("fired %v on a 502, want none", ids)
	}
}

// Two HOPS servers on one machine (8080 and 8081) are two rows, never one
// row with the other folded into AlsoPorts (which would hide it: the
// orchestrator claims AlsoPorts from the fallback too). Only the ports that
// matched are claimed; another web port on the host still gets its
// fallback row.
func TestHOPSTwoServersOneMachineAreTwoRows(t *testing.T) {
	other := fxResp{body: html("Something else", "<p>a page</p>")}.snap()
	for _, ports := range [][2]int{{8080, 8081}, {8090, 8091}} {
		p := &Probe{Host: fxHost, OpenPorts: []int{ports[0], ports[1], 9000},
			HTTPResponses: map[int]*HTTPSnapshot{ports[0]: hopsRoot().snap(), ports[1]: hopsRoot().snap(), 9000: other}}
		var hits []EmittedHit
		for _, d := range coreDetectors() {
			if d.ID() == "core/hops" {
				hits = d.Run(context.Background(), p)
			}
		}
		if len(hits) != 2 || hits[0].Port != ports[0] || hits[1].Port != ports[1] {
			t.Fatalf("%v: hits = %+v, want one row per port", ports, hits)
		}
		claimed := map[int]bool{}
		for _, h := range hits {
			if len(h.AlsoPorts) != 0 {
				t.Errorf("%v: port %d folded %v into its row", ports, h.Port, h.AlsoPorts)
			}
			claimed[h.Port] = true
		}
		var fallbackPorts []int
		for _, h := range (httpFallbackDetector{}).Run(context.Background(), p) {
			if !claimed[h.Port] {
				fallbackPorts = append(fallbackPorts, h.Port)
			}
		}
		if len(fallbackPorts) != 1 || fallbackPorts[0] != 9000 {
			t.Errorf("%v: fallback rows on %v, want only 9000", ports, fallbackPorts)
		}
	}
}

// A customised copy of the HOPS detector keeps its any-port rule (the copy
// model has no field for it); a detector of the admin's own never gets one.
// The rule is part of the built-in's hash, so a change to it marks a copy out
// of date; every detector without one hashes as before.
func TestHOPSAnyPortSurvivesCustomisingAndCountsInTheHash(t *testing.T) {
	copyOf := defOf(1, "My HOPS", []int{8080, 9090}, scanfacts.RuleBodyContains, hopsPageMark)
	copyOf.BuiltinKey, copyOf.Icon, copyOf.Category = "core/hops", "app:hops", CategoryOther
	d, err := compileDetector(copyOf)
	if err != nil {
		t.Fatal(err)
	}
	p := probeFor(fixture{port: 8099, root: hopsRoot()})
	if hits := d.Run(context.Background(), p); len(hits) != 1 || hits[0].Port != 8099 {
		t.Fatalf("customised copy on 8099: %+v, want one row", hits)
	}
	mine := copyOf
	mine.BuiltinKey, mine.ID = "", 7
	d2, _ := compileDetector(mine)
	if hits := d2.Run(context.Background(), p); len(hits) != 0 {
		t.Fatalf("a detector of yours matched an unlisted port: %+v", hits)
	}
	if !BundledAnyPort("core/hops") || BundledAnyPort("core/immich") || BundledAnyPort("user/my-hops") {
		t.Fatal("BundledAnyPort wrong")
	}

	var hops httpFingerprintDetector
	for _, b := range coreDetectors() {
		if b.ID() == "core/hops" {
			hops = b.(httpFingerprintDetector)
		}
	}
	changed := hops
	changed.anyPort = &anyPortRule{bodyContains: []string{"something else"}}
	if BundledHash(hops) != BundledHash(changed) { // Compare doesn't show it, and a copy takes the built-in's (R32-5)
		t.Error("a change to the any-port rule marks a changed copy out of date")
	}
	without := hops
	without.anyPort = nil
	if v := DetectorWireView(without); v.AnyPortBody != nil {
		t.Errorf("no rule, view has %v", v.AnyPortBody)
	}
}

// Task 112: PiGallery2, recognised by the response header every one of its
// pages carries. The page below was captured (one read-only GET of /) from a
// real PiGallery2 on the owner's network; the gallery's own name and
// settings were removed from it.
//
//go:embed testdata/files/pigallery2-root.html
var pigallery2Page string

func pigallery2Root() fxResp {
	return fxResp{
		headers: map[string]string{
			"X-Powered-By":            "Express",
			"PI-GALLERY2-APP-VERSION": "704aa01d1984cf530b081cd95bde8c72",
			"Set-Cookie":              "pigallery2-lang=en; Path=/",
			"Content-Type":            "text/html; charset=utf-8",
		},
		body: pigallery2Page,
	}
}

func TestPiGallery2Fingerprints(t *testing.T) {
	mention := fxResp{body: html("Photo apps", `<p>I run PiGallery2 at home.</p><a href="http://192.0.2.7:3000/">PiGallery2</a>`)}
	for _, f := range []fixture{
		{name: "pigallery2 on 3000, by its header", port: 3000, want: "core/pigallery2", root: pigallery2Root()},
		{name: "pigallery2 on 80", port: 80, want: "core/pigallery2", root: pigallery2Root()},
		{name: "pigallery2 on any other port", port: 8099, want: "core/pigallery2", root: pigallery2Root()},
		{name: "pigallery2 by its header alone, a bare page", port: 8099, want: "core/pigallery2",
			root: fxResp{headers: map[string]string{"PI-GALLERY2-APP-VERSION": "abc"}, body: html("Loading..", "")}},
		{name: "a page only mentioning PiGallery2, on its port", port: 3000, root: mention},
		{name: "a page only mentioning PiGallery2, on any other port", port: 8099, root: mention},
		{name: "a page only mentioning PiGallery2, on 80", port: 80, root: mention},
		{name: "the same page without the header, on any other port", port: 8099,
			root: fxResp{headers: map[string]string{"X-Powered-By": "Express"}, body: html("Loading..", `<script>var ServerInject = {user: null};</script>`)}},
		{name: "an error page carrying the header, on any other port", port: 8099,
			root: fxResp{status: 502, headers: map[string]string{"PI-GALLERY2-APP-VERSION": "abc"}, body: "Bad gateway"}},
	} {
		ids, hits := firing(t, f)
		want := []string{}
		if f.want != "" {
			want = []string{f.want}
		}
		if strings.Join(ids, ",") != strings.Join(want, ",") {
			t.Errorf("%s: fired %v, want %v", f.name, ids, want)
			continue
		}
		if f.want != "" && hits[f.want].Port != f.port {
			t.Errorf("%s: hit on port %d, want %d", f.name, hits[f.want].Port, f.port)
		}
	}
}

// The tile is named "PiGallery2" with its icon in the photos category, not
// the host name or the page's "Loading..".
func TestPiGallery2Hit(t *testing.T) {
	p := probeFor(fixture{port: 3000, root: pigallery2Root()})
	p.Hostname = "immch.example.lan"
	var got []EmittedHit
	for _, d := range coreDetectors() {
		if d.ID() == "core/pigallery2" {
			got = d.Run(context.Background(), p)
		}
	}
	if len(got) != 1 || got[0].SuggestedName != "PiGallery2" || got[0].SuggestedIcon != "app:pigallery2" || got[0].Category != CategoryPhotos {
		t.Fatalf("hit = %+v", got)
	}
}

// Its any-port rule shows on the Detectors page (Wire "anyPort"), counts in
// the built-in's hash, and a customised copy keeps it.
func TestPiGallery2AnyPortRuleIsVisible(t *testing.T) {
	if !BundledAnyPort("core/pigallery2") {
		t.Fatal("BundledAnyPort(core/pigallery2) is false")
	}
	var pg httpFingerprintDetector
	for _, b := range coreDetectors() {
		if b.ID() == "core/pigallery2" {
			pg = b.(httpFingerprintDetector)
		}
	}
	if v := DetectorWireView(pg); len(v.AnyPortHeaders) != 1 || v.AnyPortBody != nil {
		t.Fatalf("view = %+v", v)
	}
	changed := pg
	changed.anyPort = &anyPortRule{headerKeys: []string{"x-something-else"}}
	if BundledHash(pg) != BundledHash(changed) {
		t.Error("a change to the any-port header rule marks a changed copy out of date")
	}
	for _, id := range []string{"core/pigallery2"} {
		if !builtinsNewIn32[id] {
			t.Errorf("%s missing from builtinsNewIn32", id)
		}
	}
}
