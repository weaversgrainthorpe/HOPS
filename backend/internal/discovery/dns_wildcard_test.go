package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

func TestIsForwardEnumNoise_EmptyBody(t *testing.T) {
	cases := []struct {
		name string
		snap *HTTPSnapshot
		want bool
	}{
		{"200 empty", &HTTPSnapshot{Status: 200}, true},
		{"204 empty", &HTTPSnapshot{Status: 204}, true},
		{"200 whitespace", &HTTPSnapshot{Status: 200, Body: []byte(" \r\n\t ")}, true},
		{"200 real", &HTTPSnapshot{Status: 200, Body: []byte("<html><title>App</title></html>")}, false},
		{"401 empty", &HTTPSnapshot{Status: 401}, false},
	}
	for _, c := range cases {
		if got := isForwardEnumNoise(c.snap); got != c.want {
			t.Errorf("%s: noise = %v, want %v", c.name, got, c.want)
		}
	}
}

// stubForward points forward enumeration at a local server: every fetch is
// sent to srv with the Host header of the requested name, and DNS answers
// come from resolves.
func stubForward(t *testing.T, srv *httptest.Server, resolves func(host string) bool, fetchErr func(host string) bool) {
	t.Helper()
	oldL, oldF := forwardLookupHost, forwardEnumFetch
	t.Cleanup(func() { forwardLookupHost, forwardEnumFetch = oldL, oldF })
	forwardLookupHost = func(_ context.Context, host string) ([]string, error) {
		if resolves(host) {
			return []string{"10.9.9.9"}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	forwardEnumFetch = func(ctx context.Context, startURL string, _ bool, _ time.Duration, _ int) (*HTTPSnapshot, string, error) {
		u, _ := url.Parse(startURL)
		if fetchErr(u.Hostname()) {
			return nil, startURL, errors.New("timeout")
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+u.Path, nil)
		req.Host = u.Hostname()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, startURL, err
		}
		defer resp.Body.Close()
		buf := make([]byte, 64<<10)
		n, _ := resp.Body.Read(buf)
		return &HTTPSnapshot{Status: resp.StatusCode, Headers: map[string]string{}, Body: buf[:n]}, startURL, nil
	}
}

func TestEnumerateForwardDomain_WildcardCanary(t *testing.T) {
	const domain = "home.example"
	realPage := "<html><head><title>Home Assistant</title></head><body>" + strings.Repeat("x", 9000) + "</body></html>"
	otherPage := "<html><head><title>Wildcard landing</title></head><body>hello</body></html>"

	never := func(string) bool { return false }
	isCanary := func(h string) bool { return strings.HasPrefix(h, "hops-probe-") }
	curated := func(h string) bool { return h == "ha."+domain || h == "grafana."+domain }

	cases := []struct {
		name        string
		body        func(host string) string // "" means empty 200
		resolves    func(string) bool
		fetchErr    func(string) bool
		wantNames   []string
		wantConf    string
		wantWarning string // substring, "" means no warning
	}{
		{
			name:        "wildcard and empty 200 for everything",
			body:        func(string) string { return "" },
			resolves:    func(string) bool { return true },
			fetchErr:    never,
			wantNames:   nil,
			wantWarning: "answers every name (wildcard DNS), so HOPS only kept names whose page differs",
		},
		{
			name: "wildcard, one real page differs",
			body: func(h string) string {
				if h == "ha."+domain {
					return realPage
				}
				return ""
			},
			resolves:    func(string) bool { return true },
			fetchErr:    never,
			wantNames:   []string{"ha.home.example"},
			wantConf:    ConfidenceHigh,
			wantWarning: "so HOPS only kept names whose page differs",
		},
		{
			name: "wildcard serving a non-empty identical page drops those names",
			body: func(h string) string {
				if h == "ha."+domain {
					return realPage
				}
				return otherPage
			},
			resolves:    func(string) bool { return true },
			fetchErr:    never,
			wantNames:   []string{"ha.home.example"},
			wantConf:    ConfidenceHigh,
			wantWarning: "wildcard DNS",
		},
		{
			name:      "no wildcard: unchanged",
			body:      func(string) string { return realPage },
			resolves:  curated,
			fetchErr:  never,
			wantNames: []string{"ha.home.example", "grafana.home.example"},
			wantConf:  ConfidenceHigh,
		},
		{
			name:        "canary probe fails: kept at lower confidence",
			body:        func(string) string { return realPage },
			resolves:    func(h string) bool { return isCanary(h) || curated(h) },
			fetchErr:    isCanary,
			wantNames:   []string{"ha.home.example", "grafana.home.example"},
			wantConf:    ConfidenceMedium,
			wantWarning: "couldn't load a made-up name's page to compare",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(200)
				_, _ = w.Write([]byte(c.body(r.Host)))
			}))
			defer srv.Close()
			stubForward(t, srv, c.resolves, c.fetchErr)

			res, warns, _, err := enumerateForwardDomain(context.Background(), "scan1", domain, bundledDets(t))
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]*Result{}
			for _, r := range res {
				got[r.Hostname] = r
			}
			if len(got) != len(c.wantNames) {
				t.Fatalf("got %d results %v, want %v", len(got), keysOf(got), c.wantNames)
			}
			for _, n := range c.wantNames {
				r, ok := got[n]
				if !ok {
					t.Fatalf("missing %s in %v", n, keysOf(got))
				}
				if r.Confidence != c.wantConf {
					t.Errorf("%s confidence = %s, want %s", n, r.Confidence, c.wantConf)
				}
			}
			joined := strings.Join(warns, "\n")
			if c.wantWarning == "" && len(warns) != 0 {
				t.Errorf("unexpected warnings: %v", warns)
			}
			if c.wantWarning != "" && !strings.Contains(joined, c.wantWarning) {
				t.Errorf("warnings %q missing %q", joined, c.wantWarning)
			}
			if c.wantWarning != "" && !strings.Contains(joined, domain+" answers every name") {
				t.Errorf("warning should name the domain: %q", joined)
			}
		})
	}
}

func keysOf(m map[string]*Result) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	return k
}

func bundledDets(t *testing.T) []Detector {
	t.Helper()
	dets, _ := NewRegistry(nil).SpecificForScan()
	return dets
}

// stubSlowWildcard makes every name resolve and every page fetch take delay
// (a fake proxy that answers for any name). A made-up name's page differs
// from every guessed name's, so a guessed name that is checked is kept. No
// real DNS or network is used.
func stubSlowWildcard(t *testing.T, delay time.Duration) {
	t.Helper()
	oldL, oldF := forwardLookupHost, forwardEnumFetch
	t.Cleanup(func() { forwardLookupHost, forwardEnumFetch = oldL, oldF })
	forwardLookupHost = func(context.Context, string) ([]string, error) {
		return []string{"10.9.9.9"}, nil
	}
	forwardEnumFetch = func(ctx context.Context, startURL string, _ bool, _ time.Duration, _ int) (*HTTPSnapshot, string, error) {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, startURL, ctx.Err()
		}
		u, _ := url.Parse(startURL)
		body := "<html><title>Proxy landing</title></html>"
		if !strings.HasPrefix(u.Hostname(), "hops-probe-") {
			body = "<html><title>" + u.Hostname() + "</title><body>" + strings.Repeat("x", 3000) + "</body></html>"
		}
		return &HTTPSnapshot{Status: 200, Headers: map[string]string{}, Body: []byte(body)}, startURL, nil
	}
}

// A budget too short for every name: the scan says how far it got, and a
// name whose check the budget cut off is not kept. Every guessed name's page
// differs from the made-up name's, so without that rule the names in flight
// at the cut (their fetch ended by the budget, "unreachable") would be kept.
func TestForwardEnumBudgetCutIsSaid(t *testing.T) {
	stubSlowWildcard(t, 50*time.Millisecond)
	old := forwardEnumOverallBudget
	forwardEnumOverallBudget = 400 * time.Millisecond
	t.Cleanup(func() { forwardEnumOverallBudget = old })

	res, _, c, err := enumerateForwardDomain(context.Background(), "cut", "home.example", bundledDets(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != len(forwardGuessNames()) || c.Tried <= 0 || c.Tried >= c.Total || c.Failed != 0 {
		t.Fatalf("counts %+v, want 0 < tried < total and none failed", c)
	}
	// Every checked name is kept (its page differs), and nothing else is:
	// the names cut off mid-check would add about 16 more at medium.
	if len(res) != c.Tried {
		t.Fatalf("kept %d names, checked %d; a name cut off mid-check must not be kept", len(res), c.Tried)
	}
	for _, r := range res {
		if r.Confidence != ConfidenceHigh {
			t.Fatalf("%s kept at %s: its page was never loaded", r.Hostname, r.Confidence)
		}
	}

	// And through a real scan: the warning is on the scan.
	o, store, _ := newLimitsOrchestrator(t)
	runLoopbackScanDomain(t, o, store, "cutscan", "127.0.0.1", IntensityPassive, "home.example")
	got := findWarning(o.Warnings("cutscan"), "Home domain: checked ")
	var n, m int
	if _, err := fmt.Sscanf(got, "Home domain: checked %d of %d names before time ran out.", &n, &m); err != nil {
		t.Fatalf("warnings = %q, want the budget-cut warning", o.Warnings("cutscan"))
	}
	if n >= m || m != c.Total {
		t.Fatalf("warning %q: want n < m = %d", got, c.Total)
	}
}

func findWarning(ws []string, prefix string) string {
	for _, w := range ws {
		if strings.HasPrefix(w, prefix) {
			return w
		}
	}
	return ""
}

// A stopped scan (cancelled, or at its own time limit) doesn't claim the
// home-domain step ran out of time: the scan says why it stopped.
func TestForwardEnumNoBudgetWarningWhenScanStopped(t *testing.T) {
	stubSlowWildcard(t, 50*time.Millisecond)
	old := forwardEnumOverallBudget
	forwardEnumOverallBudget = 10 * time.Second
	t.Cleanup(func() { forwardEnumOverallBudget = old })

	t.Run("cancelled", func(t *testing.T) {
		o, store, _ := newLimitsOrchestrator(t)
		submitLoopbackScan(t, o, store, "stop", "127.0.0.1", IntensityPassive, "home.example")
		time.Sleep(300 * time.Millisecond)
		o.Cancel("stop")
		waitScanDone(t, store, "stop")
		if w := findWarning(o.Warnings("stop"), "Home domain:"); w != "" {
			t.Fatalf("cancelled scan says %q", w)
		}
	})
	t.Run("scan time limit", func(t *testing.T) {
		o, store, svc := newLimitsOrchestrator(t)
		if err := svc.Set(settings.KeyDiscoveryMaxScanMinutes, "1"); err != nil {
			t.Fatal(err)
		}
		o.minute = 300 * time.Millisecond
		runLoopbackScanDomain(t, o, store, "lim", "127.0.0.1", IntensityPassive, "home.example")
		if w := findWarning(o.Warnings("lim"), "Home domain:"); w != "" {
			t.Fatalf("timed-out scan says %q", w)
		}
	})
}

// A lookup that fails (SERVFAIL, REFUSED, no answer) is "couldn't check",
// never "not there": it isn't counted as tried, and the scan says so.
func TestForwardEnumLookupFailuresAreSaid(t *testing.T) {
	oldL, oldF := forwardLookupHost, forwardEnumFetch
	t.Cleanup(func() { forwardLookupHost, forwardEnumFetch = oldL, oldF })
	failing := map[string]error{
		"sonarr.home.example": &net.DNSError{Err: "server misbehaving", Name: "sonarr.home.example", IsTemporary: true}, // SERVFAIL
		"radarr.home.example": &net.DNSError{Err: "i/o timeout", Name: "radarr.home.example", IsTimeout: true},
		"plex.home.example":   errors.New("connection refused"),
	}
	forwardLookupHost = func(_ context.Context, host string) ([]string, error) {
		if err, ok := failing[host]; ok {
			return nil, err
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	forwardEnumFetch = func(context.Context, string, bool, time.Duration, int) (*HTTPSnapshot, string, error) {
		t.Error("nothing resolves, so nothing is fetched")
		return nil, "", errors.New("no")
	}
	res, _, c, err := enumerateForwardDomain(context.Background(), "fail", "home.example", bundledDets(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 || c.Failed != 3 || c.Tried != c.Total-3 {
		t.Fatalf("results %d, counts %+v; want none, 3 failed, the rest tried", len(res), c)
	}
	want := "Home domain: 3 names couldn't be checked (the DNS server didn't answer or refused). Try again later, or check your DNS server's rate limit."
	if got := forwardCountsWarning(c, true); got != want {
		t.Fatalf("warning = %q\nwant      %q", got, want)
	}
	// Cut as well: both in one warning.
	cut := forwardEnumCounts{Tried: 100, Failed: 1, Total: 1898}
	want = "Home domain: checked 100 of 1898 names before time ran out, and 1 name couldn't be checked (the DNS server didn't answer or refused). Try again later, or check your DNS server's rate limit."
	if got := forwardCountsWarning(cut, true); got != want {
		t.Fatalf("combined warning = %q", got)
	}
	// A stopped scan still says the failed lookups, but not a cut.
	if got := forwardCountsWarning(cut, false); !strings.HasPrefix(got, "Home domain: 1 name couldn't be checked") {
		t.Fatalf("stopped-scan warning = %q", got)
	}
	if got := forwardCountsWarning(forwardEnumCounts{Tried: 5, Total: 5}, true); got != "" {
		t.Fatalf("all checked: warning %q", got)
	}

	// Through a real scan: the warning is on the scan.
	o, store, _ := newLimitsOrchestrator(t)
	runLoopbackScanDomain(t, o, store, "failscan", "127.0.0.1", IntensityPassive, "home.example")
	if w := findWarning(o.Warnings("failscan"), "Home domain: 3 names couldn't be checked"); w == "" {
		t.Fatalf("warnings = %q, want the failed-lookups warning", o.Warnings("failscan"))
	}
}

// A made-up name whose lookup fails: HOPS can't tell whether the domain
// answers every name, and says so.
func TestForwardEnumCanaryLookupFailureIsSaid(t *testing.T) {
	oldL := forwardLookupHost
	t.Cleanup(func() { forwardLookupHost = oldL })
	forwardLookupHost = func(_ context.Context, host string) ([]string, error) {
		if strings.HasPrefix(host, "hops-probe-") {
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	_, warns, _, err := enumerateForwardDomain(context.Background(), "canary", "home.example", bundledDets(t))
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarning(warns, "couldn't tell whether home.example answers every name") {
		t.Fatalf("warnings = %q", warns)
	}
}

// Every home-domain lookup, the made-up names' included, waits on the
// shared DNS pacer.
func TestForwardEnumUsesThePacer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	stubForward(t, srv, func(string) bool { return false }, func(string) bool { return false })
	var lookups, waits atomic.Int64
	inner := forwardLookupHost
	forwardLookupHost = func(ctx context.Context, h string) ([]string, error) {
		lookups.Add(1)
		return inner(ctx, h)
	}
	old := forwardDNSPacer
	forwardDNSPacer = waitCounter{&waits}
	t.Cleanup(func() { forwardDNSPacer = old })
	_, _, c, err := enumerateForwardDomain(context.Background(), "pace", "home.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if lookups.Load() != int64(c.Total+2) || waits.Load() != lookups.Load() {
		t.Fatalf("%d lookups, %d waits, %d names + 2 made-up; want one wait per lookup", lookups.Load(), waits.Load(), c.Total)
	}
}

type waitCounter struct{ n *atomic.Int64 }

func (w waitCounter) Wait(context.Context) error { w.n.Add(1); return nil }

// The budget fits the whole list. Lookups are paced at DNSLookupsPerSecond
// (1,898 / 15 ≈ 127 s); with a proxy that answers every name in 50 ms and 16
// workers the rest takes about 6 s (measured here, unpaced). Both are well
// inside forwardEnumOverallBudget, which is set for a slow proxy (about 5 min).
func TestForwardEnumFitsBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("takes several seconds")
	}
	stubSlowWildcard(t, 50*time.Millisecond)
	start := time.Now()
	_, _, c, err := enumerateForwardDomain(context.Background(), "fit", "home.example", bundledDets(t))
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	paced := time.Duration(c.Total) * time.Second / DNSLookupsPerSecond
	t.Logf("checked %d of %d names in %v unpaced with %d workers; paced lookups alone take %v (budget %v)", c.Tried, c.Total, took, forwardEnumConcurrency, paced, forwardEnumOverallBudget)
	if c.Tried != c.Total {
		t.Fatalf("checked %d of %d names within the %v budget", c.Tried, c.Total, forwardEnumOverallBudget)
	}
	if took*2 > forwardEnumOverallBudget || paced*2 > forwardEnumOverallBudget {
		t.Fatalf("took %v, paced %v; the %v budget leaves less than twice that", took, paced, forwardEnumOverallBudget)
	}
}
