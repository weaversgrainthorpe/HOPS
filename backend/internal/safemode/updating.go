package safemode

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"image"
	"image/png"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The "HOPS is updating" page (owner, 2026-12-05: "Yes, show an 'updating' page"): while a start-up step that can
// take a while runs before HOPS serves (an upgrade, or applying a restore of an older backup), HOPS answers every
// address with this page instead of a silent "can't connect". It is the "can't start safely" page's pattern: its
// look (pageStyle), a page of its own with no script, every route 503, served on its own listener before the
// database is open. It is one page for everyone and gives no reasons (no one can sign in yet): only that HOPS is
// updating, that the page reloads by itself, and for how long it has been updating. When the step ends, its
// listener is handed to the next server (HOPS itself, or the "can't start safely" page when the step failed), so a
// browser asking all the while never sees "can't connect".

// Words of the page (plain words, R4).
const (
	updatingTitle    = "HOPS is updating"
	updatingLeadText = "It will be ready shortly. This page reloads by itself until then."
	updatingLongText = "This is taking longer than usual. If you run this HOPS, its log says what it is doing."
	// updatingLong is when the page starts to say where to look. The panels waiting for a restart say the same line
	// after the same time: Twin of the browser's UPDATING_LONG_SECONDS and UPDATING_LONG_TEXT (restartHops.ts);
	// shared cases: backend/internal/safemode/testdata/updating_words.json.
	updatingLong = 10 * time.Minute
	// updatingReloadSeconds is how often the page reloads itself.
	updatingReloadSeconds = "5"
	// updatingLogEvery is how often the log says the step is still running.
	updatingLogEvery = 5 * time.Minute
)

var updatingPage = template.Must(template.New("updating").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="` + updatingReloadSeconds + `">
<title>` + updatingTitle + `</title>
<style>
` + pageStyle + `
</style></head>
<body><main>
<h1>` + updatingTitle + `</h1>
<p>` + updatingLeadText + `</p>
<p>It has been updating for {{.For}}.</p>
{{if .Long}}<p>` + updatingLongText + `</p>{{end}}
</main></body></html>
`))

// UpdatingHandler answers every request with the updating page (503), and /api/ with {"status":"updating",
// "seconds":N}, which a page waiting for a restart tells from the "can't start safely" page's answer and words as
// this page does (restartHops.ts updatingText; testdata/updating_words.json). started is when the step began; now
// is HOPS's clock.
func UpdatingHandler(started time.Time, now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(AnswerHeader, "1")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", updatingReloadSeconds)
		SetSharedHeaders(w.Header())
		running := now().Sub(started)
		if isProbe(r) {
			w.Header().Set("Content-Type", "image/png")
			if _, err := w.Write(updatingProbe(running)); err != nil {
				slog.Warn("updating page: cannot write the restart probe picture", "component", "safemode", "error", err)
			}
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			// seconds: how long it has been updating, on HOPS's own clock (one clock, tenet 13), for a waiting page
			// to word as this page does.
			body := struct {
				Status  string `json:"status"`
				Seconds int64  `json:"seconds"`
			}{"updating", int64(max(running, 0) / time.Second)}
			if err := json.NewEncoder(w).Encode(body); err != nil {
				slog.Warn("updating page: cannot write the JSON response", "component", "safemode", "error", err)
			}
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'")
		w.WriteHeader(http.StatusServiceUnavailable)
		if err := updatingPage.Execute(w, map[string]interface{}{"For": hopstime.DurationWords(running), "Long": running >= updatingLong}); err != nil {
			slog.Warn("updating page: cannot render the page", "component", "safemode", "error", err)
		}
	})
}

// restartProbePath is the restart probe picture's address (api.handleRestartProbe serves it once HOPS is ready).
const restartProbePath = "/api/restart-probe.png"

// UpdatingProbeWidth is how wide the restart probe picture is while HOPS updates (phase 3.6e). A page waiting for HOPS
// at a new port can only show a picture from there, never read it (its content security policy), so the picture's
// size is the answer: 1 pixel wide once HOPS is ready (api.handleRestartProbe), this wide while it updates, and one
// pixel taller than the seconds it has been updating, on HOPS's own clock (tenet 13). Twin of the browser's
// UPDATING_PROBE_WIDTH (restartHops.ts); shared cases: backend/internal/safemode/testdata/updating_words.json.
const UpdatingProbeWidth = 2

// CantStartProbeWidth is how wide the restart probe picture is when the new start couldn't start safely and serves
// the can't-start page instead (review 3.6e F4): HOPS answers, so the page waiting for it says it restarted but
// couldn't start safely, and where to look, never "hasn't been seen". It says nothing of why: that is for the signed-in
// admin on the page itself (R2). Twin of the browser's CANT_START_PROBE_WIDTH (restartHops.ts); shared cases:
// backend/internal/safemode/testdata/updating_words.json.
const CantStartProbeWidth = 3

// probePicture is a blank PNG picture w by h pixels.
func probePicture(w, h int, what string) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		slog.Warn(what+": cannot make the restart probe picture", "component", "safemode", "error", err)
	}
	return b.Bytes()
}

// isProbe: r asks for the restart probe picture.
func isProbe(r *http.Request) bool {
	return r.URL.Path == restartProbePath && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// updatingProbeMaxSeconds caps the picture's height (a day), so it stays small on the smallest computer.
const updatingProbeMaxSeconds = 24 * 60 * 60

// updatingProbe is the restart probe picture after running time updating.
func updatingProbe(running time.Duration) []byte {
	secs := min(max(int(running/time.Second), 0), updatingProbeMaxSeconds)
	return probePicture(UpdatingProbeWidth, secs+1, "updating page")
}

// Updating is the updating page while it is served.
type Updating struct {
	addr string
	ln   *sharedListener
	view *listenerView
	srv  *http.Server
	done chan struct{} // closed when the page has stopped accepting connections
	quit chan struct{} // ends the "still updating" log lines
	// open counts the page's connections still being answered: the hand-over waits for them (an http.Server's
	// Shutdown would drop one accepted just before it, unanswered).
	open sync.WaitGroup
	mu   sync.Mutex
	gone bool // handed over or stopped
}

// StartUpdating serves the updating page on addr while step (its words for the log) runs. An address that can't
// be used is returned as an error: the caller logs it and goes on with the step (the browser sees "can't connect",
// as before there was this page).
func StartUpdating(addr, step string) (*Updating, error) {
	real, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	u := &Updating{addr: addr, ln: share(real), done: make(chan struct{}), quit: make(chan struct{})}
	u.view = u.ln.view()
	u.srv = &http.Server{Handler: UpdatingHandler(started, time.Now), ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(_ net.Conn, st http.ConnState) {
			switch st {
			case http.StateNew:
				u.open.Add(1)
			case http.StateClosed, http.StateHijacked:
				u.open.Done()
			}
		}}
	// Each answer on a connection of its own: at the hand-over no connection is left idle with this page.
	u.srv.SetKeepAlivesEnabled(false)
	slog.Info("serving the 'HOPS is updating' page until HOPS is ready", "component", "safemode", "addr", real.Addr().String(), "step", step)
	go func() {
		defer close(u.done)
		// The hand-over closes the page's view of the listener: net.ErrClosed is the page's normal end.
		if err := u.srv.Serve(u.view); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Error("the 'HOPS is updating' page stopped", "component", "safemode", "error", err)
		}
	}()
	go func() { // #nosec G118 -- ends with the page (quit)
		t := time.NewTicker(updatingLogEvery)
		defer t.Stop()
		for {
			select {
			case <-u.quit:
				return
			case <-t.C:
				slog.Warn("HOPS is still updating", "component", "safemode", "step", step, "for", hopstime.DurationWords(time.Since(started)))
			}
		}
	}()
	return u, nil
}

// Holds reports whether the page is served on addr (the address as it was asked for), so the next server can take
// its listener over.
func (u *Updating) Holds(addr string) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.gone && u.addr == addr
}

// Handover stops the page and gives its listener, still open, to the next server: connections that arrive
// meanwhile wait for it. nil once handed over or stopped.
func (u *Updating) Handover() net.Listener {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.gone {
		return nil
	}
	u.gone = true
	close(u.quit)
	// No new connection for the page (its view only: the listener stays open), then its last answers are
	// written; each connection carries one answer (no keep-alive), so none waits for another request.
	_ = u.view.Close() // the page's view: closing it can't fail
	<-u.done
	answered := make(chan struct{})
	go func() { u.open.Wait(); close(answered) }()
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		slog.Warn("the 'HOPS is updating' page didn't finish its last answers in 5 seconds; closing them", "component", "safemode")
		if err := u.srv.Close(); err != nil {
			slog.Warn("couldn't close the 'HOPS is updating' page's last connections", "component", "safemode", "error", err)
		}
	}
	next := u.ln.view()
	next.owner = true
	return next
}

// Stop stops the page and closes its listener (the next server listens on another address). Nothing when it was
// handed over or stopped.
func (u *Updating) Stop() {
	if ln := u.Handover(); ln != nil {
		if err := ln.Close(); err != nil {
			slog.Warn("couldn't close the 'HOPS is updating' page's listener", "component", "safemode", "error", err)
		}
	}
}

// sharedListener accepts connections on one listener for a server at a time: each server gets a view, and closing
// a view stops that server only. Connections accepted between two servers wait for the next one. Closing the
// listener itself (Close on the last view handed over) ends it.
type sharedListener struct {
	real  net.Listener
	conns chan net.Conn
	ended chan struct{} // closed when accepting ended
	err   error         // why accepting ended (read after ended is closed)
}

func share(real net.Listener) *sharedListener {
	s := &sharedListener{real: real, conns: make(chan net.Conn), ended: make(chan struct{})}
	go func() {
		defer close(s.ended)
		for {
			c, err := real.Accept()
			if ne, ok := err.(net.Error); ok && ne.Temporary() { // too many open files, say: wait and go on, as Go's own server does
				slog.Warn("couldn't take a connection; trying again in 1 second", "component", "safemode", "error", err)
				time.Sleep(time.Second)
				continue
			}
			if err != nil {
				s.err = err
				return
			}
			s.conns <- c
		}
	}()
	return s
}

func (s *sharedListener) view() *listenerView {
	return &listenerView{s: s, closed: make(chan struct{})}
}

// listenerView is one server's share of a sharedListener. Close stops only this view, except on the view handed
// over by Handover (owner), whose server owns the listener from then on: its Close closes it.
type listenerView struct {
	s      *sharedListener
	closed chan struct{}
	once   sync.Once
	owner  bool
}

func (v *listenerView) Accept() (net.Conn, error) {
	select {
	case <-v.closed:
		return nil, net.ErrClosed
	default:
	}
	select {
	case c := <-v.s.conns:
		return c, nil
	case <-v.closed:
		return nil, net.ErrClosed
	case <-v.s.ended:
		return nil, v.s.err
	}
}

// Close stops this view. The page's own view leaves the listener open for the next server; the view handed over
// closes it.
func (v *listenerView) Close() error {
	first := false
	v.once.Do(func() { close(v.closed); first = true })
	if first && v.owner {
		return v.s.real.Close()
	}
	return nil
}

func (v *listenerView) Addr() net.Addr { return v.s.real.Addr() }
