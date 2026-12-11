package discovery

import (
	"context"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Task 122: HOPS doesn't wait for the body of a page an app check throws
// away, takes a body with no length that goes quiet as complete (said as
// possibly cut), and counts a body the deadline cut short like a timeout.

// rawServer answers each request with the raw bytes reply(path) gives, then
// holds the connection open until HOPS closes it: a server that sends no
// Content-Length and no chunks, so its body never ends by itself. root, if
// set, answers / as a normal page instead. Requests per path are counted.
type rawServer struct {
	*pathServer
}

func newRawServer(t *testing.T, root string, reply func(path string) string) *rawServer {
	t.Helper()
	rs := &rawServer{pathServer: &pathServer{asked: map[string]int{}}}
	ps := rs.pathServer
	ps.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && root != "" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, root)
			return
		}
		ps.mu.Lock()
		ps.asked[r.URL.Path]++
		ps.mu.Unlock()
		conn, bufrw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		defer conn.Close()
		_, _ = bufrw.WriteString(reply(r.URL.Path))
		_ = bufrw.Flush()
		// Hold the connection until HOPS closes it (a safety limit only).
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, _ = io.Copy(io.Discard, conn)
	}))
	t.Cleanup(ps.srv.Close)
	ps.port = portOf(t, ps.srv.URL)
	return rs
}

// noLength is a reply with no Content-Length and no chunks.
func noLength(status, contentType, body string) string {
	return "HTTP/1.1 " + status + "\r\nContent-Type: " + contentType + "\r\n\r\n" + body
}

// A NAS whose every path answers 404 at once, with no length, and then holds
// the connection open (the owner's QNAP, 2026-11-22). With two such ports and
// every bundled app check, the machine finishes well inside its time, nothing
// runs out of time, every check runs, and no port is stopped: each 404 is an
// answer, returned as soon as its headers arrive.
func TestQNAPLike404sDontUseUpTheTime(t *testing.T) {
	budget := 15 * testRequestTimeout
	notFound := func(string) string {
		return noLength("404 Not Found", "text/html", "<html><body>404 - the page /webpages/index.html was not found</body></html>")
	}
	a := newRawServer(t, neutralPage, notFound)
	b := newRawServer(t, neutralPage, notFound)
	ports := map[int]int{443: a.port, 8080: b.port}
	open := []int{a.port, b.port}

	o, store, _ := newLimitsOrchestrator(t)
	o.requestTimeout = testRequestTimeout
	o.hostBudget = budget
	dets, ran := bundledOn(t, o, ports)
	if _, err := store.CreateScan("qnap", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "qnap")
	start := time.Now()
	_, got := o.probeHostAs(context.Background(), "qnap", "127.0.0.1", open, nil, dets, nil)
	took := time.Since(start)
	if !slices.Equal(got, open) {
		t.Fatalf("open = %v, want %v", got, open)
	}
	// Well inside: a third of the budget (before Task 122 each path cost
	// the whole per-request timeout).
	if took >= budget/3 {
		t.Errorf("the machine took %v, want well inside its budget %v", took, budget)
	}
	if n := int(ran.Load()); n != len(dets) {
		t.Errorf("%d of %d app checks ran", n, len(dets))
	}
	slow, err := store.ListSlowHosts("qnap")
	if err != nil {
		t.Fatal(err)
	}
	if len(slow) != 0 {
		t.Errorf("slow-machine records = %+v, want none (no out-of-time, no port stopped)", slow[0])
	}
	if w := o.Warnings("qnap"); len(w) != 0 {
		t.Errorf("warnings = %+v, want none", w)
	}
	for _, s := range []*rawServer{a, b} {
		if s.total() < 10 {
			t.Errorf("port %d was asked only %d paths", s.port, s.total())
		}
		if m := s.most(); m > 1 {
			t.Errorf("port %d: a path was asked %d times, want once", s.port, m)
		}
	}
	rows, _ := store.ListResults("qnap")
	left := sinkLeftOut(t, o)
	for _, p := range open {
		ok := slices.ContainsFunc(rows, func(r *Result) bool { return r.Port == p }) ||
			slices.ContainsFunc(left, func(l scanfacts.LeftOut) bool { return l.Port == p })
		if !ok {
			t.Errorf("port %d has neither a result nor a Not listed line", p)
		}
	}
}

// An app check's extra path with a rejected status comes back as soon as its
// headers arrive, marked as body not read; a sign-in answer (401) on the same
// kind of path is still read; and a request that isn't an app check's (the
// generic web-page check, icons) reads the body as before.
func TestRejectedStatusBodyIsNotWaitedFor(t *testing.T) {
	srv := newRawServer(t, "", func(path string) string {
		switch path {
		case "/signin":
			return noLength("401 Unauthorized", "text/html", "<html><title>Sign in</title></html>")
		case "/broken":
			return noLength("500 Internal Server Error", "text/html", "<html>oops</html>")
		}
		return noLength("404 Not Found", "text/html", "<html>no such page</html>")
	})
	timeout := testRequestTimeout
	p := newHostProbe("127.0.0.1", timeout)
	p.OpenPorts = []int{srv.port}
	skip := withRejectedBodySkipped(context.Background())

	for _, path := range []string{"/missing", "/broken"} {
		start := time.Now()
		s, err := p.pathHTTP(skip, srv.port, path)
		if err != nil || s == nil {
			t.Fatalf("%s: snap=%v err=%v", path, s, err)
		}
		if d := time.Since(start); d >= bodyIdle(timeout) {
			t.Errorf("%s took %v: the body was waited for", path, d)
		}
		if !s.BodyNotRead || len(s.Body) != 0 || s.BodyErr != nil {
			t.Errorf("%s: BodyNotRead=%v body=%q err=%v, want not read", path, s.BodyNotRead, s.Body, s.BodyErr)
		}
	}
	s, err := p.pathHTTP(skip, srv.port, "/signin")
	if err != nil || s.BodyNotRead || !strings.Contains(string(s.Body), "Sign in") {
		t.Errorf("401 body not read: snap=%+v err=%v", s, err)
	}
	// Not an app check's path: read as before (it goes quiet, so it's taken
	// as complete, possibly cut).
	s, err = p.HTTP(context.Background(), srv.port, "/other")
	if err != nil || s.BodyNotRead || !strings.Contains(string(s.Body), "no such page") || !errors.Is(s.BodyErr, errBodyStalled) {
		t.Errorf("plain request: snap=%+v err=%v", s, err)
	}
	if p.portStopped(srv.port) {
		t.Error("answers stopped the port")
	}
}

// A 200 with no length that stops sending after its HTML is judged on what
// arrived: listed when it is HTML, with the body marked as possibly cut; a
// non-HTML one is left out as a page that didn't finish loading. Neither
// counts as the port not answering.
func TestStalledPageIsJudgedOnWhatArrived(t *testing.T) {
	timeout := testRequestTimeout
	html := newRawServer(t, "", func(string) string {
		return noLength("200 OK", "text/html", "<html><head><title>Stalls After HTML</title></head><body>hi</body></html>")
	})
	plain := newRawServer(t, "", func(string) string {
		return noLength("200 OK", "text/plain", "partial")
	})

	start := time.Now()
	s, err := httpGetProbe(context.Background(), "127.0.0.1", html.port, "/", false, timeout)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d >= timeout {
		t.Errorf("took %v, want the idle cut (%v), not the timeout", d, bodyIdle(timeout))
	}
	if !errors.Is(s.BodyErr, errBodyStalled) || !strings.Contains(string(s.Body), "Stalls After HTML") {
		t.Fatalf("body=%q err=%v", s.Body, s.BodyErr)
	}
	if why := WebPageProblem(s); why != nil {
		t.Errorf("HTML that stalled: %+v, want listed", why)
	}
	ps, err := httpGetProbe(context.Background(), "127.0.0.1", plain.port, "/", false, timeout)
	if err != nil {
		t.Fatal(err)
	}
	if why, want := WebPageProblem(ps), (scanfacts.LeftOut{Reason: scanfacts.LeftOutUnfinished, FetchFailure: scanfacts.FetchTooLong}); why == nil || *why != want {
		t.Errorf("non-HTML that stalled: %+v, want %+v", why, want)
	}

	// Through a scan: the HTML page is listed by the fallback, and the
	// stalls don't stop the port.
	o, store, _ := newLimitsOrchestrator(t)
	o.requestTimeout = timeout
	o.hostBudget = 15 * timeout
	if _, err := store.CreateScan("stall", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "stall")
	o.probeHostAs(context.Background(), "stall", "127.0.0.1", []int{html.port, plain.port}, nil, nil, nil)
	if slow, err := store.ListSlowHosts("stall"); err != nil || len(slow) != 0 {
		t.Errorf("slow-machine records %d (err %v), want none: a stall is an answer", len(slow), err)
	}
	rows, _ := store.ListResults("stall")
	if !slices.ContainsFunc(rows, func(r *Result) bool { return r.Port == html.port }) {
		t.Errorf("the HTML page that stalled isn't listed: %+v", rows)
	}
	left := sinkLeftOut(t, o)
	if !slices.ContainsFunc(left, func(l scanfacts.LeftOut) bool {
		return l.Port == plain.port && l.Reason == scanfacts.LeftOutUnfinished
	}) {
		t.Errorf("the non-HTML page that stalled isn't left out as unfinished: %+v", left)
	}
}

// A body the per-request deadline cut short (the headers came, the rest kept
// trickling, or a set length never arrived) counts toward stopping the port,
// like a request with no answer.
func TestBodyCutByTheDeadlineCountsAsNoAnswer(t *testing.T) {
	timeout := 100 * time.Millisecond
	var mu sync.Mutex
	var conns []net.Conn
	trickle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			htmlPage("Root")(w, r)
		case "/short":
			// Promises 1000 bytes, sends 10, then holds.
			conn, bufrw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			_, _ = bufrw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 1000\r\nContent-Type: text/html\r\n\r\n<html>....")
			_ = bufrw.Flush()
			_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			_, _ = io.Copy(io.Discard, conn)
		default:
			// No length; a byte more often than the idle cut, for ever.
			conn, bufrw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = bufrw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<html>")
			_ = bufrw.Flush()
			tick := time.NewTicker(bodyIdle(timeout) / 4)
			defer tick.Stop()
			for range tick.C {
				if _, err := conn.Write([]byte(".")); err != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(func() {
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
		trickle.Close()
	})
	port := portOf(t, trickle.URL)
	p := newHostProbe("127.0.0.1", timeout)
	p.OpenPorts = []int{port}
	ctx := context.Background()

	s, err := p.pathHTTP(ctx, port, "/trickle")
	if err != nil || s == nil || !timedOut(s.BodyErr) {
		t.Fatalf("trickle: snap=%+v err=%v, want a body the deadline cut", s, err)
	}
	if p.portStopped(port) {
		t.Fatal("stopped after one")
	}
	s, err = p.pathHTTP(ctx, port, "/short")
	if err != nil || s == nil || !timedOut(s.BodyErr) {
		t.Fatalf("short: snap=%+v err=%v, want a body the deadline cut", s, err)
	}
	if !p.portStopped(port) {
		t.Fatal("two bodies cut by the deadline didn't stop the port")
	}
	if _, err := p.pathHTTP(ctx, port, "/next"); !errors.Is(err, errPortStopped) {
		t.Errorf("next path: err = %v, want errPortStopped", err)
	}
}

// The idle cut follows the per-request timeout setting: raising the timeout
// (Settings › Discovery's advice for a slow network) really gives a page
// that pauses mid-answer the time to finish, so "it took too long" points
// to a fix that works.
func TestIdleCutFollowsTheTimeout(t *testing.T) {
	if got := bodyIdle(time.Second); got != 500*time.Millisecond {
		t.Errorf("bodyIdle(1s) = %v, want 500ms (the default)", got)
	}
	prev := time.Duration(0)
	for _, s := range []int{1, 2, 3, 10, 60} {
		got := bodyIdle(time.Duration(s) * time.Second)
		if got <= prev {
			t.Errorf("bodyIdle(%ds) = %v: doesn't grow with the timeout (previous %v)", s, got, prev)
		}
		prev = got
	}

	// A slow device: the headers at once, then a pause, then the page, then
	// it closes the connection (the end of a body with no length).
	pause := 150 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, bufrw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = bufrw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n")
		_ = bufrw.Flush()
		select {
		case <-time.After(pause):
		case <-r.Context().Done():
			return
		}
		_, _ = conn.Write([]byte("<html><head><title>Slow Device</title></head><body>hi</body></html>"))
	}))
	t.Cleanup(srv.Close)
	port := portOf(t, srv.URL)

	// A short timeout: the pause is longer than its idle cut, so the page is
	// left out as not finished loading.
	short := 2 * pause / 3
	s, err := httpGetProbe(context.Background(), "127.0.0.1", port, "/", false, short)
	if err != nil {
		t.Fatal(err)
	}
	if why, want := WebPageProblem(s), (scanfacts.LeftOut{Reason: scanfacts.LeftOutUnfinished, FetchFailure: scanfacts.FetchTooLong}); why == nil || *why != want {
		t.Errorf("timeout %v: %+v, want %+v", short, why, want)
	}
	// The timeout raised: the same page arrives whole and is listed.
	raised := 4 * pause
	s, err = httpGetProbe(context.Background(), "127.0.0.1", port, "/", false, raised)
	if err != nil {
		t.Fatal(err)
	}
	if s.BodyErr != nil || !strings.Contains(string(s.Body), "Slow Device") {
		t.Fatalf("timeout %v: body=%q err=%v, want the whole page", raised, s.Body, s.BodyErr)
	}
	if why := WebPageProblem(s); why != nil {
		t.Errorf("timeout %v: %+v, want listed", raised, why)
	}
}

// A path an app check asked for first (its 404 body not read) gives the
// generic web-page check the same Not listed line as when that check asked
// first and read the body: whichever asks first, the verdict is the same.
func TestBodyNotReadGivesTheSameVerdict(t *testing.T) {
	srv := newRawServer(t, "", func(path string) string {
		if path == "/" {
			return "HTTP/1.1 302 Found\r\nLocation: /setup\r\nContent-Length: 0\r\n\r\n"
		}
		return noLength("404 Not Found", "text/html", "<html>no /setup here</html>")
	})
	timeout := testRequestTimeout
	run := func(checkFirst bool) scanfacts.LeftOut {
		t.Helper()
		p := newHostProbe("127.0.0.1", timeout)
		p.OpenPorts = []int{srv.port}
		root, err := httpGetProbe(context.Background(), "127.0.0.1", srv.port, "/", false, timeout)
		if err != nil || root.Status != http.StatusFound {
			t.Fatalf("root: snap=%+v err=%v", root, err)
		}
		p.HTTPResponses[srv.port] = root
		if checkFirst {
			if followRootRedirect(context.Background(), p, srv.port, root) != nil {
				t.Fatal("a 404 redirect target matched")
			}
			if s, err := p.HTTP(context.Background(), srv.port, "/setup"); err != nil || !s.BodyNotRead {
				t.Fatalf("the app check's answer wasn't the one kept: snap=%+v err=%v", s, err)
			}
		}
		hits := httpFallbackDetector{}.Run(context.Background(), p)
		if len(hits) != 1 || hits[0].LeftOut == nil {
			t.Fatalf("fallback hits = %+v, want one Not listed line", hits)
		}
		return *hits[0].LeftOut
	}
	first, second := run(true), run(false)
	if first != second {
		t.Errorf("app check first: %+v; fallback first: %+v", first, second)
	}
}
