package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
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
	dets := []Detector{httpFingerprintDetector{id: "test/x", name: "X", ports: []int{fast}, paths: []string{"/a"}, bodyContains: []string{"never"}}}
	hit, open := o.probeHostAs(context.Background(), "oot", "127.0.0.1", []int{fast, slow1, slow2}, nil, dets, nil)
	if !hit || !slices.Equal(open, []int{fast, slow1, slow2}) {
		t.Fatalf("hit=%v open=%v", hit, open)
	}
	rows, _ := store.ListResults("oot")
	if len(rows) != 1 || rows[0].Port != fast || rows[0].SuggestedName != "Fast page" {
		t.Fatalf("rows = %+v, want the fast page", rows)
	}
	left, _ := store.ListLeftOut("oot")
	reasons := map[int]string{}
	for _, l := range left {
		reasons[l.Port] = l.Reason
	}
	for _, p := range []int{slow1, slow2} {
		if reasons[p] != leftOutHostOutOfTime {
			t.Errorf("port %d: reason %q, want %q", p, reasons[p], leftOutHostOutOfTime)
		}
	}
	if len(left) != 2 {
		t.Errorf("left out = %+v", left)
	}
	if w := o.Warnings("oot"); !slices.Contains(w, warnHostOutOfTime) {
		t.Errorf("warnings = %q, want the out-of-time warning", w)
	}

	// A machine checked in time has no such warning.
	if _, err := store.CreateScan("intime", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	o.hostBudget = 0
	o.probeHost(context.Background(), "intime", "127.0.0.1", []int{fast}, nil, nil)
	if w := o.Warnings("intime"); len(w) != 0 {
		t.Errorf("warnings = %q", w)
	}
}

// A whole-scan stop (the user's Stop) is said by the scan itself, not as a
// machine that ran out of time.
func TestScanStopIsNotOutOfTime(t *testing.T) {
	srv := httptest.NewServer(htmlPage("Page"))
	t.Cleanup(srv.Close)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("stop", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o.probeHost(ctx, "stop", "127.0.0.1", []int{portOf(t, srv.URL)}, nil, nil)
	if w := o.Warnings("stop"); len(w) != 0 {
		t.Errorf("warnings = %q", w)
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
	o.probeHostAs(context.Background(), "gw", "127.0.0.1", []int{signIn, silent}, nil, dets, &gatewayProbe{})
	if n := asked.Load(); n != 0 {
		t.Errorf("the detector's closed port was asked %d times", n)
	}
	rows, _ := store.ListResults("gw")
	if len(rows) != 1 || rows[0].Port != signIn || rows[0].SuggestedName != "OPNsense" {
		t.Fatalf("rows = %d, want the sign-in page", len(rows))
	}
	left, _ := store.ListLeftOut("gw")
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
	cases := []struct {
		name     string
		hostname string
		open     []int
		loc      string
		want     string
	}{
		{"same address, https on an open port", "", []int{80, 443}, "https://192.168.1.10/", "Sends visitors to https://192.168.1.10 (port 443), which HOPS checks on its own."},
		{"same address, another open port", "", []int{80, 8443}, "https://192.168.1.10:8443/ui/login?next=secret", "Sends visitors to https://192.168.1.10:8443 (port 8443), which HOPS checks on its own."},
		{"the probe's name for it", "deco.lan", []int{80, 443}, "https://DECO.lan/", "Sends visitors to https://DECO.lan (port 443), which HOPS checks on its own."},
		{"same address, a port not found open", "", []int{80}, "https://192.168.1.10:9443/", "Sends visitors to https://192.168.1.10:9443 (port 9443), which this scan didn't find open."},
		{"another address", "", []int{80, 443}, "https://192.168.1.20/", "Sends visitors to 192.168.1.20. HOPS doesn't open pages on another address."},
		{"another name", "deco.lan", []int{80, 443}, "http://router.lan:8080/x", "Sends visitors to router.lan:8080. HOPS doesn't open pages on another address."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Probe{Host: "192.168.1.10", Hostname: c.hostname, OpenPorts: c.open, HTTPResponses: map[int]*HTTPSnapshot{80: redirect(c.loc)}}
			var got string
			for _, h := range (httpFallbackDetector{}).Run(context.Background(), p) {
				if h.Port == 80 {
					got = h.LeftOut
				}
			}
			if got != c.want {
				t.Errorf("reason %q, want %q", got, c.want)
			}
		})
	}
}
