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
func checkRow(c *domainChecker, ctx context.Context, host, hostname, det, addr string) *scanfacts.DomainCheck {
	dc, name := c.check(ctx, &scanfacts.NewResult{Host: host, Port: 8006, URL: addr}, hostname, det)
	if dc != nil && nameTried(dc) != name {
		panic("the check's link isn't on the name it tried")
	}
	return dc
}

// nameTried is the name a check tried: its link's host.
func nameTried(dc *scanfacts.DomainCheck) string {
	u, err := url.Parse(dc.URL)
	if err != nil {
		return ""
	}
	return u.Hostname()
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
		outcome, app, why   string
		code                int
	}{
		{"192.0.2.1", "Prox.internal", "test/prox", DomainSame, "", "", 0},
		{"192.0.2.2", "media.lan", "test/media", DomainSame, "", "", 0}, // found on the detector's own extra path
		{"192.0.2.3", "apps.internal", "test/prox", DomainDifferent, "Other app", "", 0},
		{"192.0.2.4", "titled.internal", "test/prox", DomainDifferent, "Family Photos", "", 0},
		// An error page no detector names: its code (worded when shown).
		{"192.0.2.5", "broken.internal", "test/prox", DomainDifferent, "", "", 502},
		{"192.0.2.6", "nosuch.internal", "test/prox", DomainNoAnswer, "", scanfacts.DomainWhyNotFound, 0}, // the name doesn't exist
		{"192.0.2.7", "closed.internal", "test/prox", DomainNoAnswer, "", scanfacts.NoAnswerRefused, 0},   // a connection failure, not another app
		{"192.0.2.8", "faraway.internal", "test/prox", DomainOutside, "", "", 0},
	}
	for _, cs := range cases {
		addr := "https://" + cs.host + ":8006/"
		dc := checkRow(c, ctx, cs.host, cs.hostname, cs.det, addr)
		if dc == nil {
			t.Fatalf("%s: no check", cs.hostname)
		}
		if dc.Outcome != cs.outcome || dc.App != cs.app || dc.Why != cs.why || dc.ErrorCode != cs.code {
			t.Errorf("%s: outcome %q (app %q, why %q, code %d), want %q (app %q, why %q, code %d)", cs.hostname, dc.Outcome, dc.App,
				dc.Why, dc.ErrorCode, cs.outcome, cs.app, cs.why, cs.code)
		}
		if dc.AddressURL != addr {
			t.Errorf("%s: address link %q not kept", cs.hostname, dc.AddressURL)
		}
		if want, _ := domainCandidate(cs.hostname, "example.com"); nameTried(dc) != want {
			t.Errorf("%s: name %q, want %q", cs.hostname, nameTried(dc), want)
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
	if dc := checkRow(c, ctx, "192.0.2.12", "prox.internal", "core/http-fallback", "x"); dc == nil || dc.Outcome != DomainNotTried || nameTried(dc) != "prox.example.com" {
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
	a := &scanfacts.NewResult{Host: "192.0.2.20", URL: "https://192.0.2.20:8006/"}
	b := &scanfacts.NewResult{Host: "192.0.2.21", URL: "https://192.0.2.21:8006/"}
	c.apply(ctx, testDomainDets[0], "alpha.internal", a)
	c.apply(ctx, testDomainDets[0], "beta.internal", b)
	if a.URL != domainLinkURL("alpha.example.com") || b.URL != domainLinkURL("beta.example.com") {
		t.Fatalf("links %q and %q: each machine must get its own name's link", a.URL, b.URL)
	}
	if a.Domain.AddressURL != "https://192.0.2.20:8006/" || b.Domain.AddressURL != "https://192.0.2.21:8006/" {
		t.Errorf("address links not kept: %+v %+v", a.Domain, b.Domain)
	}
	for _, host := range []string{"192.0.2.30", "192.0.2.31"} {
		r := &scanfacts.NewResult{Host: host, URL: "https://" + host + ":8006/"}
		c.apply(ctx, testDomainDets[0], "twin.internal", r)
		if r.Domain == nil || r.Domain.Outcome != DomainShared || r.URL != "https://"+host+":8006/" {
			t.Errorf("%s: %+v, url %q; want shared, the address link", host, r.Domain, r.URL)
		}
	}
	// A name met at two addresses only during the scan (not known before it):
	// the second never takes the first's link.
	late := newDomainChecker("example.com", testDomainDets, nil)
	first := &scanfacts.NewResult{Host: "192.0.2.40", URL: "https://192.0.2.40:8006/"}
	second := &scanfacts.NewResult{Host: "192.0.2.41", URL: "https://192.0.2.41:8006/"}
	late.apply(ctx, testDomainDets[0], "alpha.internal", first)
	late.apply(ctx, testDomainDets[0], "alpha.lan", second)
	if second.URL != "https://192.0.2.41:8006/" || second.Domain.Outcome != DomainShared {
		t.Errorf("second machine with the same name: %+v, url %q", second.Domain, second.URL)
	}
	// A row the fallback found (no app to compare) is marked not tried and keeps
	// its address; a link already by name is left alone.
	fb := &scanfacts.NewResult{Host: "192.0.2.50", URL: "https://192.0.2.50:8006/"}
	c.apply(ctx, httpFallbackDetector{}, "gamma.internal", fb)
	if fb.Domain == nil || fb.Domain.Outcome != DomainNotTried || fb.URL != "https://192.0.2.50:8006/" {
		t.Errorf("fallback row: %+v, url %q", fb.Domain, fb.URL)
	}
	named := &scanfacts.NewResult{Host: "192.0.2.20", URL: "https://router.internal/"}
	c.apply(ctx, testDomainDets[0], "alpha.internal", named)
	if named.Domain != nil {
		t.Errorf("tried a link already by name: %+v", named.Domain)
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
	startRunIn(t, o, "dom")
	hints := newPassiveHints()
	hints.putHostname("127.0.0.1", "Lab-PVE.internal")
	o.setDomainChecker("dom", newDomainChecker("example.com", dets, hints.hostnames()))
	o.probeHost(context.Background(), "dom", "127.0.0.1", []int{port}, hints, dets)

	rows := sinkResults(t, o)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	r := rows[0]
	if r.Domain == nil || r.Domain.Outcome != DomainSame || nameTried(r.Domain) != "lab-pve.example.com" {
		t.Fatalf("domain check = %+v", r.Domain)
	}
	if r.URL != domainLinkURL("lab-pve.example.com") || r.Domain.URL != r.URL {
		t.Errorf("link %q, want the name's", r.URL)
	}
	if !strings.HasPrefix(r.Domain.AddressURL, "http://127.0.0.1:") {
		t.Errorf("address link %q not kept", r.Domain.AddressURL)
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
	if err := store.seedResult(plain); err != nil {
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
	startRunIn(t, o, "fb")
	hints := newPassiveHints()
	hints.putHostname("127.0.0.1", "photos.internal")
	o.setDomainChecker("fb", newDomainChecker("example.com", nil, hints.hostnames()))
	o.probeHost(context.Background(), "fb", "127.0.0.1", []int{port}, hints, nil)

	rows := sinkResults(t, o)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	if dc := rows[0].Domain; dc == nil || dc.Outcome != DomainNotTried || nameTried(dc) != "photos.example.com" {
		t.Fatalf("domain check = %+v", dc)
	}
	if !strings.HasPrefix(rows[0].URL, "http://127.0.0.1:") {
		t.Errorf("link %q, want the address", rows[0].URL)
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
	if failed.Why != scanfacts.DomainWhyError || missing.Why != scanfacts.DomainWhyNotFound {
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
	rows := make([]*scanfacts.NewResult, 20)
	for i := range rows {
		rows[i] = &scanfacts.NewResult{Host: "192.0.2.70", Port: 9000 + i, URL: fmt.Sprintf("https://192.0.2.70:%d/", 9000+i)}
		wg.Go(func() { c.apply(ctx, testDomainDets[0], "multi.internal", rows[i]) })
	}
	wg.Wait()
	same, used := 0, 0
	var samePort int
	for _, r := range rows {
		switch r.Domain.Outcome {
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
		if r.Domain.Outcome == DomainUsedByPort && (r.Domain.Port != samePort || r.URL != r.Domain.AddressURL) {
			t.Errorf("row %d: %+v, url %q", r.Port, r.Domain, r.URL)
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

// startedSink is a record sink with a scan started in it, and its run.
func startedSink(t *testing.T) (*recordSink, scanfacts.Run) {
	t.Helper()
	s := newRecordSink()
	run, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: "192.0.2.0/24",
		Intensity: IntensityLight, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	return s, run
}

// applyAndSave is what the scan does with a row: tries its domain link, writes it into the sink, and keeps it
// for revise; it answers the row's id.
func applyAndSave(t *testing.T, c *domainChecker, s *recordSink, run scanfacts.Run, hostname string, r scanfacts.NewResult) int64 {
	t.Helper()
	tried := c.apply(context.Background(), testDomainDets[0], hostname, &r)
	id, err := s.AddResult(context.Background(), run, r)
	if err != nil {
		t.Fatal(err)
	}
	c.saved(tried, id, r)
	return id
}

// proxRow is a Prox app row at host:8006, by its address.
func proxRow(host string) scanfacts.NewResult {
	return scanfacts.NewResult{Host: host, Port: 8006, Detector: "test/prox", Confidence: ConfidenceHigh, Name: "Prox",
		URL: "https://" + host + ":8006/"}
}

// M1: a name met at a second address only after the first's row was saved:
// at the scan's end the first row goes back to its address, said as shared.
func TestDomainCheckRevisesLateSharedName(t *testing.T) {
	domainSites(t, map[string][]string{"late.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"late.example.com": bodyPage("ProxApp")})
	s, run := startedSink(t)
	c := newDomainChecker("example.com", testDomainDets, nil)
	applyAndSave(t, c, s, run, "late.internal", proxRow("192.0.2.90"))
	if first := s.snapshot().results[0]; first.Domain.Outcome != DomainSame || first.URL != domainLinkURL("late.example.com") {
		t.Fatalf("first: %+v, url %q", first.Domain, first.URL)
	}
	applyAndSave(t, c, s, run, "late.lan", proxRow("192.0.2.91"))
	if failed, added, unmarked, err := c.revise(context.Background(), s, run); failed != 0 || added != 0 || unmarked != nil || err != nil {
		t.Fatalf("%d not corrected, %d already tiles, unmarked %q, %v", failed, added, unmarked, err)
	}
	for _, got := range s.snapshot().results {
		if got.Domain.Outcome != DomainShared || got.URL != got.Domain.AddressURL || got.Domain.App != "" || got.Domain.Port != 0 {
			t.Errorf("%s: %+v, url %q; want shared, its address", got.Host, got.Domain, got.URL)
		}
	}
	if c.counts[DomainSame] != 0 || c.counts[DomainShared] != 2 {
		t.Errorf("counts %v", c.counts)
	}
}

// The scan was replaced or cleared while it was correcting rows: it stops, and says nothing more.
func TestDomainCheckReviseStopsForAReplacedScan(t *testing.T) {
	domainSites(t, map[string][]string{"late.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"late.example.com": bodyPage("ProxApp")})
	s, run := startedSink(t)
	c := newDomainChecker("example.com", testDomainDets, nil)
	applyAndSave(t, c, s, run, "late.internal", proxRow("192.0.2.90"))
	applyAndSave(t, c, s, run, "late.lan", proxRow("192.0.2.91"))
	if _, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork, At: 2}); err != nil {
		t.Fatal(err)
	}
	if failed, _, _, err := c.revise(context.Background(), s, run); !errors.Is(err, scanfacts.ErrScanReplaced) || failed != 0 {
		t.Errorf("failed %d, err %v; want the scan replaced, nothing counted", failed, err)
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
	startRunIn(t, o, "ps")
	hints := newPassiveHints()
	hints.putHostname("192.0.2.95", "Printer.internal")
	hints.putMDNS("192.0.2.95", mdnsInstance{Instance: "Office printer", Service: "_http._tcp.local.", Host: "192.0.2.95", Port: 80})
	o.setDomainChecker("ps", newDomainChecker("example.com", nil, hints.hostnames()))
	o.emitPassiveResults("ps", "192.0.2.95", hints)
	rows := sinkResults(t, o)
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	for _, r := range rows {
		if byAddress(&r) && (r.Domain == nil || r.Domain.Outcome != DomainNotTried || nameTried(r.Domain) != "printer.example.com") {
			t.Errorf("row %s (%s): %+v", r.Detector, r.URL, r.Domain)
		}
	}
}

// R1: a row already added as a tile when its name turns out shared keeps its
// link (the tile has it) and its count, and its line says so.
func TestDomainCheckLateSharedTileIsSaid(t *testing.T) {
	domainSites(t, map[string][]string{"tiled.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"tiled.example.com": bodyPage("ProxApp")})
	s, run := startedSink(t)
	c := newDomainChecker("example.com", testDomainDets, nil)
	applyAndSave(t, c, s, run, "tiled.internal", proxRow("192.0.2.100"))
	s.tiles = map[string]bool{domainLinkURL("tiled.example.com"): true} // added as a tile while the scan ran
	applyAndSave(t, c, s, run, "tiled.lan", proxRow("192.0.2.101"))
	failed, added, unmarked, err := c.revise(context.Background(), s, run)
	if failed != 0 || added != 1 || unmarked != nil || err != nil {
		t.Fatalf("failed %d, added %d, unmarked %q, %v; want 0, 1", failed, added, unmarked, err)
	}
	got := s.snapshot().results[0]
	if got.Domain.Outcome != DomainSharedLate || got.URL != domainLinkURL("tiled.example.com") || got.Domain.AddressURL != "https://192.0.2.100:8006/" {
		t.Errorf("tile's row: %+v, url %q", got.Domain, got.URL)
	}
	if c.counts[DomainSame] != 1 {
		t.Errorf("counts %v: the tile's row must keep its count", c.counts)
	}
}

// Task 161 (M7): a tile's row that couldn't be marked as shared is named,
// for the scan's warning, never only in the log. It is named as its tile
// was: the name typed in the row's Edit… before Add (phase 3.7b, a7 owed 2),
// from the sink's answer; else HOPS's name.
func TestDomainCheckLateSharedUnmarkedNamed(t *testing.T) {
	domainSites(t, map[string][]string{"tiled.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"tiled.example.com": bodyPage("ProxApp")})
	s, run := startedSink(t)
	c := newDomainChecker("example.com", testDomainDets, nil)
	main := proxRow("192.0.2.100")
	main.Name = "Proxmox (main)"
	id := applyAndSave(t, c, s, run, "tiled.internal", main)
	s.typed = map[int64]string{id: "Shelf server"} // renamed in Edit…, then added as a tile
	s.tiles = map[string]bool{domainLinkURL("tiled.example.com"): true}
	applyAndSave(t, c, s, run, "tiled.lan", proxRow("192.0.2.101"))
	s.failMark = errors.New("disk full")
	// Named as its tile is, and said as a scan warning.
	_, added, unmarked, err := c.revise(context.Background(), s, run)
	if added != 1 || len(unmarked) != 1 || unmarked[0] != "Shelf server" || err != nil {
		t.Fatalf("added %d, unmarked %q, %v; want the tile named as typed", added, unmarked, err)
	}
	if w := unmarkedWarnings(unmarked); len(w) != 1 || w[0] != (scanfacts.Warning{Kind: scanfacts.WarnTileNotMarked, Subject: "Shelf server"}) {
		t.Errorf("warning = %+v, want the tile-not-marked warning naming the tile", w)
	}
	// Not renamed: HOPS's name.
	s.typed = nil
	if _, _, unmarked, _ = c.revise(context.Background(), s, run); len(unmarked) != 1 || unmarked[0] != "Proxmox (main)" {
		t.Errorf("unmarked %q, want HOPS's name when none was typed", unmarked)
	}
	// Its line still says what the scan first found: never "shared … using the address" while its link is
	// still the name (review 3.7a M5).
	if got := s.snapshot().results[0]; got.Domain.Outcome != DomainSame || got.URL != domainLinkURL("tiled.example.com") {
		t.Errorf("tile's row: %+v, url %q; want its first outcome and its link", got.Domain, got.URL)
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
		if got := o.scanDomain(id, sc.DomainLinks); got != want {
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

// The scan's end corrects its rows through the scan's own run, and says on the scan what it couldn't do: rows
// already tiles, and the tile it couldn't mark, by name.
func TestScanEndRevisesAndSaysWhatItCouldntDo(t *testing.T) {
	domainSites(t, map[string][]string{"tiled.example.com": {"127.0.0.1"}},
		map[string]http.Handler{"tiled.example.com": bodyPage("ProxApp")})
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("rv", "192.0.2.0/24", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "rv")
	s := sinkOf(t, o)
	run, _ := o.runOf("rv")
	c := newDomainChecker("example.com", testDomainDets, nil)
	applyAndSave(t, c, s, run, "tiled.internal", proxRow("192.0.2.100"))
	s.tiles = map[string]bool{domainLinkURL("tiled.example.com"): true}
	applyAndSave(t, c, s, run, "tiled.lan", proxRow("192.0.2.101"))
	s.failMark = errors.New("disk full")
	o.reviseDomainLinks("rv", c)
	w := o.Warnings("rv")
	if !slices.Contains(w, scanfacts.Warning{Kind: scanfacts.WarnNameLinkAdded, Count: 1}) ||
		!slices.Contains(w, scanfacts.Warning{Kind: scanfacts.WarnTileNotMarked, Subject: "Prox"}) {
		t.Errorf("warnings = %+v, want one row already a tile and the tile not marked", w)
	}
	if got := s.snapshot().results[1]; got.Domain.Outcome != DomainShared || got.URL != got.Domain.AddressURL {
		t.Errorf("second row: %+v, url %q", got.Domain, got.URL)
	}
}
