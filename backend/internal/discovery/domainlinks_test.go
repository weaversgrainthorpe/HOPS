package discovery

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Task 138: Your domain. Every test site is a local test server on
// 127.0.0.1, every name is answered by a fake DNS server: nothing on the
// network is contacted.

func TestDomainCandidate(t *testing.T) {
	cases := []struct {
		hostname, domain, want string
	}{
		{"Proxmox.internal", "example.com", "proxmox.example.com"},
		{"NAS-01.home.lan", "example.com", "nas-01.example.com"}, // a name of several parts: only its first
		{"media.internal.", "lab.example.org", "media.lab.example.org"},
		{"printer", "example.com", "printer.example.com"},
		{"", "example.com", ""},               // no name: no link to try
		{"proxmox.internal", "", ""},          // no domain: off
		{"192.0.2.5", "example.com", ""},      // an address is not a name
		{"Living Room TV", "example.com", ""}, // a device's display name is not a host name
		{"-bad.internal", "example.com", ""},
	}
	for _, c := range cases {
		got, ok := domainCandidate(c.hostname, c.domain)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("domainCandidate(%q, %q) = %q, %v; want %q", c.hostname, c.domain, got, ok, c.want)
		}
	}
}

// domainSites points each name's link at a local https test server (by
// name → its port), and answers the names on the fake DNS server.
func domainSites(t *testing.T, answers map[string][]string, sites map[string]http.Handler, failDNS ...string) {
	t.Helper()
	ports := map[string]int{}
	for name, h := range sites {
		srv := httptest.NewTLSServer(h)
		t.Cleanup(srv.Close)
		ports[name] = srv.Listener.Addr().(*net.TCPAddr).Port
	}
	closed := closedPort(t)
	old := domainLinkURL
	domainLinkURL = func(name string) string {
		p, ok := ports[name]
		if !ok {
			p = closed
		}
		return fmt.Sprintf("https://%s:%d/", name, p)
	}
	t.Cleanup(func() { domainLinkURL = old })
	withFakeFileDNS(t, answers, failDNS...)
}

func bodyPage(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, body)
	}
}

// checkRow is c.check for a row at host:8006 whose link by address is addr.
func checkRow(c *domainChecker, ctx context.Context, host, hostname, det, addr string) *DomainCheck {
	return c.check(ctx, &Result{Host: host, Port: 8006, SuggestedURL: addr}, hostname, det)
}

var testDomainDets = []Detector{
	httpFingerprintDetector{id: "test/prox", name: "Prox app", ports: []int{8006}, bodyContains: []string{"ProxApp"}},
	httpFingerprintDetector{id: "test/media", name: "Media app", ports: []int{32400}, paths: []string{"/identity"}, bodyContains: []string{"MediaContainer"}},
	httpFingerprintDetector{id: "test/other", name: "Other app", ports: []int{9000}, bodyContains: []string{"OtherApp"}},
}

// Each outcome, through the file check's fetch rules.
func TestDomainCheckOutcomes(t *testing.T) {
	mediaMux := http.NewServeMux()
	mediaMux.HandleFunc("/identity", bodyPage(`<MediaContainer machineIdentifier="x"/>`))
	mediaMux.HandleFunc("/", bodyPage("<html><title>Loading</title></html>"))
	domainSites(t, map[string][]string{
		"prox.example.com":    {"127.0.0.1"},
		"media.example.com":   {"127.0.0.1"},
		"apps.example.com":    {"127.0.0.1"},
		"titled.example.com":  {"127.0.0.1"},
		"broken.example.com":  {"127.0.0.1"},
		"closed.example.com":  {"127.0.0.1"}, // resolves, nothing listens
		"faraway.example.com": {"203.0.113.5"},
	}, map[string]http.Handler{
		"prox.example.com":   bodyPage("<html>ProxApp</html>"),
		"media.example.com":  mediaMux,
		"apps.example.com":   bodyPage("<html>OtherApp</html>"),
		"titled.example.com": bodyPage("<html><title>Family Photos</title></html>"),
		"broken.example.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }),
	})
	c := newDomainChecker("example.com", testDomainDets, nil)
	ctx := context.Background()
	cases := []struct {
		host, hostname, det string
		outcome, app        string
	}{
		{"192.0.2.1", "Prox.internal", "test/prox", DomainSame, ""},
		{"192.0.2.2", "media.lan", "test/media", DomainSame, ""}, // found on the detector's own extra path
		{"192.0.2.3", "apps.internal", "test/prox", DomainDifferent, "Other app"},
		{"192.0.2.4", "titled.internal", "test/prox", DomainDifferent, "Family Photos"},
		{"192.0.2.5", "broken.internal", "test/prox", DomainDifferent, "an error page, code 502"},
		{"192.0.2.6", "nosuch.internal", "test/prox", DomainNoAnswer, ""}, // the name doesn't exist
		{"192.0.2.7", "closed.internal", "test/prox", DomainNoAnswer, ""}, // a connection failure, not another app
		{"192.0.2.8", "faraway.internal", "test/prox", DomainOutside, ""},
	}
	for _, cs := range cases {
		addr := "https://" + cs.host + ":8006/"
		dc := checkRow(c, ctx, cs.host, cs.hostname, cs.det, addr)
		if dc == nil {
			t.Fatalf("%s: no check", cs.hostname)
		}
		if dc.Outcome != cs.outcome || dc.App != cs.app {
			t.Errorf("%s: outcome %q (app %q, why %q), want %q (app %q)", cs.hostname, dc.Outcome, dc.App, dc.Why, cs.outcome, cs.app)
		}
		if dc.AddressURL != addr {
			t.Errorf("%s: address link %q not kept", cs.hostname, dc.AddressURL)
		}
		if want, _ := domainCandidate(cs.hostname, "example.com"); dc.Name != want {
			t.Errorf("%s: name %q, want %q", cs.hostname, dc.Name, want)
		}
		if cs.outcome == DomainNoAnswer && dc.Why == "" {
			t.Errorf("%s: no answer without why", cs.hostname)
		}
	}

	// The scan's time ran out, or it was stopped: "not checked", never "no answer".
	limit, cancel := context.WithCancelCause(context.Background())
	cancel(errScanTimeLimit)
	if dc := checkRow(c, limit, "192.0.2.9", "late.internal", "test/prox", "https://192.0.2.9:8006/"); dc == nil || dc.Outcome != DomainOutOfTime {
		t.Errorf("out of time: %+v", dc)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if dc := checkRow(c, stopped, "192.0.2.10", "later.internal", "test/prox", "https://192.0.2.10:8006/"); dc == nil || dc.Outcome != DomainStopped {
		t.Errorf("stopped: %+v", dc)
	}

	// Nothing to try: no name, no domain, or a row no detector named.
	if dc := checkRow(c, ctx, "192.0.2.11", "", "test/prox", "x"); dc != nil {
		t.Errorf("no name: %+v", dc)
	}
	// A row the fallback found: no app to compare, so not tried, and said.
	if dc := checkRow(c, ctx, "192.0.2.12", "prox.internal", "core/http-fallback", "x"); dc == nil || dc.Outcome != DomainNotTried || dc.Name != "prox.example.com" {
		t.Errorf("no detector to compare: %+v", dc)
	}
	if dc := checkRow(newDomainChecker("", testDomainDets, nil), ctx, "192.0.2.1", "prox.internal", "test/prox", "x"); dc != nil {
		t.Errorf("no domain: %+v", dc)
	}
}

// The no-merge guard: two machines running the same app each keep their OWN
// link, and a name two addresses share is used for neither.
func TestDomainCheckNeverMergesMachines(t *testing.T) {
	domainSites(t, map[string][]string{
		"alpha.example.com": {"127.0.0.1"},
		"beta.example.com":  {"127.0.0.1"},
		"twin.example.com":  {"127.0.0.1"},
	}, map[string]http.Handler{
		"alpha.example.com": bodyPage("ProxApp"),
		"beta.example.com":  bodyPage("ProxApp"),
		"twin.example.com":  bodyPage("ProxApp"),
	})
	ctx := context.Background()
	c := newDomainChecker("example.com", testDomainDets, map[string]string{
		"192.0.2.20": "alpha.internal", "192.0.2.21": "beta.internal",
		"192.0.2.30": "twin.internal", "192.0.2.31": "twin.lan", // the same first part
	})
	a := &Result{Host: "192.0.2.20", SuggestedURL: "https://192.0.2.20:8006/"}
	b := &Result{Host: "192.0.2.21", SuggestedURL: "https://192.0.2.21:8006/"}
	c.apply(ctx, testDomainDets[0], "alpha.internal", a)
	c.apply(ctx, testDomainDets[0], "beta.internal", b)
	if a.SuggestedURL != domainLinkURL("alpha.example.com") || b.SuggestedURL != domainLinkURL("beta.example.com") {
		t.Fatalf("links %q and %q: each machine must get its own name's link", a.SuggestedURL, b.SuggestedURL)
	}
	if a.DomainCheck.AddressURL != "https://192.0.2.20:8006/" || b.DomainCheck.AddressURL != "https://192.0.2.21:8006/" {
		t.Errorf("address links not kept: %+v %+v", a.DomainCheck, b.DomainCheck)
	}
	for _, host := range []string{"192.0.2.30", "192.0.2.31"} {
		r := &Result{Host: host, SuggestedURL: "https://" + host + ":8006/"}
		c.apply(ctx, testDomainDets[0], "twin.internal", r)
		if r.DomainCheck == nil || r.DomainCheck.Outcome != DomainShared || r.SuggestedURL != "https://"+host+":8006/" {
			t.Errorf("%s: %+v, url %q; want shared, the address link", host, r.DomainCheck, r.SuggestedURL)
		}
	}
	// A name met at two addresses only during the scan (not known before it):
	// the second never takes the first's link.
	late := newDomainChecker("example.com", testDomainDets, nil)
	first := &Result{Host: "192.0.2.40", SuggestedURL: "https://192.0.2.40:8006/"}
	second := &Result{Host: "192.0.2.41", SuggestedURL: "https://192.0.2.41:8006/"}
	late.apply(ctx, testDomainDets[0], "alpha.internal", first)
	late.apply(ctx, testDomainDets[0], "alpha.lan", second)
	if second.SuggestedURL != "https://192.0.2.41:8006/" || second.DomainCheck.Outcome != DomainShared {
		t.Errorf("second machine with the same name: %+v, url %q", second.DomainCheck, second.SuggestedURL)
	}
	// A row the fallback found (no app to compare) is marked not tried and keeps
	// its address; a link already by name is left alone.
	fb := &Result{Host: "192.0.2.50", SuggestedURL: "https://192.0.2.50:8006/"}
	c.apply(ctx, httpFallbackDetector{}, "gamma.internal", fb)
	if fb.DomainCheck == nil || fb.DomainCheck.Outcome != DomainNotTried || fb.SuggestedURL != "https://192.0.2.50:8006/" {
		t.Errorf("fallback row: %+v, url %q", fb.DomainCheck, fb.SuggestedURL)
	}
	named := &Result{Host: "192.0.2.20", SuggestedURL: "https://router.internal/"}
	c.apply(ctx, testDomainDets[0], "alpha.internal", named)
	if named.DomainCheck != nil {
		t.Errorf("tried a link already by name: %+v", named.DomainCheck)
	}
}

// Through a real probe of a machine: the row is saved with the name's link,
// its outcome, and the address link kept, and reads back the same.
func TestProbeUsesDomainLinkForTheSameApp(t *testing.T) {
	addr := httptest.NewServer(bodyPage("<html>ProxApp</html>"))
	t.Cleanup(addr.Close)
	port := portOf(t, addr.URL)
	domainSites(t, map[string][]string{"lab-pve.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"lab-pve.example.com": bodyPage("<html>ProxApp</html>")})
	dets := []Detector{httpFingerprintDetector{id: "test/prox", name: "Prox app", ports: []int{port}, bodyContains: []string{"ProxApp"}, confidence: ConfidenceHigh}}

	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("dom", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	hints := newPassiveHints()
	hints.putHostname("127.0.0.1", "Lab-PVE.internal")
	o.setDomainChecker("dom", newDomainChecker("example.com", dets, hints.hostnames()))
	o.probeHost(context.Background(), "dom", "127.0.0.1", []int{port}, hints, dets)

	rows, err := store.ListResults("dom")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	r := rows[0]
	if r.DomainCheck == nil || r.DomainCheck.Outcome != DomainSame || r.DomainCheck.Name != "lab-pve.example.com" {
		t.Fatalf("domain check = %+v", r.DomainCheck)
	}
	if r.SuggestedURL != domainLinkURL("lab-pve.example.com") {
		t.Errorf("link %q, want the name's", r.SuggestedURL)
	}
	if !strings.HasPrefix(r.DomainCheck.AddressURL, "http://127.0.0.1:") {
		t.Errorf("address link %q not kept", r.DomainCheck.AddressURL)
	}
	got, err := store.GetResult("dom", r.ID)
	if err != nil || got.DomainCheck == nil || *got.DomainCheck != *r.DomainCheck {
		t.Errorf("GetResult: %+v, %v", got, err)
	}
}

// A row without a check reads back without one; a stored check HOPS can't
// read is said (unreadable), never dropped.
func TestDomainCheckStored(t *testing.T) {
	_, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("s", "192.0.2.0/24", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	plain := &Result{ID: "plain", ScanID: "s", Host: "192.0.2.1", Port: 80, DetectorID: "x", Confidence: ConfidenceLow,
		SuggestedName: "x", SuggestedURL: "http://192.0.2.1/", CurateState: CuratePending}
	if err := store.InsertResult(plain); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetResult("s", "plain"); got == nil || got.DomainCheck != nil {
		t.Fatalf("plain row: %+v", got)
	}
	if _, err := store.db.Exec(`UPDATE scan_results SET domain_check = '{not json' WHERE id = 'plain'`); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetResult("s", "plain"); got == nil || got.DomainCheck == nil || got.DomainCheck.Outcome != DomainUnreadable {
		t.Fatalf("unreadable row: %+v", got)
	}
}

// A machine with a name whose page no detector names (the generic fallback's
// row): with a domain set, the row says it wasn't tried; nothing is fetched
// at the name.
func TestProbeFallbackRowSaysNotTried(t *testing.T) {
	addr := httptest.NewServer(bodyPage("<html><title>Family Photos</title></html>"))
	t.Cleanup(addr.Close)
	port := portOf(t, addr.URL)
	dns := withFakeFileDNS(t, map[string][]string{"photos.example.com": {"127.0.0.1"}})

	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("fb", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	hints := newPassiveHints()
	hints.putHostname("127.0.0.1", "photos.internal")
	o.setDomainChecker("fb", newDomainChecker("example.com", nil, hints.hostnames()))
	o.probeHost(context.Background(), "fb", "127.0.0.1", []int{port}, hints, nil)

	rows, err := store.ListResults("fb")
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if dc := rows[0].DomainCheck; dc == nil || dc.Outcome != DomainNotTried || dc.Name != "photos.example.com" {
		t.Fatalf("domain check = %+v", dc)
	}
	if !strings.HasPrefix(rows[0].SuggestedURL, "http://127.0.0.1:") {
		t.Errorf("link %q, want the address", rows[0].SuggestedURL)
	}
	if len(dns.asked) != 0 {
		t.Errorf("looked up %v for a row it didn't try", dns.asked)
	}
}

// I1, I2: a name the DNS server failed on says why (never the same as a name
// that doesn't exist), and a redirect HOPS doesn't follow (a sign-in service on
// another name) is said as one, never as "a different app".
func TestDomainCheckSaysWhyAndRedirects(t *testing.T) {
	domainSites(t, map[string][]string{
		"guarded.example.com": {"127.0.0.1"},
		"auth.example.com":    {"127.0.0.1"},
	}, map[string]http.Handler{
		"guarded.example.com": http.RedirectHandler("https://auth.example.com/login?rd=x", http.StatusFound),
	}, "dnsfail.example.com")
	c := newDomainChecker("example.com", testDomainDets, nil)
	ctx := context.Background()

	failed := checkRow(c, ctx, "192.0.2.60", "dnsfail.internal", "test/prox", "https://192.0.2.60:8006/")
	missing := checkRow(c, ctx, "192.0.2.61", "missing.internal", "test/prox", "https://192.0.2.61:8006/")
	if failed.Outcome != DomainNoAnswer || missing.Outcome != DomainNoAnswer {
		t.Fatalf("outcomes %q, %q", failed.Outcome, missing.Outcome)
	}
	if !strings.Contains(failed.Why, "couldn't look the name up") || !strings.Contains(missing.Why, "doesn't exist") {
		t.Errorf("a DNS failure (%q) must say why, apart from a missing name (%q)", failed.Why, missing.Why)
	}

	red := checkRow(c, ctx, "192.0.2.62", "guarded.internal", "test/prox", "https://192.0.2.62:8006/")
	if red.Outcome != DomainRedirect || red.Target != "auth.example.com" || red.App != "" {
		t.Errorf("redirect: %+v", red)
	}
}

// M2: one machine whose app answers on two ports: only the first row takes the
// name's link; the other keeps its address and says which port has it.
// M5: many rows asking for the same name at once fetch it once.
func TestDomainCheckOneLinkPerMachine(t *testing.T) {
	var hits atomic.Int64
	domainSites(t, map[string][]string{"multi.example.com": {"127.0.0.1"}}, map[string]http.Handler{
		"multi.example.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			bodyPage("ProxApp")(w, r)
		}),
	})
	c := newDomainChecker("example.com", testDomainDets, nil)
	ctx := context.Background()
	var wg sync.WaitGroup
	rows := make([]*Result, 20)
	for i := range rows {
		rows[i] = &Result{Host: "192.0.2.70", Port: 9000 + i, SuggestedURL: fmt.Sprintf("https://192.0.2.70:%d/", 9000+i)}
		wg.Go(func() { c.apply(ctx, testDomainDets[0], "multi.internal", rows[i]) })
	}
	wg.Wait()
	same, used := 0, 0
	var samePort int
	for _, r := range rows {
		switch r.DomainCheck.Outcome {
		case DomainSame:
			same++
			samePort = r.Port
		case DomainUsedByPort:
			used++
		}
	}
	if same != 1 || used != len(rows)-1 {
		t.Fatalf("same %d, used by another port %d", same, used)
	}
	for _, r := range rows {
		if r.DomainCheck.Outcome == DomainUsedByPort && (r.DomainCheck.Port != samePort || r.SuggestedURL != r.DomainCheck.AddressURL) {
			t.Errorf("row %d: %+v, url %q", r.Port, r.DomainCheck, r.SuggestedURL)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("the name was fetched %d times, want once", n)
	}
}

// M5: a name with a public and a home address is only dialled at home.
func TestDomainCheckDialsOnlyHomeAddresses(t *testing.T) {
	domainSites(t, map[string][]string{"mixed.example.com": {"203.0.113.5", "127.0.0.1"}},
		map[string]http.Handler{"mixed.example.com": bodyPage("ProxApp")})
	c := newDomainChecker("example.com", testDomainDets, nil)
	start := time.Now()
	dc := checkRow(c, context.Background(), "192.0.2.80", "mixed.internal", "test/prox", "https://192.0.2.80:8006/")
	if dc.Outcome != DomainSame {
		t.Fatalf("outcome %+v", dc)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v: it waited on the public address", d)
	}
}

// M1: a name met at a second address only after the first's row was saved:
// at the scan's end the first row goes back to its address, said as shared.
func TestDomainCheckRevisesLateSharedName(t *testing.T) {
	domainSites(t, map[string][]string{"late.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"late.example.com": bodyPage("ProxApp")})
	_, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("ls", "192.0.2.0/24", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	c := newDomainChecker("example.com", testDomainDets, nil)
	ctx := context.Background()
	mk := func(id, host string) *Result {
		return &Result{ID: id, ScanID: "ls", Host: host, Port: 8006, DetectorID: "test/prox", Confidence: ConfidenceHigh,
			SuggestedName: "Prox", SuggestedURL: "https://" + host + ":8006/", CurateState: CuratePending}
	}
	first, second := mk("first", "192.0.2.90"), mk("second", "192.0.2.91")
	c.apply(ctx, testDomainDets[0], "late.internal", first)
	if first.DomainCheck.Outcome != DomainSame {
		t.Fatalf("first: %+v", first.DomainCheck)
	}
	if err := store.InsertResult(first); err != nil {
		t.Fatal(err)
	}
	c.apply(ctx, testDomainDets[0], "late.lan", second)
	if err := store.InsertResult(second); err != nil {
		t.Fatal(err)
	}
	if failed, added := c.revise(store, "ls"); failed != 0 || added != 0 {
		t.Fatalf("%d not corrected, %d already tiles", failed, added)
	}
	for _, id := range []string{"first", "second"} {
		got, err := store.GetResult("ls", id)
		if err != nil {
			t.Fatal(err)
		}
		if got.DomainCheck.Outcome != DomainShared || got.SuggestedURL != got.DomainCheck.AddressURL {
			t.Errorf("%s: %+v, url %q; want shared, its address", id, got.DomainCheck, got.SuggestedURL)
		}
	}
}

// I3: a named device that only announced itself (no detector named it) says
// it wasn't tried; a scan keeps the domain it was started with.
func TestPassiveNamedRowSaysNotTried(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScanWithDomain("ps", "192.0.2.0/24", IntensityPassive, "", "example.com", 0); err != nil {
		t.Fatal(err)
	}
	if sc, _ := store.GetScan("ps"); sc == nil || sc.DomainLinks != "example.com" {
		t.Fatalf("scan's domain not recorded: %+v", sc)
	}
	hints := newPassiveHints()
	hints.putHostname("192.0.2.95", "Printer.internal")
	hints.putMDNS("192.0.2.95", mdnsInstance{Instance: "Office printer", Service: "_http._tcp.local.", Host: "192.0.2.95", Port: 80})
	o.setDomainChecker("ps", newDomainChecker("example.com", nil, hints.hostnames()))
	o.emitPassiveResults("ps", "192.0.2.95", hints)
	rows, err := store.ListResults("ps")
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	for _, r := range rows {
		if byAddress(r) && (r.DomainCheck == nil || r.DomainCheck.Outcome != DomainNotTried || r.DomainCheck.Name != "printer.example.com") {
			t.Errorf("row %s (%s): %+v", r.DetectorID, r.SuggestedURL, r.DomainCheck)
		}
	}
}

// R1: a row already added as a tile when its name turns out shared keeps its
// link (the tile has it) and its count, and its line says so.
func TestDomainCheckLateSharedTileIsSaid(t *testing.T) {
	domainSites(t, map[string][]string{"tiled.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"tiled.example.com": bodyPage("ProxApp")})
	_, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("lt", "192.0.2.0/24", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	c := newDomainChecker("example.com", testDomainDets, nil)
	ctx := context.Background()
	first := &Result{ID: "tile", ScanID: "lt", Host: "192.0.2.100", Port: 8006, DetectorID: "test/prox", Confidence: ConfidenceHigh,
		SuggestedName: "Prox", SuggestedURL: "https://192.0.2.100:8006/", CurateState: CuratePending}
	c.apply(ctx, testDomainDets[0], "tiled.internal", first)
	first.CurateState = CuratePromoted // added as a tile while the scan ran
	if err := store.InsertResult(first); err != nil {
		t.Fatal(err)
	}
	c.apply(ctx, testDomainDets[0], "tiled.lan", &Result{Host: "192.0.2.101", Port: 8006, SuggestedURL: "https://192.0.2.101:8006/"})
	failed, added := c.revise(store, "lt")
	if failed != 0 || added != 1 {
		t.Fatalf("failed %d, added %d; want 0, 1", failed, added)
	}
	got, err := store.GetResult("lt", "tile")
	if err != nil {
		t.Fatal(err)
	}
	if got.DomainCheck.Outcome != DomainSharedLate || got.SuggestedURL != domainLinkURL("tiled.example.com") {
		t.Errorf("tile's row: %+v, url %q", got.DomainCheck, got.SuggestedURL)
	}
	if c.counts[DomainSame] != 1 {
		t.Errorf("counts %v: the tile's row must keep its count", c.counts)
	}
}

// Task 161 (M7): a tile's row that couldn't be marked as shared is named,
// for the scan's warning, never only in the log.
func TestDomainCheckLateSharedUnmarkedNamed(t *testing.T) {
	domainSites(t, map[string][]string{"tiled.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"tiled.example.com": bodyPage("ProxApp")})
	_, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("lu", "192.0.2.0/24", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	c := newDomainChecker("example.com", testDomainDets, nil)
	ctx := context.Background()
	first := &Result{ID: "tile", ScanID: "lu", Host: "192.0.2.100", Port: 8006, DetectorID: "test/prox", Confidence: ConfidenceHigh,
		SuggestedName: "Prox", SuggestedURL: "https://192.0.2.100:8006/", CurateState: CuratePending,
		CurateOverrides: map[string]interface{}{"name": "Proxmox (main)"}}
	c.apply(ctx, testDomainDets[0], "tiled.internal", first)
	first.CurateState = CuratePromoted
	if err := store.InsertResult(first); err != nil {
		t.Fatal(err)
	}
	c.apply(ctx, testDomainDets[0], "tiled.lan", &Result{Host: "192.0.2.101", Port: 8006, SuggestedURL: "https://192.0.2.101:8006/"})
	if _, err := store.db.Exec(`CREATE TRIGGER no_mark BEFORE UPDATE OF domain_check ON scan_results BEGIN SELECT RAISE(FAIL, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	// Fix round (M-e): named as the tile is (the name typed before Add), and said as a scan warning.
	if _, added := c.revise(store, "lu"); added != 1 || len(c.unmarked) != 1 || c.unmarked[0] != "Proxmox (main)" {
		t.Fatalf("added %d, unmarked %q", added, c.unmarked)
	}
	if w := unmarkedWarnings(c.unmarked); len(w) != 1 || w[0] != (scanfacts.Warning{Kind: scanfacts.WarnTileNotMarked, Subject: "Proxmox (main)"}) {
		t.Errorf("warning = %+v, want the tile-not-marked warning naming the tile", w)
	}
}

// Task 140: a scan tries links on its OWN domain (typed for it on the New
// scan page), never on the remembered value in the settings. A scan with
// none tries none, whatever is remembered; a recorded value HOPS can't use
// is said, never quietly dropped.
func TestScanUsesItsOwnDomain(t *testing.T) {
	o, store, svc := newLimitsOrchestrator(t)
	if err := svc.Set(settings.KeyDiscoveryDomain, "remembered.example.org"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateScanWithDomain("own", "192.0.2.0/24", IntensityLight, "", "example.com", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateScan("none", "192.0.2.0/24", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateScanWithDomain("bad", "192.0.2.0/24", IntensityLight, "", "https://example.com", 0); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"own": "example.com", "none": "", "bad": ""} {
		sc, err := store.GetScan(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := o.scanDomain(id, sc); got != want {
			t.Errorf("%s: tries links on %q, want %q", id, got, want)
		}
	}
	if sc, _ := store.GetScan("own"); sc.DomainLinks != "example.com" {
		t.Errorf("scan keeps %q, want example.com", sc.DomainLinks)
	}
	if w := o.Warnings("own"); len(w) != 0 {
		t.Errorf("own: warnings %v", w)
	}
	if w := o.Warnings("bad"); len(w) != 1 || w[0].Kind != scanfacts.WarnDomainUnusable {
		t.Errorf("bad: warnings %v, want one saying the domain can't be used", w)
	}
}
