// Package api is the HOPS helper's local HTTP API, on 127.0.0.1 only.
//
// A HOPS page calls it straight from the browser. Every response carries
// CORS for the request's Origin and Access-Control-Allow-Private-Network, so
// Chrome's Private Network Access preflight passes. Apart from GET /v1/hello
// and POST /v1/pair, a request must come from a connected Origin (else 403
// origin-not-allowed) and carry that Origin's token in X-HOPS-Helper-Token
// (else 401 not-connected).
//
// Runs are kept apart per Origin: the runner's tile key is
// "<origin> <tileKey>", so two HOPS servers with the same dashboard and tile
// IDs never share, see or stop each other's runs.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/prompt"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// TokenHeader carries a connection's token.
const TokenHeader = "X-HOPS-Helper-Token"

// DefaultPorts are tried in this order; HOPS tries them in the same order.
var DefaultPorts = []int{47821, 47822, 47823}

const (
	maxBody        = 64 << 10
	maxAction      = 200
	maxTileKey     = 400
	maxStopAfter   = 10080 * 60 // 7 days, as the tile's stopAfterMinutes
	denyCooldown   = 10 * time.Second
	heartbeatEvery = 15 * time.Second
)

// Config is what the server works with.
type Config struct {
	Version, Account string
	GOOS, GOARCH     string
	Store            *settings.Store
	Runner           *runner.Runner
	Asker            prompt.Asker
	// Pages serves the helper's own prompt pages under prompt.PagePrefix,
	// with no Origin or token check (they have their own nonce). May be nil.
	Pages http.Handler
	// TimeScale divides stopAfter durations. It is 1 except under the
	// dev-only --test-time-scale flag.
	TimeScale float64
}

// Server is the local API.
type Server struct {
	cfg Config
	mux *http.ServeMux

	askMu sync.Mutex // one dialog at a time

	mu       sync.Mutex
	deniedAt map[string]time.Time
}

// New returns the API handler.
func New(cfg Config) *Server {
	if cfg.TimeScale <= 0 {
		cfg.TimeScale = 1
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), deniedAt: map[string]time.Time{}}
	s.mux.HandleFunc("GET /v1/hello", s.hello)
	s.mux.HandleFunc("POST /v1/pair", s.pair)
	s.mux.HandleFunc("POST /v1/unpair", s.authed(s.unpair))
	s.mux.HandleFunc("GET /v1/actions", s.authed(s.listActions))
	s.mux.HandleFunc("POST /v1/folder/choose", s.authed(s.chooseFolder))
	s.mux.HandleFunc("POST /v1/folder/open", s.authed(s.openFolder))
	s.mux.HandleFunc("POST /v1/runs", s.authed(s.startRun))
	s.mux.HandleFunc("GET /v1/runs", s.authed(s.listRuns))
	s.mux.HandleFunc("GET /v1/runs/{id}/stream", s.authed(s.streamRun))
	s.mux.HandleFunc("POST /v1/runs/{id}/stop", s.authed(s.stopRun))
	return s
}

// Listen binds the first free port of ports on 127.0.0.1 only.
func Listen(ports []int) (net.Listener, error) {
	var errs []error
	for _, p := range ports {
		ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err == nil {
			return ln, nil
		}
		errs = append(errs, err)
	}
	names := make([]string, len(ports))
	for i, p := range ports {
		names[i] = strconv.Itoa(p)
	}
	return nil, fmt.Errorf("none of the HOPS helper's ports (%s) is free on 127.0.0.1: %w", strings.Join(names, ", "), errors.Join(errs...))
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Private-Network", "true")
	h.Add("Vary", "Origin")
	origin := r.Header.Get("Origin")
	if origin != "" {
		h.Set("Access-Control-Allow-Origin", origin)
	}
	// A page on another name that resolves to 127.0.0.1 (DNS rebinding)
	// must not reach the API, not even hello.
	if !loopbackHost(r.Host) {
		writeError(w, http.StatusForbidden, "bad-host", "")
		return
	}
	if r.Method == http.MethodOptions {
		h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type, "+TokenHeader+", Last-Event-ID")
		h.Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if strings.HasPrefix(r.URL.Path, prompt.PagePrefix) && s.cfg.Pages != nil {
		h.Del("Access-Control-Allow-Origin") // the pages are not for other sites
		s.cfg.Pages.ServeHTTP(w, r)
		return
	}
	s.mux.ServeHTTP(&notFoundJSON{ResponseWriter: w}, r)
}

// notFoundJSON turns the mux's plain-text 404/405 into JSON errors.
type notFoundJSON struct {
	http.ResponseWriter
	replaced bool
}

func (n *notFoundJSON) WriteHeader(code int) {
	if (code == http.StatusNotFound || code == http.StatusMethodNotAllowed) && n.Header().Get("Content-Type") == "text/plain; charset=utf-8" {
		n.replaced = true
		name := "not-found"
		if code == http.StatusMethodNotAllowed {
			name = "method-not-allowed"
		}
		writeError(n.ResponseWriter, code, name, "")
		return
	}
	n.ResponseWriter.WriteHeader(code)
}

func (n *notFoundJSON) Write(b []byte) (int, error) {
	if n.replaced {
		return len(b), nil
	}
	return n.ResponseWriter.Write(b)
}

func (n *notFoundJSON) Flush() {
	if f, ok := n.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (n *notFoundJSON) Unwrap() http.ResponseWriter { return n.ResponseWriter }

func loopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "127.0.0.1" || host == "localhost"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, name, reason string) {
	body := map[string]string{"error": name}
	if reason != "" {
		body["reason"] = reason
	}
	writeJSON(w, code, body)
}

// authed checks the Origin is connected (403) and the token is its (401).
func (s *Server) authed(next func(w http.ResponseWriter, r *http.Request, origin string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" || !s.cfg.Store.HasOrigin(origin) {
			writeError(w, http.StatusForbidden, "origin-not-allowed", "")
			return
		}
		if !s.cfg.Store.Valid(origin, r.Header.Get(TokenHeader)) {
			writeError(w, http.StatusUnauthorized, "not-connected", "")
			return
		}
		next(w, r, origin)
	}
}

// ---- hello, pair, unpair ----------------------------------------------------

func (s *Server) hello(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	body := map[string]any{
		"app":     "hops-helper",
		"version": s.cfg.Version,
		"os":      s.cfg.GOOS,
		"arch":    s.cfg.GOARCH,
		"account": s.cfg.Account,
		// Connected means this browser can use the helper: its Origin is
		// connected and the token it sent is that Origin's.
		"connected": origin != "" && s.cfg.Store.Valid(origin, r.Header.Get(TokenHeader)),
	}
	if p := s.cfg.Store.Problem(); p != "" {
		body["problem"] = p
	}
	writeJSON(w, http.StatusOK, body)
}

// validOrigin accepts what a browser sends as Origin for a web page:
// http(s)://host[:port], nothing more.
func validOrigin(o string) bool {
	u, err := url.Parse(o)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return o == u.Scheme+"://"+u.Host && !strings.ContainsAny(o, " \t\r\n<>\"'`\\")
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if !validOrigin(origin) {
		writeError(w, http.StatusBadRequest, "bad-origin", "Connecting needs a HOPS page's web address (http or https).")
		return
	}
	s.mu.Lock()
	recent := time.Since(s.deniedAt[origin]) < denyCooldown
	s.mu.Unlock()
	if recent { // no stream of dialogs from one site
		writeError(w, http.StatusForbidden, "denied", "")
		return
	}

	s.askMu.Lock()
	ok, err := s.cfg.Asker.AskAllow(origin)
	s.askMu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-ask", err.Error())
		return
	}
	if !ok {
		s.mu.Lock()
		s.deniedAt[origin] = time.Now()
		s.mu.Unlock()
		writeError(w, http.StatusForbidden, "denied", "")
		return
	}
	if r.Context().Err() != nil {
		return // the page went away; keep no token nobody received
	}
	token, err := s.cfg.Store.Connect(origin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-save", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Server) unpair(w http.ResponseWriter, r *http.Request, origin string) {
	if err := s.cfg.Store.Disconnect(origin, r.Header.Get(TokenHeader)); err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-save", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- actions and folder -----------------------------------------------------

func (s *Server) listActions(w http.ResponseWriter, r *http.Request, origin string) {
	l, err := actions.List(s.cfg.Store.Folder(), s.cfg.GOOS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-list", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) chooseFolder(w http.ResponseWriter, r *http.Request, origin string) {
	start := s.cfg.Store.Folder()
	if fi, err := os.Stat(start); err != nil || !fi.IsDir() {
		start, _ = os.UserHomeDir()
	}
	s.askMu.Lock()
	dir, err := s.cfg.Asker.ChooseFolder(start)
	s.askMu.Unlock()
	if errors.Is(err, prompt.ErrCancelled) {
		writeError(w, http.StatusConflict, "cancelled", "")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-ask", err.Error())
		return
	}
	if err := s.cfg.Store.SetFolder(dir); err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-save", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"folder": dir})
}

func (s *Server) openFolder(w http.ResponseWriter, r *http.Request, origin string) {
	dir := s.cfg.Store.Folder()
	if dir == "" {
		writeError(w, http.StatusConflict, "no-folder", "No HOPS actions folder is set.")
		return
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		why := "it isn't a folder"
		if err != nil {
			why = err.Error()
		}
		writeError(w, http.StatusConflict, "no-folder", fmt.Sprintf("The HOPS actions folder %s can't be opened: %s", dir, why))
		return
	}
	if err := s.cfg.Asker.OpenFolder(dir); err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-open", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- runs --------------------------------------------------------------------

func runKey(origin, tileKey string) string { return origin + " " + tileKey }

type startReq struct {
	Action           string `json:"action"`
	TileKey          string `json:"tileKey"`
	StopAfterSeconds *int64 `json:"stopAfterSeconds"`
}

func (q startReq) check() string {
	switch {
	case q.Action == "" || len(q.Action) > maxAction:
		return fmt.Sprintf("action must be 1 to %d characters", maxAction)
	case strings.ContainsAny(q.Action, `/\`):
		return "action is a name, not a path"
	case q.TileKey == "" || len(q.TileKey) > maxTileKey:
		return fmt.Sprintf("tileKey must be 1 to %d characters", maxTileKey)
	case q.StopAfterSeconds != nil && (*q.StopAfterSeconds < 1 || *q.StopAfterSeconds > maxStopAfter):
		return fmt.Sprintf("stopAfterSeconds must be 1 to %d", maxStopAfter)
	}
	return ""
}

func (s *Server) startRun(w http.ResponseWriter, r *http.Request, origin string) {
	var q startReq
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err == nil {
		err = json.Unmarshal(body, &q)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad-request", "The request isn't valid JSON: "+err.Error())
		return
	}
	if why := q.check(); why != "" {
		writeError(w, http.StatusBadRequest, "bad-request", why)
		return
	}
	folder := s.cfg.Store.Folder()
	l, err := actions.List(folder, s.cfg.GOOS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-list", err.Error())
		return
	}
	a := actions.Action{Name: q.Action} // no File: the run ends missing-action
	for _, c := range l.Actions {
		if c.Name == q.Action || (s.cfg.GOOS != "linux" && strings.EqualFold(c.Name, q.Action)) {
			a = c
			break
		}
	}
	var stopAfter time.Duration
	if q.StopAfterSeconds != nil {
		stopAfter = time.Duration(float64(*q.StopAfterSeconds) * float64(time.Second) / s.cfg.TimeScale)
	}
	id, existing, err := s.cfg.Runner.Start(runKey(origin, q.TileKey), a, folder, stopAfter)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad-request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runId": id, "existing": existing})
}

// runsOf lists origin's runs with the origin taken off their tile keys.
func (s *Server) runsOf(origin string) []runner.RunInfo {
	out := []runner.RunInfo{}
	for _, ri := range s.cfg.Runner.Runs() {
		o, tk, _ := strings.Cut(ri.TileKey, " ")
		if o == origin {
			ri.TileKey = tk
			out = append(out, ri)
		}
	}
	return out
}

func (s *Server) owns(origin, runID string) bool {
	for _, ri := range s.runsOf(origin) {
		if ri.RunID == runID {
			return true
		}
	}
	return false
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request, origin string) {
	writeJSON(w, http.StatusOK, s.runsOf(origin))
}

func (s *Server) stopRun(w http.ResponseWriter, r *http.Request, origin string) {
	id := r.PathValue("id")
	if !s.owns(origin, id) {
		writeError(w, http.StatusNotFound, "no-such-run", "")
		return
	}
	if err := s.cfg.Runner.Stop(id); err != nil {
		writeError(w, http.StatusNotFound, "no-such-run", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// streamRun sends a run as server-sent events: what is kept first, then live
// lines, then end. Each event's id is its Seq; a reconnect with
// Last-Event-ID resumes after it with no repeats. If the runner cuts this
// stream off for falling behind, it resubscribes and carries on from the
// last Seq sent; lines trimmed meanwhile show as the trimmed note.
//
// Browsers' EventSource can't send the token header, so HOPS reads this
// with fetch and sends Last-Event-ID itself.
func (s *Server) streamRun(w http.ResponseWriter, r *http.Request, origin string) {
	id := r.PathValue("id")
	if !s.owns(origin, id) {
		writeError(w, http.StatusNotFound, "no-such-run", "")
		return
	}
	var last uint64
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad-request", "Last-Event-ID must be a number")
			return
		}
		last = n
	}
	fl, _ := w.(http.Flusher)
	flush := func() {
		if fl != nil {
			fl.Flush()
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")

	started := false
	heartbeat := time.NewTicker(heartbeatEvery)
	defer heartbeat.Stop()
	for {
		replay, live, cancel, ok := s.cfg.Runner.Subscribe(id)
		if !ok {
			if !started {
				writeError(w, http.StatusNotFound, "no-such-run", "")
			}
			return // expired while we streamed: the client sees no end and asks again
		}
		if !started {
			w.WriteHeader(http.StatusOK)
			started = true
		}
		send := func(e runner.Event) (ended bool, err error) {
			if e.Seq <= last {
				return false, nil
			}
			if err := writeEvent(w, e); err != nil {
				return false, err
			}
			last = e.Seq
			return e.Kind == "end", nil
		}
		for _, e := range replay {
			ended, err := send(e)
			if err != nil || ended {
				flush()
				cancel()
				return
			}
		}
		flush()
	live:
		for {
			select {
			case e, open := <-live:
				if !open {
					break live // cut off for falling behind: resubscribe
				}
				ended, err := send(e)
				if err != nil || ended {
					flush()
					cancel()
					return
				}
				if len(live) == 0 {
					flush()
				}
			case <-heartbeat.C:
				if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
					cancel()
					return
				}
				flush()
			case <-r.Context().Done():
				cancel()
				return
			}
		}
		cancel()
	}
}

func writeEvent(w io.Writer, e runner.Event) error {
	var data []byte
	var err error
	switch e.Kind {
	case "end":
		data, err = json.Marshal(e.End)
	default:
		data, err = json.Marshal(map[string]string{"line": e.Line})
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.Seq, e.Kind, data)
	return err
}
