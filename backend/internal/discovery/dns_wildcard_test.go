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
	"testing"
	"time"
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

			res, warns, _, _, err := enumerateForwardDomain(context.Background(), "scan1", domain, bundledDets(t))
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
// (a fake proxy that answers for any name). No real DNS or network is used.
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
		return &HTTPSnapshot{Status: 200, Headers: map[string]string{}, Body: []byte("<html><title>Proxy</title></html>")}, startURL, nil
	}
}

// A budget too short for every name: the scan says how far it got.
func TestForwardEnumBudgetCutIsSaid(t *testing.T) {
	stubSlowWildcard(t, 50*time.Millisecond)
	old := forwardEnumOverallBudget
	forwardEnumOverallBudget = 400 * time.Millisecond
	t.Cleanup(func() { forwardEnumOverallBudget = old })

	res, _, tried, total, err := enumerateForwardDomain(context.Background(), "cut", "home.example", bundledDets(t))
	if err != nil {
		t.Fatal(err)
	}
	if total != len(forwardGuessNames()) || tried <= 0 || tried >= total {
		t.Fatalf("tried %d of %d, want 0 < tried < %d", tried, total, len(forwardGuessNames()))
	}
	if len(res) != 0 {
		t.Fatalf("kept %d names; every page is the made-up name's, and a name cut off mid-check isn't kept", len(res))
	}

	// And through a real scan: the warning is on the scan.
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("cutscan", "127.0.0.1", IntensityPassive, "", "home.example", 0); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() {
		t.Fatal("reserve")
	}
	o.Submit("cutscan")
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		sc, _ := store.GetScan("cutscan")
		if sc != nil && sc.State != StatePending && sc.State != StateRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	var got string
	for _, w := range o.Warnings("cutscan") {
		if strings.HasPrefix(w, "Home domain: checked ") {
			got = w
		}
	}
	var n, m int
	if _, err := fmt.Sscanf(got, "Home domain: checked %d of %d names before time ran out.", &n, &m); err != nil {
		t.Fatalf("warnings = %q, want the budget-cut warning", o.Warnings("cutscan"))
	}
	if n >= m || m != total {
		t.Fatalf("warning %q: want n < m = %d", got, total)
	}
}

// The budget fits the whole list on a Pi-sized worker count, with a proxy
// that answers every name in 50 ms, with room to spare: the measured time
// (about 6 s) is recorded at forwardEnumOverallBudget, which is set for a
// slow proxy (about 5 min).
func TestForwardEnumFitsBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("takes several seconds")
	}
	stubSlowWildcard(t, 50*time.Millisecond)
	start := time.Now()
	_, _, tried, total, err := enumerateForwardDomain(context.Background(), "fit", "home.example", bundledDets(t))
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("checked %d of %d names in %v with %d workers (budget %v)", tried, total, took, forwardEnumConcurrency, forwardEnumOverallBudget)
	if tried != total {
		t.Fatalf("checked %d of %d names within the %v budget", tried, total, forwardEnumOverallBudget)
	}
	if took*2 > forwardEnumOverallBudget {
		t.Fatalf("took %v; the %v budget leaves less than twice that", took, forwardEnumOverallBudget)
	}
}
