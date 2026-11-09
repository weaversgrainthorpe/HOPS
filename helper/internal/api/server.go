// Package api is the HOPS helper's local HTTP API, on 127.0.0.1 only.
//
// A HOPS page calls it straight from the browser. Every response carries
// CORS for the request's Origin and Access-Control-Allow-Private-Network, so
// Chrome's Private Network Access preflight passes. Apart from GET /v1/hello,
// POST /v1/pair and POST /v1/prove (which needs no token, but only answers
// for a connection of the request's Origin), a request must come from a
// connected Origin (else 403
// origin-not-allowed) and carry that Origin's token in X-HOPS-Helper-Token
// (else 401 not-connected).
//
// Runs are kept apart per Origin: the runner's tile key is
// "<origin> <tileKey>", so two HOPS servers with the same dashboard and tile
// IDs never share, see or stop each other's runs.
package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
	maxStopAfter   = 10080 * 60       // 7 days, as the tile's stopAfterMinutes
	denyCooldown   = 10 * time.Second // the same site, after a Deny
	anyCooldown    = 3 * time.Second  // any site, after a Deny
	heartbeatEvery = 15 * time.Second
	writeWait      = 30 * time.Second // a stream client that stops reading is dropped

	// askGrace is how long past prompt.AnswerTime the API waits for an
	// asker that should have closed its dialog by then.
	askGrace = 5 * time.Second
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
	// Port is the port the helper is bound to; a request's Host must name
	// it. 0 skips the port check.
	Port int
}

// Server is the local API.
type Server struct {
	cfg Config
	mux *http.ServeMux

	askLimit time.Duration // how long a dialog may take, then the slot is freed

	mu         sync.Mutex
	proveLimit int // prove requests per HOPS address per minute
	proveSeen  map[string]*window
	dummyKey   []byte // the key prove uses for an unknown connection, so both answers take the same work

	dialogUp  bool   // one dialog at a time; others get 409 busy
	dialogGen uint64 // which dialog holds the slot
	deniedAt  map[string]time.Time
	lastDeny  time.Time
}

// New returns the API handler.
func New(cfg Config) *Server {
	if cfg.TimeScale <= 0 {
		cfg.TimeScale = 1
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), deniedAt: map[string]time.Time{}, askLimit: prompt.AnswerTime + askGrace,
		proveLimit: defaultProveLimit, proveSeen: map[string]*window{}, dummyKey: make([]byte, sha256.Size)}
	rand.Read(s.dummyKey)
	s.mux.HandleFunc("GET /v1/hello", s.hello)
	s.mux.HandleFunc("POST /v1/pair", s.pair)
	s.mux.HandleFunc("POST /v1/prove", s.prove)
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
	if !s.hostOK(r.Host) {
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

// hostOK accepts only 127.0.0.1 or localhost, on the bound port.
func (s *Server) hostOK(host string) bool {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = host, ""
	}
	if h != "127.0.0.1" && h != "localhost" {
		return false
	}
	return s.cfg.Port == 0 || port == strconv.Itoa(s.cfg.Port)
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

// hello tells any page the helper is here. Only a connected browser (its
// Origin connected, and the token it sent that Origin's) also learns the
// account name and any settings problem: no other site may read the
// account name.
func (s *Server) hello(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	connected := origin != "" && s.cfg.Store.Valid(origin, r.Header.Get(TokenHeader))
	body := map[string]any{
		"app":       "hops-helper",
		"version":   s.cfg.Version,
		"os":        s.cfg.GOOS,
		"arch":      s.cfg.GOARCH,
		"connected": connected,
	}
	if connected {
		body["account"] = s.cfg.Account
		if p := s.cfg.Store.Problem(); p != "" {
			body["problem"] = p
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// ---- prove -------------------------------------------------------------------

const (
	defaultProveLimit = 60 // per HOPS address per minute; a page load uses one
	proveWindow       = time.Minute
	maxProveOrigins   = 256
)

type window struct {
	start time.Time
	n     int
}

var (
	hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)
	hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ProofFor is the answer to POST /v1/prove: hex(HMAC-SHA256(key, msg)),
// where key is the raw SHA-256 of the connection's token and msg is the
// ASCII text "hops-helper-prove-v1 <port> <challenge>", port in decimal
// (the port this helper is bound to) and challenge as sent (64 lowercase
// hex characters). Binding the port means a program on another port that
// relays the challenge to the real helper gets a proof the browser rejects.
func ProofFor(key []byte, port int, challenge string) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "hops-helper-prove-v1 %d %s", port, challenge)
	return hex.EncodeToString(m.Sum(nil))
}

// proveAllowed counts a prove request for origin and says whether it is
// within the limit. Windows older than a minute are dropped.
func (s *Server) proveAllowed(origin string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for o, w := range s.proveSeen {
		if now.Sub(w.start) >= proveWindow {
			delete(s.proveSeen, o)
		}
	}
	w := s.proveSeen[origin]
	if w == nil {
		if len(s.proveSeen) >= maxProveOrigins {
			return false // only connected addresses get here, so this is a backstop
		}
		w = &window{start: now}
		s.proveSeen[origin] = w
	}
	w.n++
	return w.n <= s.proveLimit
}

// prove lets a browser check this is the helper it connected to before it
// sends its token: given {tokenId, challenge}, the helper answers {proof}
// (see ProofFor) if tokenId is a connection of the request's Origin, else
// 404 unknown-connection. It needs no token and gives no identifier: an
// unknown Origin or tokenId gets the same 404 body and headers.
//
// An Origin with no connection gets that 404 at once and is never counted
// for the rate limit, so requests from many unconnected Origins can't fill
// proveSeen and lock a real HOPS address out (review N3-M1). Answering it
// faster tells an Origin only whether it is itself connected, which a web
// page can't ask about any other address.
func (s *Server) prove(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" || !s.cfg.Store.HasOrigin(origin) {
		writeError(w, http.StatusNotFound, "unknown-connection", "")
		return
	}
	if !s.proveAllowed(origin) {
		writeError(w, http.StatusTooManyRequests, "rate-limited", "Too many checks from this HOPS address. Wait a minute, then try again.")
		return
	}
	var q struct {
		TokenID   string `json:"tokenId"`
		Challenge string `json:"challenge"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err == nil {
		err = json.Unmarshal(body, &q)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad-request", "The request isn't valid JSON.")
		return
	}
	if !hex32.MatchString(q.TokenID) || !hex64.MatchString(q.Challenge) {
		writeError(w, http.StatusBadRequest, "bad-request", "tokenId must be 32 and challenge 64 lowercase hex characters.")
		return
	}
	key, ok := s.cfg.Store.ProofKey(origin, q.TokenID)
	if !ok {
		key = s.dummyKey
	}
	proof := ProofFor(key, s.cfg.Port, q.Challenge)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown-connection", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"proof": proof})
}

// errBusy is the answer while a helper window is already open.
var errBusy = errors.New("A HOPS helper window is already open on this computer. Answer it, or try again once it has closed.")

// dialog runs ask, one at a time. A second call while one is up gets
// errBusy at once rather than queueing behind it. If ask hasn't returned
// by askLimit, the slot is freed anyway (and the late answer dropped), so a
// dialog nobody can see never blocks later requests.
func (s *Server) dialog(ask func() error) error {
	s.mu.Lock()
	if s.dialogUp {
		s.mu.Unlock()
		return errBusy
	}
	s.dialogUp = true
	s.dialogGen++
	gen := s.dialogGen
	limit := s.askLimit
	s.mu.Unlock()

	free := func() {
		s.mu.Lock()
		if s.dialogGen == gen {
			s.dialogUp = false
		}
		s.mu.Unlock()
	}
	done := make(chan error, 1)
	go func() {
		err := ask()
		free()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(limit):
		log.Printf("HOPS helper: a dialog gave no answer within %v and didn't close; carrying on without it", limit)
		s.mu.Lock()
		if s.dialogGen == gen {
			s.dialogUp = false
			s.dialogGen++
		}
		s.mu.Unlock()
		return prompt.ErrNoAnswer
	}
}

// askFailure is the error for a dialog that couldn't ask, worded for the
// caller: full detail for a connected browser, only the safe summary for
// pair, which any site may call.
func askFailure(w http.ResponseWriter, err error, detail bool) {
	var cna *prompt.CouldNotAsk
	switch {
	case errors.Is(err, errBusy):
		writeError(w, http.StatusConflict, "busy", err.Error())
	case errors.Is(err, prompt.ErrNoAnswer):
		writeError(w, http.StatusInternalServerError, "could-not-ask", prompt.ErrNoAnswer.Error())
	case detail:
		writeError(w, http.StatusInternalServerError, "could-not-ask", err.Error())
	case errors.As(err, &cna):
		log.Printf("HOPS helper: %v", err)
		writeError(w, http.StatusInternalServerError, "could-not-ask", cna.Public())
	default:
		log.Printf("HOPS helper: %v", err)
		writeError(w, http.StatusInternalServerError, "could-not-ask", "The HOPS helper couldn't show the Allow step on this computer.")
	}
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
	if err := s.cooldown(origin); err != nil {
		if errors.Is(err, errBusy) {
			askFailure(w, err, false)
		} else {
			writeError(w, http.StatusForbidden, "denied", "")
		}
		return
	}
	var ok bool
	err := s.dialog(func() error {
		// Checked again inside the slot: a request that passed the first
		// check while another dialog was up must not pop up after a Deny.
		if err := s.cooldown(origin); err != nil {
			return err
		}
		var err error
		ok, err = s.cfg.Asker.AskAllow(origin)
		if err == nil && !ok {
			s.mu.Lock()
			now := time.Now()
			s.deniedAt[origin] = now
			s.lastDeny = now
			s.mu.Unlock()
		}
		return err
	})
	if errors.Is(err, errDenied) || (err == nil && !ok) {
		writeError(w, http.StatusForbidden, "denied", "")
		return
	}
	if err != nil {
		askFailure(w, err, false)
		return
	}
	if r.Context().Err() != nil {
		return // the page went away; keep no token nobody received
	}
	token, tokenID, err := s.cfg.Store.Connect(origin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could-not-save", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "tokenId": tokenID})
}

var errDenied = errors.New("denied")

// cooldown refuses a pair straight after a Deny: errDenied for the same
// site for 10 s, errBusy for any site for 3 s. Old entries are pruned.
func (s *Server) cooldown(origin string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for o, t := range s.deniedAt {
		if now.Sub(t) >= denyCooldown {
			delete(s.deniedAt, o)
		}
	}
	if _, ok := s.deniedAt[origin]; ok {
		return errDenied
	}
	if now.Sub(s.lastDeny) < anyCooldown {
		return errBusy
	}
	return nil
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
	var dir string
	err := s.dialog(func() error {
		var err error
		dir, err = s.cfg.Asker.ChooseFolder(start)
		return err
	})
	if errors.Is(err, prompt.ErrCancelled) {
		writeError(w, http.StatusConflict, "cancelled", "")
		return
	}
	if err != nil {
		askFailure(w, err, true)
		return
	}
	if fi, serr := os.Stat(dir); !filepath.IsAbs(dir) || serr != nil || !fi.IsDir() {
		writeError(w, http.StatusInternalServerError, "could-not-ask", fmt.Sprintf("The folder chooser gave %q, which isn't a folder this helper can use.", dir))
		return
	}
	if err := s.cfg.Store.SetFolder(dir); errors.Is(err, settings.ErrOwnFolder) {
		writeError(w, http.StatusConflict, "own-folder", err.Error())
		return
	} else if err != nil {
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
	if err != nil { // the request was checked above, so this is the helper's fault
		writeError(w, http.StatusInternalServerError, "internal", "The HOPS helper couldn't start the run: "+err.Error())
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

	rc := http.NewResponseController(w)
	deadline := func() { rc.SetWriteDeadline(time.Now().Add(writeWait)) }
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
			deadline()
			if err := writeEvent(w, e); err != nil {
				return false, err
			}
			last = e.Seq
			return e.Kind == "end", nil
		}
		for _, e := range replay {
			if e.Kind == "end" && e.Seq <= last {
				// The client already has everything up to the end (it
				// resumed from the end's seq or past it). Give it the end
				// again and close; resubscribing would find nothing new
				// and loop for ever.
				deadline()
				writeEvent(w, e)
				flush()
				cancel()
				return
			}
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
				deadline()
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
