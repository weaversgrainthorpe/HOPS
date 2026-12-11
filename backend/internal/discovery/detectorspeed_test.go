package discovery

import (
	"context"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Task 119: the app checks fit in a machine's time. They run a few at a
// time, share requests in flight, and stop asking a port that has stopped
// answering; what they find is saved in the same order whatever the timing.

// testRequestTimeout is the per-request timeout these tests use (1 s in a
// real scan, scaled down so nothing waits for seconds). The machine's budget
// stays 15 × it.
const testRequestTimeout = 200 * time.Millisecond

// countingDetector records that its detector ran to the end.
type countingDetector struct {
	Detector
	ran *atomic.Int32
}

func (c countingDetector) Run(ctx context.Context, p *Probe) []EmittedHit {
	out := c.Detector.Run(ctx, p)
	c.ran.Add(1)
	return out
}

// bundledOn is every bundled app check that applies to the given ports, its
// real ports swapped for the test servers' (real port → test port), each
// counted when it has run.
func bundledOn(t *testing.T, o *Orchestrator, ports map[int]int) ([]Detector, *atomic.Int32) {
	t.Helper()
	ran := &atomic.Int32{}
	var out []Detector
	for _, d := range o.registry.BundledSpecific() {
		h, ok := d.(httpFingerprintDetector)
		if !ok {
			continue
		}
		var mapped []int
		for _, p := range h.ports {
			if tp, ok := ports[p]; ok {
				mapped = append(mapped, tp)
			}
		}
		if len(mapped) == 0 {
			continue
		}
		h.ports = mapped
		h.anyPort = nil
		out = append(out, countingDetector{Detector: h, ran: ran})
	}
	if len(out) < 10 {
		t.Fatalf("only %d app checks apply: the test would prove nothing", len(out))
	}
	return out, ran
}

// pathServer answers / at once with root, and every other path by answer
// (which may wait), counting the requests per path.
type pathServer struct {
	srv   *httptest.Server
	port  int
	mu    sync.Mutex
	asked map[string]int
}

func newPathServer(t *testing.T, root string, answer func(w http.ResponseWriter, r *http.Request)) *pathServer {
	t.Helper()
	ps := &pathServer{asked: map[string]int{}}
	ps.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, root)
			return
		}
		ps.mu.Lock()
		ps.asked[r.URL.Path]++
		ps.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(ps.srv.Close)
	ps.port = portOf(t, ps.srv.URL)
	return ps
}

func (ps *pathServer) total() int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	n := 0
	for _, c := range ps.asked {
		n += c
	}
	return n
}

func (ps *pathServer) most() int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	m := 0
	for _, c := range ps.asked {
		m = max(m, c)
	}
	return m
}

// hang never answers: the request ends when the client gives up.
func hang(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

// slowly answers every path after d with ans.
func slowly(d time.Duration, status int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(d):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

const neutralPage = "<html><head><title>Welcome</title></head><body>hello</body></html>"
const defaultPage = "<html><head><title>Welcome to nginx!</title></head><body><h1>Welcome to nginx!</h1></body></html>"

// The machines that ran out of time on the owner's network (2026-11-22),
// as test servers: each now finishes within its budget of 15 × the
// per-request timeout, with every app check that applies having run.
func TestSlowMachinesFitTheirTime(t *testing.T) {
	budget := 15 * testRequestTimeout
	cases := []struct {
		name    string
		servers func(t *testing.T) (map[int]int, []*pathServer)
		stopped bool // the ports stop being asked
	}{
		{
			// A NAS with 443 and 8080 open that never answers a path it
			// doesn't have.
			name: "nas: paths never answer",
			servers: func(t *testing.T) (map[int]int, []*pathServer) {
				a := newPathServer(t, neutralPage, hang)
				b := newPathServer(t, neutralPage, hang)
				return map[int]int{443: a.port, 8080: b.port}, []*pathServer{a, b}
			},
			stopped: true,
		},
		{
			// A mesh router on 80 that answers every path, each after about
			// 0.37 × the timeout.
			name: "mesh router: every path answers slowly",
			servers: func(t *testing.T) (map[int]int, []*pathServer) {
				a := newPathServer(t, neutralPage, slowly(testRequestTimeout*37/100, http.StatusOK, neutralPage))
				return map[int]int{80: a.port}, []*pathServer{a}
			},
		},
		{
			// A plain web server's default page on 80, whose paths never answer.
			name: "default page: paths never answer",
			servers: func(t *testing.T) (map[int]int, []*pathServer) {
				a := newPathServer(t, defaultPage, hang)
				return map[int]int{80: a.port}, []*pathServer{a}
			},
			stopped: true,
		},
		{
			// The same, answering each path with a slow 404 (an answer: the
			// port is never stopped).
			name: "default page: slow 404s",
			servers: func(t *testing.T) (map[int]int, []*pathServer) {
				a := newPathServer(t, defaultPage, slowly(testRequestTimeout/2, http.StatusNotFound, "not found"))
				return map[int]int{80: a.port}, []*pathServer{a}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ports, servers := tc.servers(t)
			o, store, _ := newLimitsOrchestrator(t)
			o.requestTimeout = testRequestTimeout
			o.hostBudget = budget
			dets, ran := bundledOn(t, o, ports)
			if _, err := store.CreateScan("slow", "127.0.0.1", IntensityLight, "", 0); err != nil {
				t.Fatal(err)
			}
			startRunIn(t, o, "slow")
			var open []int
			for _, s := range servers {
				open = append(open, s.port)
			}
			start := time.Now()
			_, got := o.probeHostAs(context.Background(), "slow", "127.0.0.1", open, nil, dets, nil)
			took := time.Since(start)
			if !slices.Equal(got, open) {
				t.Fatalf("open = %v, want %v", got, open)
			}
			if took >= budget {
				t.Errorf("the machine took %v, budget %v", took, budget)
			}
			if w := o.Warnings("slow"); len(w) != 0 {
				t.Errorf("warnings = %+v, want none (the machine had time)", w)
			}
			if n := int(ran.Load()); n != len(dets) {
				t.Errorf("%d of %d app checks ran", n, len(dets))
			}
			for _, s := range servers {
				if tc.stopped {
					// Only the requests already under way when the port
					// stopped answering: never one per path.
					if n := s.total(); n > stopAskingAfter+detectorConcurrency {
						t.Errorf("port %d was asked %d paths after it stopped answering", s.port, n)
					}
				} else if s.total() < 10 {
					t.Errorf("port %d was asked only %d paths", s.port, s.total())
				}
				if m := s.most(); m > 1 {
					t.Errorf("port %d: a path was asked %d times, want once (shared): %v", s.port, m, s.asked)
				}
			}
			// Every open port ends with a result or a Not listed line (Task 118).
			rows, _ := store.ListResults("slow")
			left := sinkLeftOut(t, o)
			for _, p := range open {
				ok := slices.ContainsFunc(rows, func(r *Result) bool { return r.Port == p }) ||
					slices.ContainsFunc(left, func(l scanfacts.LeftOut) bool { return l.Port == p })
				if !ok {
					t.Errorf("port %d has neither a result nor a Not listed line", p)
				}
			}
		})
	}
}

// Two app checks asking for the same port and path at the same time make
// one request: the second waits for the first one's answer.
func TestRequestInFlightIsShared(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		time.Sleep(50 * time.Millisecond)
		htmlPage("Shared")(w, r)
	}))
	t.Cleanup(srv.Close)
	port := portOf(t, srv.URL)
	p := newHostProbe("127.0.0.1", time.Second)
	p.OpenPorts = []int{port}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			get := p.HTTP
			if i%2 == 1 {
				get = p.pathHTTP // a detector's extra path shares it too
			}
			s, err := get(context.Background(), port, "/same")
			if err != nil || s == nil || s.Status != http.StatusOK {
				errs <- fmt.Errorf("snap=%v err=%v", s, err)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("the server was asked %d times, want 1", n)
	}
}

// After stopAskingAfter requests on one port get no answer in time, the port
// gets no more extra-path requests; what was already fetched is still
// shared, a 404 is an answer, and a request the machine's own time cut short
// doesn't count.
func TestPortThatStoppedAnsweringIsNotAskedAgain(t *testing.T) {
	ps := newPathServer(t, neutralPage, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			htmlPage("Fine")(w, r)
		case "/missing":
			http.NotFound(w, r)
		default:
			hang(w, r)
		}
	})
	p := newHostProbe("127.0.0.1", 100*time.Millisecond)
	p.OpenPorts = []int{ps.port}
	ctx := context.Background()

	if _, err := p.pathHTTP(ctx, ps.port, "/ok"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if s, err := p.pathHTTP(ctx, ps.port, "/missing"); err != nil || s.Status != http.StatusNotFound {
			t.Fatalf("404: snap=%v err=%v", s, err)
		}
	}
	// A request the machine's time cut short is not the port's fault.
	cut, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	_, _ = p.pathHTTP(cut, ps.port, "/cut")
	cancel()
	if p.portStopped(ps.port) || len(p.stoppedPorts()) != 0 {
		t.Fatal("stopped after a 404 or a request cut short")
	}
	for i, path := range []string{"/a", "/b"} {
		if _, err := p.pathHTTP(ctx, ps.port, path); err == nil {
			t.Fatalf("%s answered", path)
		}
		if got := p.portStopped(ps.port); got != (i == 1) {
			t.Fatalf("after %d timeouts stopped = %v", i+1, got)
		}
	}
	before := ps.total()
	start := time.Now()
	if _, err := p.pathHTTP(ctx, ps.port, "/c"); !errors.Is(err, errPortStopped) {
		t.Fatalf("err = %v, want errPortStopped", err)
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("the refused request took %v", d)
	}
	if s, err := p.pathHTTP(ctx, ps.port, "/ok"); err != nil || s.Status != http.StatusOK {
		t.Fatalf("an answer already fetched: snap=%v err=%v", s, err)
	}
	if ps.total() != before {
		t.Errorf("the stopped port was asked again (%d → %d requests)", before, ps.total())
	}
	if got := p.stoppedPorts(); !slices.Equal(got, []int{ps.port}) {
		t.Errorf("stoppedPorts = %v", got)
	}
}

// The rows a machine's app checks find are saved in the checks' order, and
// the ports they claim are the same, whatever order their answers arrive in.
func TestAppCheckResultsAreDeterministic(t *testing.T) {
	jitter := func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(time.Duration(rand.IntN(25)) * time.Millisecond)
		switch r.URL.Path {
		case "/alpha":
			fmt.Fprint(w, "<html><title>x</title>ALPHA app</html>")
		case "/beta":
			fmt.Fprint(w, "<html><title>x</title>BETA app</html>")
		case "/gamma":
			fmt.Fprint(w, "<html><title>x</title>GAMMA app</html>")
		default:
			http.NotFound(w, r)
		}
	}
	a := newPathServer(t, neutralPage, jitter)
	b := newPathServer(t, neutralPage, jitter)
	c := newPathServer(t, "<html><title>Plain</title><body>just a page</body></html>", jitter)
	var dets []Detector
	for i := range 12 {
		paths := []string{"/none" + fmt.Sprint(i), []string{"/alpha", "/beta", "/gamma"}[i%3]}
		needle := []string{"ALPHA", "BETA", "GAMMA"}[i%3]
		dets = append(dets, httpFingerprintDetector{
			id: fmt.Sprintf("test/d%02d", i), name: fmt.Sprintf("App %d", i),
			ports: [][]int{{a.port, b.port}, {b.port}, {a.port}}[i%3], paths: paths, bodyContains: []string{needle},
		})
	}
	o, store, _ := newLimitsOrchestrator(t)
	var want []string
	for run := range 6 {
		id := fmt.Sprintf("det%d", run)
		if _, err := store.CreateScan(id, "127.0.0.1", IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
		o.probeHostAs(context.Background(), id, "127.0.0.1", []int{a.port, b.port, c.port}, nil, dets, nil)
		rows, err := store.db.Query(`SELECT detector_id, port FROM scan_results WHERE scan_id = ? ORDER BY rowid`, id)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var det string
			var port int
			if err := rows.Scan(&det, &port); err != nil {
				t.Fatal(err)
			}
			got = append(got, fmt.Sprintf("%s@%d", det, port))
		}
		rows.Close()
		if run == 0 {
			want = got
			if len(want) < 10 {
				t.Fatalf("only %d rows: %v", len(want), want)
			}
			continue
		}
		if !slices.Equal(got, want) {
			t.Fatalf("run %d saved\n%v\nwant\n%v", run, got, want)
		}
	}
	// The fallback lists only the port no app check claimed.
	if last := want[len(want)-1]; last != fmt.Sprintf("core/http-fallback@%d", c.port) {
		t.Errorf("last row %q, want the fallback on the unclaimed port", last)
	}
}
