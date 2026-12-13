package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The HOPS helper's side of HOPS (wire protocol: design plan "Wire
// protocol"): POST /api/helpers/pair, GET /api/helpers/link (one JSON
// command per line), POST /api/helpers/report, POST /api/helpers/unpair;
// and the admin's
// Settings › HOPS helpers API under /api/helpers.

const (
	// reportLimit: a report body may be this big (one escaped 64 KiB line
	// alone can encode to about 384 KiB); bigger is refused with 413.
	reportLimit = 1 << 20
	pairLimit   = 64 << 10
	// linkWriteWait: a link or event stream write that takes longer than
	// this ends it (the server's WriteTimeout would cut a long stream).
	linkWriteWait = 30 * time.Second
	// listWait: how long GET /api/helpers/{id}/actions waits for a live
	// listing before showing the last one HOPS saw.
	listWait = 10 * time.Second
	// pairPerMinute: pairing attempts per client per minute.
	pairPerMinute = 30
	// helperReportsPerMinute: reports per helper (by id) per minute; more
	// are refused with 429 report-rate-limited and the helper sends them
	// again after its backoff. Sized for a helper's most runs at once (16,
	// each reporting about every 100 ms) plus hellos and listings.
	helperReportsPerMinute = 12000
)

// reportRefusals logs refused reports (429) as one line per helper at most
// once a minute, with how many were refused since the last line, so HOPS's
// log says why a computer's output is slow without being flooded.
type reportRefusals struct {
	mu  sync.Mutex
	now func() time.Time
	m   map[string]*refusalTally
}

type refusalTally struct {
	count   int
	lastLog time.Time
}

func newReportRefusals() *reportRefusals {
	return &reportRefusals{now: time.Now, m: map[string]*refusalTally{}}
}

func (rr *reportRefusals) refused(h helpers.Helper) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	t := rr.m[h.ID]
	if t == nil {
		t = &refusalTally{}
		rr.m[h.ID] = t
	}
	t.count++
	now := rr.now()
	if !t.lastLog.IsZero() && now.Sub(t.lastLog) < time.Minute {
		return
	}
	slog.Warn("a computer sent HOPS too many reports in a minute; they were refused and its helper sends them again shortly, so its scripts' output arrives late",
		"component", "helpers", "helper", h.ID, "name", h.Name, "count", t.count, "limit", helperReportsPerMinute)
	t.count, t.lastLog = 0, now
}

func writeCode(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]string{"error": code}
	if message != "" {
		body["message"] = message
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("failed to encode error response", "error", err)
	}
}

// helperAuth checks the helper credential. On a failure it has answered:
// 401 helper-removed, or 500 when the check itself failed.
func (r *Router) helperAuth(w http.ResponseWriter, req *http.Request) (helpers.Helper, bool) {
	h, err := r.helperStore.Auth(req.Header.Get("Authorization"))
	if errors.Is(err, helpers.ErrHelperRemoved) {
		writeCode(w, http.StatusUnauthorized, "helper-removed", "")
		return h, false
	}
	if err != nil {
		slog.Error("helper credential check failed", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't check the helper's credential. "+plainerr.TryAgain)
		return h, false
	}
	return h, true
}

// handleHelperPair exchanges a one-time code for a helper id and secret.
func (r *Router) handleHelperPair(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeCode(w, http.StatusMethodNotAllowed, "method-not-allowed", "")
		return
	}
	if !r.pairLimiter.Allow(r.clientIP(req)) {
		writeCode(w, http.StatusTooManyRequests, "rate-limited", "Too many pairing attempts from here in the last minute. Wait a moment.")
		return
	}
	var body struct {
		Code string `json:"code"`
		helpers.Hello
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, pairLimit)).Decode(&body); err != nil {
		writeCode(w, http.StatusBadRequest, "bad-request", "The pairing request isn't readable JSON.")
		return
	}
	id, secret, err := r.helperStore.Redeem(body.Code, body.Hello, time.Now())
	if errors.Is(err, helpers.ErrCodeInvalid) {
		slog.Warn("helper pairing refused: the code is unknown, used or expired", "component", "helpers", "client", r.clientIP(req))
		writeCode(w, http.StatusUnauthorized, "code-invalid", "")
		return
	}
	if errors.Is(err, helpers.ErrMoveKeyMissing) {
		slog.Warn("helper move refused: HOPS has no Move key for the helper it names yet (it hasn't connected since HOPS was updated)",
			"component", "helpers", "helper", body.HelperID, "client", r.clientIP(req))
		writeCode(w, http.StatusConflict, "move-not-ready",
			"HOPS hasn't seen this computer connect since HOPS was updated, so it can't check that this is the same computer. Remove the computer in HOPS (Settings › HOPS helpers), then add it again from Add a computer.")
		return
	}
	if errors.Is(err, helpers.ErrProofInvalid) {
		slog.Warn("helper re-pairing refused: its proof doesn't match the helper it names", "component", "helpers", "helper", body.HelperID, "client", r.clientIP(req))
		writeCode(w, http.StatusUnauthorized, "repair-refused",
			"This computer's pairing doesn't match what HOPS has for it. Remove the computer in HOPS (Settings › HOPS helpers), then run a new line from Add a computer.")
		return
	}
	if err != nil {
		slog.Error("helper pairing failed", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't store the pairing. "+plainerr.TryAgain)
		return
	}
	if id == body.HelperID {
		// The same computer paired again: whatever link its old secret
		// opened is closed.
		r.helperReg.Kick(id)
		slog.Info("helper paired again (same computer, new secret)", "component", "helpers", "helper", id)
	} else {
		slog.Info("helper paired", "component", "helpers", "helper", id, "name", body.Name, "os", body.OS, "arch", body.Arch)
	}
	writeJSON(w, map[string]string{"helperId": id, "secret": secret})
}

// handleHelperLink is a helper's command stream: one JSON command per line,
// a ping every 25 s, until the helper goes, another link from it replaces
// this one, or it is removed.
func (r *Router) handleHelperLink(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeCode(w, http.StatusMethodNotAllowed, "method-not-allowed", "")
		return
	}
	h, ok := r.helperAuth(w, req)
	if !ok {
		return
	}
	conn := r.helperReg.Connect(h.ID)
	defer func() {
		r.helperReg.Disconnect(conn)
		r.noteHelperSeen(h.ID, time.Now())
		slog.Info("helper link closed", "component", "helpers", "helper", h.ID, "name", h.Name)
	}()
	r.noteHelperSeen(h.ID, time.Now())
	slog.Info("helper linked", "component", "helpers", "helper", h.ID, "name", h.Name)

	rc := http.NewResponseController(w)
	hdr := w.Header()
	hdr.Set("Content-Type", "application/x-ndjson")
	hdr.Set("Cache-Control", "no-store")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush() // the helper waits at most 30 s for the headers

	ticks, stop := r.helperReg.NewTicker(helpers.PingEvery)
	defer stop()
	write := func(cmd helpers.Command) error {
		b, err := json.Marshal(cmd)
		if err != nil {
			return err
		}
		_ = rc.SetWriteDeadline(time.Now().Add(linkWriteWait))
		if _, err := w.Write(append(b, '\n')); err != nil {
			return err
		}
		return rc.Flush()
	}
	for {
		select {
		case <-req.Context().Done():
			return
		case <-conn.Done():
			return // replaced by a newer link, or removed
		case <-r.streamsClosing:
			return // HOPS is shutting down
		case cmd := <-conn.Commands():
			if err := write(cmd); err != nil {
				slog.Warn("helper link: a command couldn't be written", "component", "helpers", "helper", h.ID, "type", cmd.Type, "error", err)
				return
			}
		case <-ticks:
			if err := write(helpers.Command{Type: "ping"}); err != nil {
				return // nsf: allow A failed write means the link is gone, and this loop ends with it.
			}
		}
	}
}

// helperReport is a report's body: exactly one of its fields.
type helperReport struct {
	Hello   *helpers.Hello `json:"hello"`
	Actions *struct {
		ID      string          `json:"id"`
		Listing json.RawMessage `json:"listing"`
	} `json:"actions"`
	Events []helpers.ReportEvent `json:"events"`
}

// handleHelperReport takes a helper's hello, actions listing or run events.
// 204 means taken (the helper then forgets what it sent).
func (r *Router) handleHelperReport(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeCode(w, http.StatusMethodNotAllowed, "method-not-allowed", "")
		return
	}
	h, ok := r.helperAuth(w, req)
	if !ok {
		return
	}
	if !r.reportLimiter.Allow(h.ID) {
		r.reportRefusals.refused(h)
		writeCode(w, http.StatusTooManyRequests, "report-rate-limited", "This computer sent HOPS too many reports in the last minute. It sends them again shortly.")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, req.Body, reportLimit))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		slog.Warn("helper report refused: too big", "component", "helpers", "helper", h.ID, "limit", reportLimit)
		writeCode(w, http.StatusRequestEntityTooLarge, "report-too-large",
			fmt.Sprintf("A report may be at most %d KiB.", reportLimit>>10))
		return
	}
	if err != nil {
		writeCode(w, http.StatusBadRequest, "bad-report", "The report couldn't be read.")
		return
	}
	var rep helperReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		writeCode(w, http.StatusBadRequest, "bad-report", "The report isn't readable JSON.")
		return
	}
	n := 0
	for _, has := range []bool{rep.Hello != nil, rep.Actions != nil, rep.Events != nil} {
		if has {
			n++
		}
	}
	if n != 1 {
		writeCode(w, http.StatusBadRequest, "bad-report", "A report holds exactly one of hello, actions or events.")
		return
	}
	now := time.Now()
	switch {
	case rep.Hello != nil:
		hello := *rep.Hello
		hello.Name, hello.HelperID, hello.MoveProof = "", "", ""
		if err := r.helperStore.SaveHello(h.ID, hello, now); err != nil {
			slog.Error("couldn't store a helper's hello", "component", "helpers", "helper", h.ID, "error", err)
			writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't store the hello. "+plainerr.TryAgain)
			return
		}
		gen := r.helperReg.Hello(h.ID, hello.Link)
		if hello.Link != helpers.ProtocolVersion {
			slog.Warn("a helper speaks another link protocol; it gets no commands until it is updated",
				"component", "helpers", "helper", h.ID, "name", h.Name, "link", hello.Link, "want", helpers.ProtocolVersion, "version", hello.Version)
		}
		if hello.Runs != nil {
			r.helperRuns.Hello(h.ID, hello.Runs, gen)
		}
	case rep.Actions != nil:
		l := bytes.TrimSpace(rep.Actions.Listing)
		if len(l) == 0 || l[0] != '{' {
			writeCode(w, http.StatusBadRequest, "bad-report", "An actions report needs a listing.")
			return
		}
		if err := r.helperStore.SaveActions(h.ID, l, now); err != nil {
			slog.Error("couldn't store a helper's actions", "component", "helpers", "helper", h.ID, "error", err)
			writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't store the actions. "+plainerr.TryAgain)
			return
		}
		r.helperReg.Deliver(h.ID, rep.Actions.ID, helpers.Listing(l))
	default:
		r.helperRuns.Accept(h.ID, rep.Events)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Settings › HOPS helpers (admin) ----

// helperView is a helper as the admin's list shows it.
type helperView struct {
	helpers.Helper
	Online bool `json:"online"`
	// LastSeenUnsaved: LastSeen is a later moment HOPS couldn't save, so it
	// is kept only until HOPS restarts (Task 162, L9).
	LastSeenUnsaved bool `json:"lastSeenUnsaved,omitempty"`
}

// unsavedSeen keeps, per helper, a "last seen" moment HOPS couldn't save,
// so the list never shows an older saved time as the latest.
type unsavedSeen struct {
	mu sync.Mutex
	at map[string]time.Time
}

// forget drops a removed helper's unsaved moment.
func (u *unsavedSeen) forget(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.at, id)
}

// noteHelperSeen saves when a helper was last seen; when that fails the
// moment is kept in memory and the list says it couldn't be saved.
func (r *Router) noteHelperSeen(id string, now time.Time) {
	err := r.helperStore.Seen(id, now)
	r.helperSeen.mu.Lock()
	defer r.helperSeen.mu.Unlock()
	if err == nil || errors.Is(err, helpers.ErrNotFound) {
		delete(r.helperSeen.at, id)
		return
	}
	slog.Warn("couldn't record when a helper was last seen", "component", "helpers", "helper", id, "error", err)
	if r.helperSeen.at == nil {
		r.helperSeen.at = map[string]time.Time{}
	}
	r.helperSeen.at[id] = now
}

// helperListView is h as the list shows it, with a later unsaved "last seen".
func (r *Router) helperListView(h helpers.Helper) helperView {
	v := helperView{Helper: h, Online: r.helperReg.Online(h.ID)}
	r.helperSeen.mu.Lock()
	t, ok := r.helperSeen.at[h.ID]
	r.helperSeen.mu.Unlock()
	if ok && (h.LastSeen == nil || t.After(*h.LastSeen)) {
		v.LastSeen = &t
		v.LastSeenUnsaved = true
	}
	return v
}

// handleHelpersList: GET /api/helpers.
func (r *Router) handleHelpersList(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	list, err := r.helperStore.List()
	if err != nil {
		slog.Error("couldn't list helpers", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't read its list of computers. "+plainerr.ReloadAgain)
		return
	}
	out := make([]helperView, 0, len(list))
	for _, h := range list {
		out = append(out, r.helperListView(h))
	}
	writeJSON(w, out)
}

// handleHelperItem: POST /api/helpers/codes; GET /api/helpers/install-info;
// PUT /api/helpers/address; PATCH and DELETE
// /api/helpers/{id}; GET /api/helpers/{id}/actions.
func (r *Router) handleHelperItem(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, "/api/helpers/")
	id, sub, _ := strings.Cut(rest, "/")
	switch {
	case rest == "codes" && req.Method == http.MethodPost:
		r.handleHelperCode(w)
	case rest == "codes":
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	case rest == "install-info" && req.Method == http.MethodGet:
		r.handleHelperInstallInfo(w, req)
	case rest == "address" && req.Method == http.MethodPut:
		r.handleHelperAddress(w, req)
	case rest == "install-info" || rest == "address":
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	case id != "" && sub == "actions" && req.Method == http.MethodGet:
		r.handleHelperActions(w, req, id)
	case id != "" && sub == "" && req.Method == http.MethodPatch:
		r.handleHelperRename(w, req, id)
	case id != "" && sub == "" && req.Method == http.MethodDelete:
		r.handleHelperRemove(w, req, id)
	case id != "" && (sub == "" || sub == "actions"):
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	default:
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
	}
}

func (r *Router) handleHelperCode(w http.ResponseWriter) {
	now := time.Now()
	code, exp, err := r.helperStore.MintCode(now)
	if err != nil {
		slog.Error("couldn't make a pairing code", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't make a pairing code. "+plainerr.TryAgain)
		return
	}
	slog.Info("pairing code made", "component", "helpers", "expires", hopstime.Stamp(exp))
	// mintedAt: the Add a computer page takes a computer paired at or after it as the one this code added.
	writeJSON(w, map[string]any{"code": code, "expiresAt": exp.UTC(), "mintedAt": now.UTC()})
}

func (r *Router) handleHelperRename(w http.ResponseWriter, req *http.Request, id string) {
	var body struct {
		Name *string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&body); err != nil || body.Name == nil {
		writeCode(w, http.StatusBadRequest, "bad-request", `Send {"name": "…"}.`)
		return
	}
	switch err := r.helperStore.Rename(id, *body.Name); {
	case errors.Is(err, helpers.ErrBadName):
		writeCode(w, http.StatusBadRequest, "bad-name", "A computer's name is 1 to 64 characters.")
		return
	case errors.Is(err, helpers.ErrNotFound):
		writeCode(w, http.StatusNotFound, "helper-unknown", "That computer isn't set up on this HOPS.")
		return
	case err != nil:
		slog.Error("couldn't rename a helper", "component", "helpers", "helper", id, "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't rename it. "+plainerr.TryAgain)
		return
	}
	h, err := r.helperStore.Get(id)
	if err != nil {
		writeCode(w, http.StatusInternalServerError, "server-error", "Renamed, but HOPS couldn't read it back. "+plainerr.ReloadAgain)
		return
	}
	writeJSON(w, helperView{Helper: h, Online: r.helperReg.Online(id)})
}

// handleHelperRemove: DELETE /api/helpers/{id}[?force=1] (admin). As a
// picture in use is: where it is used is checked before anything changes. A
// computer whose scripts tiles run is refused with 409 in-use and how many
// tiles, unless force=1 (the admin saw them and chose Remove anyway); when the
// dashboards can't be read nothing is removed (500), even with force.
func (r *Router) handleHelperRemove(w http.ResponseWriter, req *http.Request, id string) {
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("couldn't read the dashboards to check which tiles use a helper", "component", "helpers", "helper", id, "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't check which tiles use this computer, so it was not removed. "+plainerr.TryAgain)
		return
	}
	if n := tilesRunningOn(doc, id); n > 0 && req.URL.Query().Get("force") != "1" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSONBody(w, map[string]any{
			"error":   "in-use",
			"message": tilesInUseText(n),
			"tiles":   n,
		})
		return
	}
	if r.removeHelper(w, id) {
		slog.Info("helper removed", "component", "helpers", "helper", id)
		w.WriteHeader(http.StatusNoContent)
	}
}

// tilesInUseText is the in-use refusal, in words.
func tilesInUseText(n int) string {
	if n == 1 {
		return "1 tile runs scripts on this computer; removing it would stop that tile working."
	}
	return counted.Text(n) + " tiles run scripts on this computer; removing it would stop them working."
}

// tilesRunningOn counts the SSH script tiles that run on computer id.
func tilesRunningOn(doc configdoc.Obj, id string) int {
	n := 0
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, node configdoc.Obj) bool {
		if node["kind"] != "folder" && node["type"] == "sshScript" && node["computer"] == id {
			n++
		}
		return true
	})
	return n
}

// removeHelper takes helper id out of HOPS: its row (so its credential
// stops working), its link (cut) and its runs (ended lost). On a failure it
// has answered (404 helper-unknown, 500).
func (r *Router) removeHelper(w http.ResponseWriter, id string) bool {
	return r.removeHelperWith(w, id, r.helperStore.Remove)
}

func (r *Router) removeHelperWith(w http.ResponseWriter, id string, remove func(string) error) bool {
	switch err := remove(id); {
	case errors.Is(err, helpers.ErrEstablished):
		slog.Warn("a helper asked to remove itself, but it has been used, so it is kept", "component", "helpers", "helper", id)
		writeCode(w, http.StatusConflict, "established",
			"This computer has already linked to HOPS, so it can only be removed in HOPS (Settings › HOPS helpers).")
		return false
	case errors.Is(err, helpers.ErrNotFound):
		writeCode(w, http.StatusNotFound, "helper-unknown", "That computer isn't set up on this HOPS.")
		return false
	case err != nil:
		slog.Error("couldn't remove a helper", "component", "helpers", "helper", id, "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't remove it. "+plainerr.TryAgain)
		return false
	}
	r.helperReg.Forget(id)
	r.helperRuns.HelperRemoved(id)
	r.helperSeen.forget(id)
	return true
}

// handleHelperUnpair: a helper takes itself out of HOPS, as an admin's
// Remove would (a first install that failed after pairing, so its computer
// isn't left in Settings › HOPS helpers). Only the helper whose credential
// is presented can be removed; there is nothing to name another. And only
// while it is unused (never linked, said hello or listed its actions:
// Store.RemoveUnused), so a leaked credential can't take an established
// computer out of HOPS: that is 409 established, and nothing is removed.
// 204 when removed.
func (r *Router) handleHelperUnpair(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeCode(w, http.StatusMethodNotAllowed, "method-not-allowed", "")
		return
	}
	h, ok := r.helperAuth(w, req)
	if !ok {
		return
	}
	if r.removeHelperWith(w, h.ID, r.helperStore.RemoveUnused) {
		slog.Info("helper removed itself (its install failed)", "component", "helpers", "helper", h.ID, "name", h.Name)
		w.WriteHeader(http.StatusNoContent)
	}
}

// actionsView is a computer's actions: live when it answered, else the last
// listing HOPS saw (stale, with when and why).
type actionsView struct {
	Listing json.RawMessage `json:"listing"`
	Stale   bool            `json:"stale"`
	At      *time.Time      `json:"at"`
	Problem string          `json:"problem,omitempty"`
}

func (r *Router) handleHelperActions(w http.ResponseWriter, req *http.Request, id string) {
	h, err := r.helperStore.Get(id)
	if errors.Is(err, helpers.ErrNotFound) {
		writeCode(w, http.StatusNotFound, "computer-unknown", runErrorText(helpers.CodeUnknown, ""))
		return
	}
	if err != nil {
		slog.Error("couldn't read a helper", "component", "helpers", "helper", id, "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't read that computer. "+plainerr.ReloadAgain)
		return
	}
	var problem string
	switch {
	case h.Link != 0 && h.Link != helpers.ProtocolVersion:
		problem = runErrorText(helpers.CodeOutdated, h.Name)
	case !r.helperReg.Online(id):
		problem = runErrorText(helpers.CodeOffline, h.Name)
	default:
		ctx, cancel := context.WithTimeout(req.Context(), listWait)
		l, err := r.helperReg.ListActions(ctx, id)
		cancel()
		if err == nil {
			now := time.Now().UTC()
			writeJSON(w, actionsView{Listing: l, At: &now})
			return
		}
		switch {
		case errors.Is(err, helpers.ErrOutdated):
			problem = runErrorText(helpers.CodeOutdated, h.Name)
		case errors.Is(err, helpers.ErrOffline):
			problem = runErrorText(helpers.CodeOffline, h.Name)
		default:
			problem = fmt.Sprintf("\"%s\" didn't send its actions within %s.", h.Name, hopstime.DurationWords(listWait))
			slog.Warn("a helper didn't answer a request for its actions", "component", "helpers", "helper", id, "error", err)
		}
	}
	l, at, err := r.helperStore.Actions(id)
	if err != nil {
		slog.Error("couldn't read a helper's last actions", "component", "helpers", "helper", id, "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't read that computer's last actions. "+plainerr.ReloadAgain)
		return
	}
	if l == nil {
		problem += " HOPS hasn't seen its actions yet."
	} else {
		problem += " This is the last list HOPS saw."
	}
	writeJSON(w, actionsView{Listing: l, Stale: true, At: at, Problem: problem})
}
