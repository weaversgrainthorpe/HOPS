package discovery

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

const procRouteHeader = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"

func TestParseProcNetRoute(t *testing.T) {
	cases := []struct {
		name, table, want string
		err               error
	}{
		{
			name: "default route found",
			table: procRouteHeader +
				"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
				"eth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n",
			want: "192.168.1.1",
		},
		{
			name: "no default route",
			table: procRouteHeader +
				"eth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n",
			err: errNoDefaultRoute,
		},
		{name: "an empty table", table: procRouteHeader, err: errNoDefaultRoute},
		{
			name: "several routes: the lowest metric wins, a route that is down or has no gateway is skipped",
			table: procRouteHeader +
				"wlan0\t00000000\t0100000A\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
				"eth1\t00000000\t0101A8C0\t0002\t0\t0\t10\t00000000\t0\t0\t0\n" + // not up
				"eth2\t00000000\t00000000\t0001\t0\t0\t5\t00000000\t0\t0\t0\n" + // no gateway
				"eth0\t00000000\t0102A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
				"eth0\t0000000A\t0102A8C0\t0003\t0\t0\t1\t000000FF\t0\t0\t0\n", // not the default
			want: "192.168.2.1",
		},
	}
	// A table that can't be read is said as that, never as "no default
	// route" (no silent failure).
	for name, table := range map[string]string{
		"no header":   "eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n",
		"empty":       "",
		"short lines": procRouteHeader + "eth0\t00000000\t0101A8C0\n",
		"bad flags":   procRouteHeader + "eth0\t00000000\t0101A8C0\tZZZZ\t0\t0\t100\t00000000\t0\t0\t0\n",
		"bad gateway": procRouteHeader + "eth0\t00000000\t01A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n",
		"bad metric":  procRouteHeader + "eth0\t00000000\t0101A8C0\t0003\t0\t0\tx\t00000000\t0\t0\t0\n",
	} {
		got, err := parseProcNetRoute(strings.NewReader(table))
		if err == nil || errors.Is(err, errNoDefaultRoute) || got != "" {
			t.Errorf("%s: got %q, %v; want an unreadable-table error", name, got, err)
		} else if gatewayProblem(err) != scanfacts.GatewayUnreadable {
			t.Errorf("%s: said as %q", name, gatewayProblem(err))
		}
	}
	// One bad line beside a good default route: the good one is used.
	if got, err := parseProcNetRoute(strings.NewReader(procRouteHeader + "junk\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n")); err != nil || got != "192.168.1.1" {
		t.Errorf("good beside bad: %q, %v", got, err)
	}
	for _, c := range cases {
		got, err := parseProcNetRoute(strings.NewReader(c.table))
		if c.err != nil {
			if !errors.Is(err, c.err) || got != "" {
				t.Errorf("%s: got %q, %v; want %v", c.name, got, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestGatewayPortsOrder(t *testing.T) {
	want := []int{80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000, 8888}
	if !reflect.DeepEqual(gatewayPorts, want) {
		t.Fatalf("gatewayPorts = %v, want %v", gatewayPorts, want)
	}
	// Inside the range: the router ports first, then the scan's own, each once.
	got := gatewayPortsFor(true, []int{22, 80, 8123, 443, 9000})
	if !reflect.DeepEqual(got, append(append([]int(nil), want...), 22, 8123, 9000)) {
		t.Fatalf("merged = %v", got)
	}
	// Outside the range: the router ports alone.
	if got := gatewayPortsFor(false, []int{22, 80, 8123}); !reflect.DeepEqual(got, want) {
		t.Fatalf("outside = %v", got)
	}
	// Every https router port is tried over https.
	for _, p := range []int{443, 8443, 4443, 10443, 444} {
		if !isTLSExpectedPort(p) {
			t.Errorf("port %d isn't tried over https", p)
		}
	}
}

func withGateway(t *testing.T, ip string, err error, docker bool) {
	t.Helper()
	oldF, oldC := findGateway, dockerBridged
	findGateway = func() (string, error) { return ip, err }
	dockerBridged = func() bool { return docker }
	t.Cleanup(func() { findGateway, dockerBridged = oldF, oldC })
}

func TestPlanGateway(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	mk := func(id string) {
		if _, err := store.CreateScan(id, "x", IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
		startRunIn(t, o, id)
	}
	// Each record planned is the one written into the tables.
	written := func(g *scanfacts.Gateway) {
		t.Helper()
		if got := sinkGateway(t, o); got == nil || !reflect.DeepEqual(*got, *g) {
			t.Fatalf("written %+v, planned %+v", got, g)
		}
	}
	// Outside the range: added, first.
	withGateway(t, "192.168.1.1", nil, false)
	mk("out")
	g, hosts := o.planGateway("out", "192.168.5.0/30", IntensityLight, []string{"192.168.5.1", "192.168.5.2"})
	if !reflect.DeepEqual(hosts, []string{"192.168.1.1", "192.168.5.1", "192.168.5.2"}) || g.InRange == nil || gatewayInRange(g) || g.State != GatewayNotChecked || g.Kind != GatewayRouter {
		t.Fatalf("outside: %+v %v", g, hosts)
	}
	written(g)
	// Inside the range: moved first, never twice.
	mk("in")
	g, hosts = o.planGateway("in", "192.168.1.0/30", IntensityLight, []string{"192.168.1.2", "192.168.1.1"})
	if !reflect.DeepEqual(hosts, []string{"192.168.1.1", "192.168.1.2"}) || !gatewayInRange(g) {
		t.Fatalf("inside: %+v %v", g, hosts)
	}
	written(g)
	// Left out with "!": not checked, and said.
	mk("ex")
	g, hosts = o.planGateway("ex", "192.168.1.0/30, !192.168.1.1", IntensityLight, []string{"192.168.1.2"})
	if !reflect.DeepEqual(hosts, []string{"192.168.1.2"}) || g.State != GatewayExcluded || g.InRange != nil {
		t.Fatalf("excluded: %+v %v", g, hosts)
	}
	written(g)
	// Not found: the scan goes on, and the record says why.
	withGateway(t, "", errNoDefaultRoute, false)
	mk("none")
	g, hosts = o.planGateway("none", "192.168.5.1", IntensityLight, []string{"192.168.5.1"})
	if !reflect.DeepEqual(hosts, []string{"192.168.5.1"}) || g.State != GatewayNotFound || g.Problem != scanfacts.GatewayNoRoute ||
		g.Address != "" {
		t.Fatalf("none: %+v %v", g, hosts)
	}
	written(g)
	// Routes that can't be read: said, never a raw error.
	withGateway(t, "", errors.New("open /proc/net/route: permission denied"), false)
	mk("unread")
	g, _ = o.planGateway("unread", "192.168.5.1", IntensityLight, []string{"192.168.5.1"})
	if g.State != GatewayNotFound || g.Problem != scanfacts.GatewayUnreadable {
		t.Fatalf("unreadable: %+v", g)
	}
	written(g)
	// An address HOPS never scans.
	withGateway(t, "169.254.1.1", nil, false)
	mk("ll")
	g, hosts = o.planGateway("ll", "192.168.5.1", IntensityLight, []string{"192.168.5.1"})
	if g.State != GatewayNotFound || g.Problem != scanfacts.GatewayNeverScans || g.Address != "169.254.1.1" || len(hosts) != 1 {
		t.Fatalf("link-local: %+v %v", g, hosts)
	}
	written(g)
	// A scan of this computer only, or a Listen only scan: not looked up,
	// not checked, and said.
	lookups := 0
	findGateway = func() (string, error) { lookups++; return "192.168.1.1", nil }
	mk("lo")
	g, hosts = o.planGateway("lo", "127.0.0.1/30", IntensityLight, []string{"127.0.0.1", "127.0.0.2"})
	if g.State != GatewaySkipped || g.Problem != scanfacts.GatewayLoopback || len(hosts) != 2 || lookups != 0 {
		t.Fatalf("loopback: %+v %v lookups=%d", g, hosts, lookups)
	}
	written(g)
	mk("listen")
	g, hosts = o.planGateway("listen", "192.168.5.0/30", IntensityPassive, []string{"192.168.5.1"})
	if g.State != GatewaySkipped || len(hosts) != 1 || lookups != 0 || g.Problem != scanfacts.GatewayListenOnly {
		t.Fatalf("listen only: %+v %v lookups=%d", g, hosts, lookups)
	}
	written(g)
	if onlyLoopback([]string{"127.0.0.1", "192.168.1.5"}) || !onlyLoopback([]string{"127.0.0.1", "127.8.9.10", "::1"}) || onlyLoopback(nil) {
		t.Fatal("onlyLoopback")
	}

	// A public gateway (a hosted server, a modem in bridge mode) is never
	// contacted or checked; its address is kept only for the words that say
	// so (store's gatewayProblemWords).
	findGateway = func() (string, error) { return "203.0.113.1", nil }
	mk("public")
	g, hosts = o.planGateway("public", "192.168.5.1", IntensityLight, []string{"192.168.5.1"})
	if g.State != GatewaySkipped || g.Problem != scanfacts.GatewayNotHome || g.Address != "203.0.113.1" ||
		!reflect.DeepEqual(hosts, []string{"192.168.5.1"}) {
		t.Fatalf("public: %+v %v", g, hosts)
	}
	written(g)
	if ip, _, _ := o.GatewayToCheck(); ip != "" {
		t.Fatalf("public gateway counted: %q", ip)
	}
	// Home gateways by the file check's rule: RFC 1918 and CGNAT.
	for _, ip := range []string{"10.0.0.1", "172.16.0.1", "100.64.0.1"} {
		findGateway = func() (string, error) { return ip, nil }
		if got, kind, _ := o.GatewayToCheck(); got != ip || kind != GatewayRouter {
			t.Errorf("%s: %q %q", ip, got, kind)
		}
	}

	// The orchestrator's own lookup wins over this computer's.
	withGateway(t, "192.168.1.1", nil, false)
	o.LookUpGatewayWith(NoGateway)
	mk("injected")
	if g, _ = o.planGateway("injected", "192.168.5.1", IntensityLight, []string{"192.168.5.1"}); g.State != GatewayNotFound || g.Problem != scanfacts.GatewayNoRoute {
		t.Fatalf("injected: %+v", g)
	}
}

func TestGatewayDockerLabelling(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	withGateway(t, "172.17.0.1", nil, true)
	if _, err := store.CreateScan("d", "x", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "d")
	g, _ := o.planGateway("d", "192.168.1.0/30", IntensityLight, []string{"192.168.1.1"})
	if g.Kind != GatewayDockerHost || g.Address != "172.17.0.1" || sinkGateway(t, o).Kind != GatewayDockerHost {
		t.Fatalf("docker: %+v", g)
	}
	// Diagnostics' words for such a record, as old scans keep it (read from
	// the old store until the screens move).
	old := &ScanGateway{Address: g.Address, Kind: g.Kind, State: g.State}
	if old.RowNote() != "This computer (Docker host)" {
		t.Fatalf("docker note %q", old.RowNote())
	}
	lines := GatewayLines(old)
	if lines[0] != "HOPS runs in Docker, so it can't see your router as its gateway. Add your router's address to the scan range to include it." {
		t.Fatalf("lines = %q", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, "usually your router") || strings.Contains(strings.ToLower(l), "your router (") {
			t.Errorf("a Docker host is called the router: %q", l)
		}
	}
	// A container on the host's network sees the host's interfaces: its
	// gateway is the router. On its own network it sees only its own.
	if !hostNetworkIn([]string{"lo", "eth0", "docker0"}) || !hostNetworkIn([]string{"lo", "enp3s0", "br-1a2b3c"}) {
		t.Error("host networking not recognised")
	}
	if hostNetworkIn([]string{"lo", "eth0"}) {
		t.Error("a container's own network taken for the host's")
	}
	// Not Docker: the router.
	if (&ScanGateway{Address: "192.168.1.1", Kind: GatewayRouter}).RowNote() != "Your router (this computer's gateway)" {
		t.Fatal("router note")
	}
}

func TestGatewayLines(t *testing.T) {
	cases := []struct {
		name string
		g    ScanGateway
		want []string
	}{
		{"not found", ScanGateway{State: GatewayNotFound, Kind: GatewayRouter, Problem: "This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway)."}, []string{
			"HOPS couldn't find this computer's gateway.",
			"This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway).",
			"To include your router, add its address (for example 192.168.1.1) to the scan range.",
		}},
		{"outside the range, two answered, asked by name", ScanGateway{State: GatewayChecked, Kind: GatewayRouter, Address: "192.168.1.1", Name: "router.example.lan", Answered: []int{80, 443}}, []string{
			"This computer's gateway is 192.168.1.1 (router.example.lan), which is usually your router.",
			"It isn't in the scan range, but HOPS checked it anyway. HOPS tried the ports routers use for their pages: 80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000 and 8888.",
			"For https, HOPS asked for router.example.lan by name first, then by its address.",
			"Ports that answered: 80 and 443. Each web page is in the results; anything else is under Not listed, with why.",
		}},
		{"in the range, none answered", ScanGateway{State: GatewayChecked, Kind: GatewayRouter, Address: "192.168.1.1", InRange: true, Answered: []int{}}, []string{
			"This computer's gateway is 192.168.1.1, which is usually your router.",
			"It is in the scan range. HOPS tried the ports routers use for their pages (80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000 and 8888) as well as the scan's own.",
			"None of these ports answered, so HOPS found no web page on it. Its page may be on another port, or it may not accept connections from this computer.",
		}},
		{"one answered", ScanGateway{State: GatewayChecked, Kind: GatewayRouter, Address: "192.168.1.1", Answered: []int{8443}}, []string{
			"This computer's gateway is 192.168.1.1, which is usually your router.",
			"It isn't in the scan range, but HOPS checked it anyway. HOPS tried the ports routers use for their pages: 80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000 and 8888.",
			"The port that answered: 8443. Each web page is in the results; anything else is under Not listed, with why.",
		}},
		{"left out with !", ScanGateway{State: GatewayExcluded, Kind: GatewayRouter, Address: "192.168.1.1"}, []string{
			"This computer's gateway is 192.168.1.1, which is usually your router.",
			"The scan range leaves it out (with !), so HOPS didn't check it.",
		}},
		{"skipped", ScanGateway{State: GatewaySkipped, Kind: GatewayRouter, Problem: "This scan only covers this computer, so the router wasn't checked."}, []string{
			"This scan only covers this computer, so the router wasn't checked.",
		}},
		{"stopped partway", ScanGateway{State: GatewayStopped, Kind: GatewayRouter, Address: "192.168.1.1", Answered: []int{80}}, []string{
			"This computer's gateway is 192.168.1.1, which is usually your router.",
			"It isn't in the scan range, but HOPS checked it anyway. HOPS tried the ports routers use for their pages: 80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000 and 8888.",
			"The scan stopped while HOPS was checking it, so not every port was tried.",
			"The port that answered: 80. Each web page is in the results; anything else is under Not listed, with why.",
		}},
		{"stopped first", ScanGateway{State: GatewayNotChecked, Kind: GatewayRouter, Address: "192.168.1.1"}, []string{
			"This computer's gateway is 192.168.1.1, which is usually your router.",
			"The scan stopped before HOPS checked it.",
		}},
		{"Docker, not found", ScanGateway{State: GatewayNotFound, Kind: GatewayDockerHost, Problem: "This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway)."}, []string{
			"HOPS couldn't find this computer's gateway.",
			"This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway).",
			"HOPS runs in Docker, so it can't see your router as its gateway. Add your router's address to the scan range to include it.",
		}},
		{"Docker, checked", ScanGateway{State: GatewayChecked, Kind: GatewayDockerHost, Address: "172.17.0.1", Answered: []int{}}, []string{
			"HOPS runs in Docker, so it can't see your router as its gateway. Add your router's address to the scan range to include it.",
			"This computer's gateway is 172.17.0.1: the computer Docker runs on, not your router.",
			"It isn't in the scan range, but HOPS checked it anyway. HOPS tried the ports routers use for their pages: 80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000 and 8888.",
			"None of these ports answered, so HOPS found no web page on it. Its page may be on another port, or it may not accept connections from this computer.",
		}},
	}
	for _, c := range cases {
		if got := GatewayLines(&c.g); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// namedTLSServer is an https server that completes the handshake only when
// asked for name (SNI), as a reverse proxy holding 443 on a router does.
func namedTLSServer(t *testing.T, name string, h http.HandlerFunc) (*httptest.Server, int) {
	t.Helper()
	tmp := httptest.NewTLSServer(h) // only for its test certificate
	cert := tmp.TLS.Certificates[0]
	tmp.Close()
	srv := httptest.NewUnstartedServer(h)
	// No certificate without the name (httptest's StartTLS would add a
	// default one, which a handshake without a name would get).
	srv.Listener = tls.NewListener(srv.Listener, &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hello.ServerName != name {
			return nil, fmt.Errorf("no site for %q", hello.ServerName)
		}
		return &cert, nil
	}})
	srv.Start()
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	// Tried over https, as the router's https ports are.
	tlsExpectedPorts[port] = true
	t.Cleanup(func() { delete(tlsExpectedPorts, port) })
	return srv, port
}

func withReverseName(t *testing.T, name string) {
	t.Helper()
	old := reverseLookup
	reverseLookup = func(context.Context, string) ([]string, error) {
		if name == "" {
			return nil, errors.New("no name")
		}
		return []string{name + "."}, nil
	}
	t.Cleanup(func() { reverseLookup = old })
}

// The gateway's https page is asked for by its reverse-DNS name first: a
// server that refuses the handshake without the name is listed, at its name.
func TestGatewayHTTPSAsksByName(t *testing.T) {
	const name = "router.example.lan"
	var hosts atomic.Value
	_, port := namedTLSServer(t, name, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			hosts.Store(r.Host)
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>OPNsense</title></head><body>sign in</body></html>")
	})
	withReverseName(t, name)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("sni", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "sni")

	// Not the gateway: asked by address only, so the handshake fails and the
	// port is left out with why.
	o.probeHost(context.Background(), "sni", "127.0.0.1", []int{port}, nil, nil)
	if rows, _ := store.ListResults("sni"); len(rows) != 0 {
		t.Fatalf("listed by address: %+v", rows[0])
	}
	left := sinkLeftOut(t, o)
	if len(left) != 1 || left[0].Reason != scanfacts.LeftOutTLS {
		t.Fatalf("left out = %+v", left)
	}

	// The gateway: asked by name, listed at its name.
	if _, err := store.CreateScan("sni2", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "sni2")
	gp := &gatewayProbe{}
	hit, open := o.probeHostAs(context.Background(), "sni2", "127.0.0.1", []int{port}, nil, nil, gp)
	if !hit || !reflect.DeepEqual(open, []int{port}) || gp.name != name {
		t.Fatalf("hit=%v open=%v name=%q", hit, open, gp.name)
	}
	rows, _ := store.ListResults("sni2")
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	if want := fmt.Sprintf("https://%s:%d", name, port); rows[0].SuggestedURL != want {
		t.Errorf("address = %q, want %q", rows[0].SuggestedURL, want)
	}
	if rows[0].SuggestedName != "OPNsense" {
		t.Errorf("name = %q", rows[0].SuggestedName)
	}
	if got, _ := hosts.Load().(string); got != fmt.Sprintf("%s:%d", name, port) {
		t.Errorf("Host header = %q", got)
	}
}

// A server that answers by address and not by name is still listed, at its
// address: the name is tried first, then the address.
func TestGatewayHTTPSFallsBackToAddress(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Host, "router.") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>Router</title></head><body>x</body></html>")
	}))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	tlsExpectedPorts[port] = true
	t.Cleanup(func() { delete(tlsExpectedPorts, port) })
	withReverseName(t, "router.example.lan")
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("fb", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "fb")
	o.probeHostAs(context.Background(), "fb", "127.0.0.1", []int{port}, nil, nil, &gatewayProbe{})
	rows, _ := store.ListResults("fb")
	if len(rows) != 1 || rows[0].SuggestedURL != fmt.Sprintf("https://127.0.0.1:%d", port) || rows[0].SuggestedName != "Router" {
		t.Fatalf("rows = %+v", rows)
	}
}

// withGatewayPorts points the router ports at local test servers.
func withGatewayPorts(t *testing.T, ports ...int) {
	t.Helper()
	old := gatewayPorts
	gatewayPorts = ports
	t.Cleanup(func() { gatewayPorts = old })
}

// notOnlyLoopback lets a whole test scan over loopback addresses check a
// stand-in gateway (a real loopback scan skips it).
func notOnlyLoopback(t *testing.T) {
	t.Helper()
	old := coversOnlyThisComputer
	coversOnlyThisComputer = func([]string) bool { return false }
	t.Cleanup(func() { coversOnlyThisComputer = old })
}

// A whole scan: the gateway outside the range is checked anyway, on the
// router ports only; inside the range it is checked once; left out with "!"
// it isn't.
func TestScanChecksGateway(t *testing.T) {
	var roots atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			roots.Add(1)
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>Home router</title></head><body>x</body></html>")
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	// A second router port with nothing on it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	withGatewayPorts(t, closed, port)
	withGateway(t, "127.0.0.1", nil, false)
	withReverseName(t, "")
	notOnlyLoopback(t)
	// The SNMP sweep (the passive prelude) is recorded, never sent.
	var swept atomic.Value
	oldSweep := snmpSweep
	snmpSweep = func(_ context.Context, hosts []string) ([]snmpResult, error) {
		swept.Store(append([]string(nil), hosts...))
		return nil, nil
	}
	t.Cleanup(func() { snmpSweep = oldSweep })
	sweptHas := func(ip string) bool {
		for _, h := range swept.Load().([]string) {
			if h == ip {
				return true
			}
		}
		return false
	}
	o, store, _ := newLimitsOrchestrator(t)

	// Outside the range: the router ports only (anything else this computer
	// runs on the scan's ports isn't asked of the gateway), and no SNMP or
	// other passive question.
	runLoopbackScan(t, o, store, "outside", "127.0.0.2", IntensityLight)
	if sweptHas("127.0.0.1") || !sweptHas("127.0.0.2") {
		t.Fatalf("SNMP sweep = %v: the gateway outside the range must not be in it", swept.Load())
	}
	g := sinkGateway(t, o)
	if g == nil || g.State != GatewayChecked || g.InRange == nil || *g.InRange || g.Kind != GatewayRouter ||
		g.Address != "127.0.0.1" || !reflect.DeepEqual(g.Ports, []int{port}) {
		t.Fatalf("outside = %+v", g)
	}
	rows, _ := store.ListResults("outside")
	var gwRows []*Result
	for _, r := range rows {
		if r.Host == "127.0.0.1" {
			gwRows = append(gwRows, r)
		}
	}
	if len(gwRows) != 1 || gwRows[0].Port != port {
		t.Fatalf("outside rows = %+v", gwRows)
	}

	// Inside the range: once.
	roots.Store(0)
	runLoopbackScan(t, o, store, "inside", "127.0.0.1", IntensityLight)
	if !sweptHas("127.0.0.1") {
		t.Errorf("inside the range, the gateway is an ordinary address of the scan: SNMP sweep = %v", swept.Load())
	}
	g = sinkGateway(t, o)
	if g == nil || g.State != GatewayChecked || !gatewayInRange(g) {
		t.Fatalf("inside = %+v", g)
	}
	if n := roots.Load(); n != 1 {
		t.Errorf("the gateway's page was asked for %d times, want once", n)
	}
	if sc, _ := store.GetScan("inside"); sc.ProgressTotal != 1 {
		t.Errorf("progress total = %d, want 1", sc.ProgressTotal)
	}

	// Left out with "!".
	roots.Store(0)
	runLoopbackScan(t, o, store, "excluded", "127.0.0.2, !127.0.0.1", IntensityLight)
	g = sinkGateway(t, o)
	if g == nil || g.State != GatewayExcluded || roots.Load() != 0 {
		t.Fatalf("excluded = %+v, asked %d times", g, roots.Load())
	}

	// Deleted with its scan.
	// A real loopback scan (the e2e suite's) never asks the gateway at all.
	coversOnlyThisComputer = onlyLoopback
	roots.Store(0)
	runLoopbackScan(t, o, store, "lo", "127.0.0.2", IntensityLight)
	g = sinkGateway(t, o)
	if g == nil || g.State != GatewaySkipped || g.Problem != scanfacts.GatewayLoopback || roots.Load() != 0 {
		t.Fatalf("loopback = %+v, asked %d times", g, roots.Load())
	}
	// A new scan's start removes the previous one's gateway first: store's
	// TestStartingAScanRemovesThePreviousOneFirst.
}

// Not found: the scan still completes, and Diagnostics says why.
func TestScanWithoutGatewayCompletes(t *testing.T) {
	withGateway(t, "", errNoDefaultRoute, false)
	notOnlyLoopback(t)
	o, store, _ := newLimitsOrchestrator(t)
	runLoopbackScan(t, o, store, "nogw", "127.0.0.2", IntensityLight)
	sc, _ := store.GetScan("nogw")
	if sc.State != StateComplete {
		t.Fatalf("scan = %+v", sc)
	}
	if g := sinkGateway(t, o); g == nil || g.State != GatewayNotFound || g.Problem != scanfacts.GatewayNoRoute {
		t.Fatalf("gateway = %+v", g)
	}
}

// Only a real PTR name is asked for over https or shown: never
// systemd-resolved's made-up "_gateway" and the like.
func TestGatewayNameFilter(t *testing.T) {
	for name, want := range map[string]bool{
		"router.example.lan": true, "opnsense": true, "fw-1.home.arpa": true, "OPNsense.LAN": true,
		"_gateway": false, "_outbound": false, "_localdnsstub": false, "_localdnsproxy": false,
		"_GATEWAY": false, "_srv.router.lan": false, "my_router.lan": false, "-router.lan": false,
		"router-.lan": false, "router..lan": false, "": false, "192.168.1.1": false, "::1": false,
		strings.Repeat("a", 64) + ".lan": false, "router.lan/x": false, "router lan": false,
	} {
		if got := gatewayNameUsable(name); got != want {
			t.Errorf("%q: usable = %v, want %v", name, got, want)
		}
	}
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"_gateway."}, ""},
		{[]string{"_gateway.", "router.example.lan."}, "router.example.lan"},
		{nil, ""},
	} {
		old := reverseLookup
		reverseLookup = func(context.Context, string) ([]string, error) { return c.names, nil }
		got := gatewayName(context.Background(), "192.168.1.1")
		reverseLookup = old
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.names, got, c.want)
		}
	}
}

// With systemd-resolved's "_gateway" as the only name, the gateway is asked
// by address only and no row or record carries "_gateway".
func TestGatewayMadeUpNameNeverUsed(t *testing.T) {
	var hosts atomic.Value
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts.Store(r.Host)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>Router</title></head><body>x</body></html>")
	}))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	tlsExpectedPorts[port] = true
	t.Cleanup(func() { delete(tlsExpectedPorts, port) })
	withReverseName(t, "_gateway")
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("mu", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "mu")
	gp := &gatewayProbe{}
	o.probeHostAs(context.Background(), "mu", "127.0.0.1", []int{port}, nil, nil, gp)
	if gp.name != "" {
		t.Fatalf("name = %q", gp.name)
	}
	rows, _ := store.ListResults("mu")
	if len(rows) != 1 || rows[0].Hostname != "" || strings.Contains(rows[0].SuggestedURL, "_gateway") || strings.Contains(rows[0].SuggestedName, "_gateway") {
		t.Fatalf("rows = %+v", rows)
	}
	if h, _ := hosts.Load().(string); strings.Contains(h, "_gateway") {
		t.Fatalf("asked for %q", h)
	}
}

// A page asked for by name that redirects to an absolute address on that
// name (same port) is followed once, as a relative one is.
func TestGatewayRedirectToItsNameFollowed(t *testing.T) {
	const name = "router.example.lan"
	var port int
	_, port = namedTLSServer(t, name, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, fmt.Sprintf("https://%s:%d/ui/", name, port), http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>OPNsense</title></head><body>sign in</body></html>")
	})
	withReverseName(t, name)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("rd", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "rd")
	o.probeHostAs(context.Background(), "rd", "127.0.0.1", []int{port}, nil, nil, &gatewayProbe{})
	rows, _ := store.ListResults("rd")
	if len(rows) != 1 || rows[0].SuggestedName != "OPNsense" {
		left := sinkLeftOut(t, o)
		t.Fatalf("rows = %+v, left out = %+v", rows, left)
	}
}
