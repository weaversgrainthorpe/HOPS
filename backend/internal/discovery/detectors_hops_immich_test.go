package discovery

import (
	"context"
	_ "embed"
	"strings"
	"testing"
)

// Task 110: Discovery recognises HOPS (on any open web port) and Immich (by
// its ping answer, which doesn't say "Immich").

// hopsPageHead is the start of the page a HOPS server serves at / without
// signing in, captured (read-only GET) from hops-staging on this dev box. It has
// no <title>: the dashboard sets its own once its script runs.
//
//go:embed testdata/files/hops-root-head.html
var hopsPageHead string

func hopsRoot() fxResp { return fxResp{body: hopsPageHead + "\n\t</head>\n\t<body><div style=\"display: contents\"></div></body>\n</html>\n"} }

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
	if len(got) != 1 || got[0].SuggestedName != "HOPS" || got[0].SuggestedIcon != "hops" || got[0].Category != CategoryOther {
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
