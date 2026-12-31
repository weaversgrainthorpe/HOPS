package safemode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The "HOPS is updating" page (owner, 2026-12-05: "Yes, show an 'updating' page"): one page for everyone, every
// path, 503, no reasons, reloading by itself, with how long it has been updating; /api/ answers JSON a waiting
// page can tell from "can't start safely".
func TestUpdatingPageAnswersEveryPath(t *testing.T) {
	started := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	now := started.Add(65 * time.Second)
	h := UpdatingHandler(started, func() time.Time { return now })
	for _, p := range []string{"/", "/settings/backups", "/home", "/_app/immutable/start.js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		page := rec.Body.String()
		if rec.Code != 503 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s: %d %q", p, rec.Code, rec.Header().Get("Content-Type"))
		}
		if csp := rec.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'" {
			t.Fatalf("%s: CSP %q", p, csp)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: may be cached", p)
		}
		// HOPS's own 503, marked as HOPS's: the browser's offline copy passes it on (a proxy's has no mark).
		if rec.Header().Get(AnswerHeader) != "1" {
			t.Fatalf("%s: not marked as HOPS's answer", p)
		}
		for _, want := range []string{
			"<title>HOPS is updating</title>",
			"<h1>HOPS is updating</h1>",
			`<meta http-equiv="refresh" content="5">`,
			updatingLeadText,
			"It has been updating for 1 minute 5 seconds.",
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: page lacks %q", p, want)
			}
		}
		for _, never := range []string{"<script", "<link", "http://", "https://", "<form", "Sign in", updatingLongText} {
			if strings.Contains(page, never) {
				t.Errorf("%s: page has %q", p, never)
			}
		}
	}
	// Past 10 minutes it says where to look, still giving no reason.
	now = started.Add(11 * time.Minute)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	for _, want := range []string{"It has been updating for 11 minutes.", updatingLongText} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("after 11 minutes the page lacks %q", want)
		}
	}
	// /api/: 503 JSON, "updating" and for how long in whole seconds on HOPS's clock (a waiting page words it with
	// the shared duration words: restartHops.ts updatingText), nothing else.
	for _, p := range []string{"/api/health", "/api/config"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		var body map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if rec.Code != 503 || len(body) != 2 || body["status"] != "updating" || body["seconds"] != float64(660) || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: %d %v", p, rec.Code, body)
		}
	}
}

// A Restart HOPS that also moves HOPS to a new port, while a restore waits (phase 3.6e; 3.6c dispatch item 8): the
// settings page checks the new port with the restart probe picture (it may only show pictures from there, never read
// it). While the new start updates, the probe is a picture that says so: UpdatingProbeWidth wide, and one pixel taller
// than the seconds it has been updating (on HOPS's own clock), so the page keeps waiting and says for how long, never
// "hasn't heard from it for a minute". The ready HOPS's probe is 1 pixel wide (api.handleRestartProbe).
func TestTheUpdatingPagesProbeSaysItIsUpdatingAndForHowLong(t *testing.T) {
	started := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	now := started.Add(65 * time.Second)
	h := UpdatingHandler(started, func() time.Time { return now })
	probe := func() image.Config {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/restart-probe.png?not=old-boot&t=1", nil))
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("the probe: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
		c, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := probe(); c.Width != UpdatingProbeWidth || c.Height != 66 {
		t.Fatalf("after 65 s: %d×%d", c.Width, c.Height)
	}
	now = started.Add(48 * time.Hour) // capped: never a picture too big for a small computer
	if c := probe(); c.Width != UpdatingProbeWidth || c.Height != updatingProbeMaxSeconds+1 {
		t.Fatalf("after 2 days: %d×%d", c.Width, c.Height)
	}
	// Every other /api/ address still answers that it is updating.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/restart-probe.png.bak", nil))
	if rec.Code != 503 {
		t.Fatalf("another address: %d", rec.Code)
	}
}

// The panels waiting for a restart say the page's "taking longer" line after the same time (restartHops.ts): both
// pass testdata/updating_words.json.
func TestUpdatingWordsShared(t *testing.T) {
	raw, err := os.ReadFile("testdata/updating_words.json")
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		LongAfterSeconds int    `json:"longAfterSeconds"`
		LongText         string `json:"longText"`
		ProbeWidth       int    `json:"probeWidth"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	if time.Duration(w.LongAfterSeconds)*time.Second != updatingLong || w.LongText != updatingLongText {
		t.Fatalf("the page says %q after %s; the shared words say %q after %d s", updatingLongText, updatingLong, w.LongText, w.LongAfterSeconds)
	}
	if w.ProbeWidth != UpdatingProbeWidth {
		t.Fatalf("the updating probe is %d wide; the shared cases say %d", UpdatingProbeWidth, w.ProbeWidth)
	}
}

// fetchOnce is one request on a new connection: the body, or the error (a browser seeing "can't connect").
func fetchOnce(url string) (string, error) {
	c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	r, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	return string(b), err
}

// asker asks for url without a pause, on a connection of its own each time, recording every answer and every
// error: started is closed once it has 5 answers; it stops once it has had until 5 times (or after 10 s), and wait
// gives what it saw.
func asker(url, until string) (started <-chan struct{}, wait func() ([]string, []error)) {
	var answers []string
	var errs []error
	first, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		deadline := time.Now().Add(10 * time.Second)
		seen := 0
		for seen < 5 && time.Now().Before(deadline) {
			body, err := fetchOnce(url)
			if err != nil {
				errs = append(errs, err)
			} else {
				answers = append(answers, body)
				if strings.Contains(body, until) {
					seen++
				}
			}
			if len(answers) == 5 {
				close(first)
			}
		}
		if len(answers) < 5 {
			close(first)
		}
	}()
	return first, func() ([]string, []error) {
		<-done
		return answers, errs
	}
}

// mustAnswer asks url once: its answer has want.
func mustAnswer(t *testing.T, url, want string) {
	t.Helper()
	body, err := fetchOnce(url)
	if err != nil || !strings.Contains(body, want) {
		t.Fatalf("%s: %v, answer lacks %q", url, err, want)
	}
}

// The listener is handed over to the next server with no gap: a browser asking all the while sees the updating
// page, then the next server's answers, and never "can't connect" or the updating page again.
func TestUpdatingHandsOverItsListenerWithNoGap(t *testing.T) {
	u, err := StartUpdating("127.0.0.1:0", "test step")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + u.ln.real.Addr().String() + "/"
	mustAnswer(t, url, "HOPS is updating")
	started, wait := asker(url, "the real HOPS")
	<-started
	ln := u.Handover()
	if ln == nil {
		t.Fatal("no listener handed over")
	}
	if again := u.Handover(); again != nil {
		t.Fatal("the listener was handed over twice")
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the real HOPS") })}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	answers, errs := wait()
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
	if len(errs) > 0 {
		t.Fatalf("%d of %d requests failed while the listener was handed over, first: %v", len(errs), len(errs)+len(answers), errs[0])
	}
	real := false
	for _, a := range answers {
		switch {
		case strings.Contains(a, "the real HOPS"):
			real = true
		case strings.Contains(a, "HOPS is updating"):
			if real {
				t.Fatal("the updating page answered after the real server had")
			}
		default:
			t.Fatalf("answer %q", a)
		}
	}
	if !real {
		t.Fatal("the real server never answered")
	}
}

// Stop closes the page and frees its address (a start that serves on another address); nil does nothing.
func TestUpdatingStopFreesTheAddress(t *testing.T) {
	u, err := StartUpdating("127.0.0.1:0", "test step")
	if err != nil {
		t.Fatal(err)
	}
	addr := u.ln.real.Addr().String()
	u.Stop()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("the address is still taken after Stop: %v", err)
	}
	ln.Close()
	if u.Handover() != nil {
		t.Fatal("a stopped page handed over a listener")
	}
	var none *Updating
	none.Stop()
	if none.Handover() != nil || none.Holds(addr) {
		t.Fatal("no page holds nothing")
	}
}

// An address that can't be used is an error for the caller (it logs it and goes on with the step).
func TestUpdatingOnATakenAddressIsAnError(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	if u, err := StartUpdating(taken.Addr().String(), "test step"); err == nil {
		u.Stop()
		t.Fatal("the page started on a taken address")
	}
}

// The "can't start safely" page takes over the updating page's listener: a browser asking sees updating, then
// that page, never "can't connect".
func TestSafeModeTakesOverTheUpdatingPage(t *testing.T) {
	u, err := StartUpdating("127.0.0.1:0", "test step")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + u.ln.real.Addr().String() + "/"
	mustAnswer(t, url, "HOPS is updating")
	started, wait := asker(url, "HOPS isn't available right now.")
	<-started
	unsafe, _ := unsafeState(t)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- ServeListener(ctx, u.Handover(), unsafe, Options{}) }()
	answers, errs := wait()
	cancel()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if len(errs) > 0 {
		t.Fatalf("%d requests failed while the page was handed over, first: %v", len(errs), errs[0])
	}
	if len(answers) == 0 || !strings.Contains(answers[len(answers)-1], "HOPS isn't available right now.") {
		t.Fatal("the can't-start page never answered")
	}
}

// tiredListener answers its first Accept with "too many open files", as a computer short of them does for a moment.
type tiredListener struct {
	net.Listener
	once sync.Once
}

func (l *tiredListener) Accept() (net.Conn, error) {
	var err error
	l.once.Do(func() {
		err = &net.OpError{Op: "accept", Net: "tcp", Err: os.NewSyscallError("accept4", syscall.EMFILE)}
	})
	if err != nil {
		return nil, err
	}
	return l.Listener.Accept()
}

// A passing "too many open files" never ends the listener the updating page handed over (A20-3): HOPS answers again once
// it has passed, as with a listener of its own.
func TestAPassingAcceptErrorDoesntEndTheSharedListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	view := share(&tiredListener{Listener: ln}).view()
	view.owner = true
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(view) }()
	t.Cleanup(func() { _ = srv.Close() })
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get("http://" + ln.Addr().String() + "/")
	if err != nil {
		t.Fatalf("HOPS answers nobody after one passing error: %v", err)
	}
	resp.Body.Close()
}
