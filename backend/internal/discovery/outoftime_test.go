package discovery

import (
	"context"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Task 118: a machine that runs out of time is never dropped silently, and
// detectors never ask a port the probe found closed.

// silentPort is a listener that accepts and never answers (a stand-in for a
// port that swallows requests), counting the connections it was given.
func silentPort(t *testing.T) (port int, accepts *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepts = &atomic.Int32{}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepts.Add(1)
			mu.Lock()
			conns = append(conns, c) // held open, never answered
			mu.Unlock()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, accepts
}

func portOf(t *testing.T, rawURL string) int {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(u.Port())
	return p
}

func htmlPage(title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<html><head><title>%s</title></head><body>sign in</body></html>", title)
	}
}

// A detector's ports and paths are asked only when the probe found the port
// open: no connection is ever made to a closed one. On an open port the
// detector still asks its extra paths, as before.
func TestProbeNeverAsksAClosedPort(t *testing.T) {
	closed, accepts := silentPort(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/identity" {
			w.Header().Set("Content-Type", "text/xml")
			fmt.Fprint(w, `<MediaContainer machineIdentifier="x"/>`)
			return
		}
		htmlPage("Home")(w, r)
	}))
	t.Cleanup(srv.Close)
	open := portOf(t, srv.URL)

	dets := []Detector{
		httpFingerprintDetector{id: "test/closed", name: "Closed app", ports: []int{closed}, paths: []string{"/identity", "/web/index.html", "/login"}, bodyContains: []string{"never"}},
		httpFingerprintDetector{id: "test/open", name: "Media app", ports: []int{open}, paths: []string{"/identity"}, bodyContains: []string{"MediaContainer"}},
	}
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("closed", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "closed")
	start := time.Now()
	o.probeHost(context.Background(), "closed", "127.0.0.1", []int{open}, nil, dets)
	if n := accepts.Load(); n != 0 {
		t.Fatalf("the closed port was asked %d times", n)
	}
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("probe took %v: something waited on the closed port", d)
	}
	rows, _ := store.ListResults("closed")
	if len(rows) != 1 || rows[0].DetectorID != "test/open" {
		t.Fatalf("rows = %+v, want the open port's app (found by its extra path)", rows)
	}

	// The probe's own request to a port it didn't find open fails at once.
	p := newHostProbe("127.0.0.1", time.Second)
	p.OpenPorts = []int{open}
	if _, err := p.HTTP(context.Background(), closed, "/"); !errors.Is(err, errPortNotOpen) {
		t.Fatalf("err = %v, want errPortNotOpen", err)
	}
	if n := accepts.Load(); n != 0 {
		t.Fatalf("the closed port was asked %d times", n)
	}
}

// A machine that runs out of its time still gets a result for the page it
// already fetched, a Not listed line for every other open port, and a scan
// warning on the results page.
func TestHostOutOfTimeIsNeverSilent(t *testing.T) {
	srv := httptest.NewServer(htmlPage("Fast page"))
	t.Cleanup(srv.Close)
	fast := portOf(t, srv.URL)
	slow1, _ := silentPort(t)
	slow2, _ := silentPort(t)

	o, store, _ := newLimitsOrchestrator(t)
	o.hostBudget = 300 * time.Millisecond
	if _, err := store.CreateScan("oot", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "oot")
	dets := []Detector{httpFingerprintDetector{id: "test/x", name: "X", ports: []int{fast}, paths: []string{"/a"}, bodyContains: []string{"never"}}}
	hit, open := o.probeHostAs(context.Background(), "oot", "127.0.0.1", []int{fast, slow1, slow2}, nil, dets, nil)
	if !hit || !slices.Equal(open, []int{fast, slow1, slow2}) {
		t.Fatalf("hit=%v open=%v", hit, open)
	}
	rows, _ := store.ListResults("oot")
	if len(rows) != 1 || rows[0].Port != fast || rows[0].SuggestedName != "Fast page" {
		t.Fatalf("rows = %+v, want the fast page", rows)
	}
	left := sinkLeftOut(t, o)
	reasons := map[int]string{}
	for _, l := range left {
		reasons[l.Port] = l.Reason
	}
	for _, p := range []int{slow1, slow2} {
		if reasons[p] != scanfacts.LeftOutHostOutOfTime {
			t.Errorf("port %d: reason %q, want %q", p, reasons[p], scanfacts.LeftOutHostOutOfTime)
		}
	}
	if len(left) != 2 {
		t.Errorf("left out = %+v", left)
	}
	// Saved for the scan's warning and Diagnostics (Task 119).
	if slow, err := store.ListSlowHosts("oot"); err != nil || len(slow) != 1 || !slow[0].OutOfTime || slow[0].Host != "127.0.0.1" {
		t.Errorf("slow machines = %+v, %v; want 127.0.0.1 out of time", slow, err)
	} else if w := ScanOutOfTimeWarning(slow); !strings.Contains(w, "checking 127.0.0.1,") {
		t.Errorf("warning = %q", w)
	}

	// A machine checked in time has no such warning.
	if _, err := store.CreateScan("intime", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "intime")
	o.hostBudget = 0
	o.probeHost(context.Background(), "intime", "127.0.0.1", []int{fast}, nil, nil)
	if w := o.Warnings("intime"); len(w) != 0 {
		t.Errorf("warnings = %+v", w)
	}
	if slow, _ := store.ListSlowHosts("intime"); len(slow) != 0 {
		t.Errorf("slow machines = %+v, want none", slow)
	}
}

// A whole-scan stop (the user's Stop) partway through a machine is said by
// the scan itself: nothing more is judged, no Not listed lines are made up
// for it, and there is no out-of-time warning.
func TestScanStopIsNotOutOfTime(t *testing.T) {
	srv := httptest.NewServer(htmlPage("Page"))
	t.Cleanup(srv.Close)
	slow, _ := silentPort(t)
	o, store, _ := newLimitsOrchestrator(t)
	o.hostBudget = 5 * time.Second
	if _, err := store.CreateScan("stop", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "stop")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(150*time.Millisecond, cancel) // Stop, while the silent port is being asked
	_, open := o.probeHostAs(ctx, "stop", "127.0.0.1", []int{portOf(t, srv.URL), slow}, nil, nil, nil)
	if len(open) != 2 {
		t.Fatalf("open = %v: the stop came before the ports were found", open)
	}
	if slow, _ := store.ListSlowHosts("stop"); len(slow) != 0 {
		t.Errorf("slow machines after a Stop = %+v, want none", slow)
	}
	if w := o.Warnings("stop"); len(w) != 0 {
		t.Errorf("warnings = %+v", w)
	}
	if left := sinkLeftOut(t, o); len(left) != 0 {
		t.Errorf("left out after a Stop = %+v", left)
	}
}

// The gateway that runs out of its own time says so in Diagnostics.
func TestGatewayOutOfTimeIsSaid(t *testing.T) {
	slow, _ := silentPort(t)
	withReverseName(t, "")
	o, store, _ := newLimitsOrchestrator(t)
	o.hostBudget = 300 * time.Millisecond
	if _, err := store.CreateScan("gwoot", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "gwoot")
	gp := &gatewayProbe{}
	o.probeHostAs(context.Background(), "gwoot", "127.0.0.1", []int{slow}, nil, nil, gp)
	if !gp.outOfTime {
		t.Fatal("the gateway's probe didn't record that it ran out of time")
	}
	lines := GatewayLines(&ScanGateway{Address: "192.168.1.1", State: GatewayOutOfTime, Kind: GatewayRouter, Answered: []int{443}})
	if !slices.Contains(lines, gatewayLineOutOfTime) {
		t.Errorf("lines = %q", lines)
	}
	if lines := GatewayLines(&ScanGateway{Address: "192.168.1.1", State: GatewayOutOfTime, Kind: GatewayRouter}); slices.Contains(lines, gatewayLineNoneAnswered) {
		t.Errorf("out of time with nothing found yet says none answered: %q", lines)
	}
}

// An open port nothing judged, on a machine with time left, gets a Not
// listed line that doesn't claim HOPS ran out of time.
func TestOpenPortNothingJudgedIsNotListed(t *testing.T) {
	srv := httptest.NewServer(htmlPage("Page"))
	t.Cleanup(srv.Close)
	o, store, _ := newLimitsOrchestrator(t)
	o.registry.fallback = nil // nothing judges the port
	if _, err := store.CreateScan("net", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "net")
	port := portOf(t, srv.URL)
	o.probeHost(context.Background(), "net", "127.0.0.1", []int{port}, nil, nil)
	left := sinkLeftOut(t, o)
	if len(left) != 1 || left[0].Port != port || left[0].Reason != scanfacts.LeftOutUnjudged {
		t.Fatalf("left out = %+v", left)
	}
	if w := o.Warnings("net"); len(w) != 0 {
		t.Errorf("warnings = %+v", w)
	}
}

// A result that can't be saved is said on the scan's results page, never
// only in the log.
func TestResultNotSavedIsAWarning(t *testing.T) {
	srv := httptest.NewServer(htmlPage("Page"))
	t.Cleanup(srv.Close)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("nosave", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "nosave")
	if _, err := store.db.Exec(`CREATE TRIGGER no_results BEFORE INSERT ON scan_results BEGIN SELECT RAISE(FAIL, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if hit := o.probeHost(context.Background(), "nosave", "127.0.0.1", []int{portOf(t, srv.URL)}, nil, nil); !hit {
		t.Fatal("no hit")
	}
	if w := o.Warnings("nosave"); !hasWarning(w, scanfacts.WarnResultNotSaved) {
		t.Errorf("warnings = %+v, want the not-saved warning", w)
	}
	// The passive results (a device that announces itself) say it too.
	if _, err := store.CreateScan("nosave2", "127.0.0.1", IntensityPassive, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "nosave2")
	o.saveResult("nosave2", &Result{ID: newID(), ScanID: "nosave2", Host: "192.168.1.5", Port: 80, Category: CategoryOther, CurateState: CuratePending})
	if w := o.Warnings("nosave2"); !hasWarning(w, scanfacts.WarnResultNotSaved) {
		t.Errorf("warnings = %+v", w)
	}
}

// A fetch cut short because the caller's own time ran out isn't kept: a
// later caller with time left asks again. Any other failure is kept.
func TestProbeCacheDoesNotKeepCutShortFetches(t *testing.T) {
	var calls atomic.Int32
	fetch := cachedProbeHTTP(func(ctx context.Context, port int, path string, tlsOn bool) (*HTTPSnapshot, error) {
		calls.Add(1)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if path == "/broken" {
			return nil, errors.New("connection reset")
		}
		return &HTTPSnapshot{Status: 200}, nil
	}, func(int) bool { return false })
	gone, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-gone.Done()
	if _, err := fetch(gone, 80, "/login"); err == nil {
		t.Fatal("a fetch with no time left succeeded")
	}
	if s, err := fetch(context.Background(), 80, "/login"); err != nil || s.Status != 200 {
		t.Fatalf("with time left: %v %v", s, err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("fetches = %d, want 2 (asked again)", n)
	}
	fetch(context.Background(), 80, "/login")
	fetch(context.Background(), 80, "/broken")
	fetch(context.Background(), 80, "/broken")
	if n := calls.Load(); n != 3 {
		t.Errorf("fetches = %d, want 3 (a page and a failure are each kept)", n)
	}
}

// The owner's router (OPNsense): its sign-in page on an https port is listed
// although other ports answer and then never reply, and a detector's ports
// that a firewall would swallow are never asked.
func TestGatewaySignInListedBesideSilentPorts(t *testing.T) {
	srv := httptest.NewUnstartedServer(htmlPage("Login | OPNsense"))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	signIn := portOf(t, srv.URL)
	tlsExpectedPorts[signIn] = true
	t.Cleanup(func() { delete(tlsExpectedPorts, signIn) })
	silent, _ := silentPort(t)        // open, never answers
	swallowed, asked := silentPort(t) // a detector's port, not open to the probe
	withReverseName(t, "")

	paths := []string{"/identity", "/web/index.html", "/login", "/api", "/system/status"}
	dets := []Detector{httpFingerprintDetector{id: "test/media", name: "Media", ports: []int{swallowed}, paths: paths, bodyContains: []string{"never"}}}
	o, store, _ := newLimitsOrchestrator(t)
	o.hostBudget = 2 * time.Second
	if _, err := store.CreateScan("gw", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "gw")
	o.probeHostAs(context.Background(), "gw", "127.0.0.1", []int{signIn, silent}, nil, dets, &gatewayProbe{})
	if n := asked.Load(); n != 0 {
		t.Errorf("the detector's closed port was asked %d times", n)
	}
	rows, _ := store.ListResults("gw")
	if len(rows) != 1 || rows[0].Port != signIn || rows[0].SuggestedName != "OPNsense" {
		t.Fatalf("rows = %d, want the sign-in page", len(rows))
	}
	left := sinkLeftOut(t, o)
	if len(left) != 1 || left[0].Port != silent || left[0].Reason == "" {
		t.Fatalf("left out = %+v, want the silent port with a reason", left)
	}
}

// A redirect to the same machine on another port or scheme says so; a
// redirect to another machine keeps its words.
func TestRedirectWordingSameHost(t *testing.T) {
	redirect := func(loc string) *HTTPSnapshot {
		return &HTTPSnapshot{Status: 301, Headers: map[string]string{"location": loc}}
	}
	same := func(target string, port int) scanfacts.LeftOut {
		return scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectSameHost, Target: target, TargetPort: port}
	}
	cases := []struct {
		name     string
		hostname string
		open     []int
		loc      string
		want     scanfacts.LeftOut
	}{
		{"same address, https on an open port", "", []int{80, 443}, "https://192.168.1.10/", same("https://192.168.1.10", 443)},
		{"same address, another open port", "", []int{80, 8443}, "https://192.168.1.10:8443/ui/login?next=secret", same("https://192.168.1.10:8443", 8443)},
		{"the probe's name for it", "deco.lan", []int{80, 443}, "https://DECO.lan/", same("https://DECO.lan", 443)},
		{"same address, a port not found open", "", []int{80}, "https://192.168.1.10:9443/", scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectSameHostClosed, Target: "https://192.168.1.10:9443", TargetPort: 9443}},
		{"same address, no scheme given", "", []int{80, 8443}, "//192.168.1.10:8443/", same("http://192.168.1.10:8443", 8443)},
		{"another address", "", []int{80, 443}, "https://192.168.1.20/", scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirect, Target: "192.168.1.20"}},
		{"another name", "deco.lan", []int{80, 443}, "http://router.lan:8080/x", scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirect, Target: "router.lan:8080"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Probe{Host: "192.168.1.10", Hostname: c.hostname, OpenPorts: c.open, HTTPResponses: map[int]*HTTPSnapshot{80: redirect(c.loc)}}
			var got scanfacts.LeftOut
			for _, h := range (httpFallbackDetector{}).Run(context.Background(), p) {
				if h.Port == 80 && h.LeftOut != nil {
					got = *h.LeftOut
				}
			}
			if got != c.want {
				t.Errorf("why %+v, want %+v", got, c.want)
			}
		})
	}
}
