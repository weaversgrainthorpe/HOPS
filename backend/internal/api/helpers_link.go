package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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
	// listing before saying the computer didn't answer (HOPS keeps no list).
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

func (rr *reportRefusals) refused(h store.Helper) {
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

// helperAuth checks the helper credential against the tables. On a failure
// it has answered: 401 helper-removed, or 500 when the check itself failed.
func (r *Router) helperAuth(w http.ResponseWriter, req *http.Request) (store.Helper, bool) {
	id, secret, ok := helpers.ParseAuth(req.Header.Get("Authorization"))
	if !ok {
		writeCode(w, http.StatusUnauthorized, "helper-removed", "")
		return store.Helper{}, false
	}
	h, err := store.HelperAuth(req.Context(), r.storeDB, id, secret)
	if errors.Is(err, store.ErrHelperCredential) {
		writeCode(w, http.StatusUnauthorized, "helper-removed", "")
		return h, false
	}
	if err != nil {
		slog.Error("helper credential check failed", "component", "helpers", "detail", storeDetail(err))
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

	paired, err := store.PairHelper(req.Context(), r.storeDB, body.Code, store.HelperPairing{
		Name: body.Name, HelperID: body.HelperID, MoveProof: body.MoveProof,
		Facts: store.HelperFacts{OS: body.OS, Arch: body.Arch, Version: body.Version, Account: body.Account},
	}, hopstime.NowMillis())
	if errors.Is(err, store.ErrHelperCode) {
		slog.Warn("helper pairing refused: the code is unknown, used or expired", "component", "helpers", "client", r.clientIP(req))
		writeCode(w, http.StatusUnauthorized, "code-invalid", "")
		return
	}
	if errors.Is(err, store.ErrHelperMoveKeyMissing) {
		slog.Warn("helper move refused: HOPS has no Move key for the helper it names",
			"component", "helpers", "helper", body.HelperID, "client", r.clientIP(req))
		writeCode(w, http.StatusConflict, "move-not-ready",
			"HOPS can't check that this is the same computer, because what it keeps about this computer is incomplete. Remove the computer in HOPS (Settings › HOPS helpers), then add it again from Add a computer.")
		return
	}
	if errors.Is(err, store.ErrHelperProof) {
		slog.Warn("helper re-pairing refused: its proof doesn't match the helper it names", "component", "helpers", "helper", body.HelperID, "client", r.clientIP(req))
		writeCode(w, http.StatusUnauthorized, "repair-refused",
			"This computer's pairing doesn't match what HOPS has for it. Remove the computer in HOPS (Settings › HOPS helpers), then run a new command from Add a computer.")
		return
	}
	if err != nil {
		slog.Error("helper pairing failed", "component", "helpers", "detail", storeDetail(err))
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't store the pairing. "+plainerr.TryAgain)
		return
	}
	id := paired.ID
	if paired.Again {
		// The same computer paired again: whatever link its old secret
		// opened is closed.
		r.helperReg.Kick(id)
		slog.Info("helper paired again (same computer, new secret)", "component", "helpers", "helper", id)
	} else {
		slog.Info("helper paired", "component", "helpers", "helper", id, "name", body.Name, "os", body.OS, "arch", body.Arch)
	}
	writeJSON(w, map[string]string{"helperId": id, "secret": paired.Secret})
}

// handleHelperLink is a helper's command stream: one JSON command per line,
// a ping every 10 s (helpers.PingEvery), until the helper goes, another link
// from it replaces this one, or it is removed. A link whose computer stops
// acknowledging what HOPS sends is closed after linkDropAfter (dropDeadLink).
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
	if err := dropDeadLink(req); err != nil {
		// The link still works; only a computer that goes without a word (switched off, its network lost) shows as
		// connected for longer, until its system gives up (minutes).
		slog.Warn("helper link: HOPS can't limit how long it waits for the computer to answer, so if the computer goes off without a word its dot stays green for some minutes",
			"component", "helpers", "helper", h.ID, "error", err)
	}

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

// handleHelperReport takes a helper's hello, actions listing or run events. A body is at most reportLimit
// (1 MiB), so a scripts list held in memory on its way to the asker is at most that.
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
		_, err := store.HelperHello(req.Context(), r.storeDB, h.ID, store.HelperHelloFacts{Protocol: hello.Link,
			HelperFacts: store.HelperFacts{OS: hello.OS, Arch: hello.Arch, Version: hello.Version, Account: hello.Account}}, now.UnixMilli())
		var refused *store.HelperRefusal
		switch {
		case errors.Is(err, store.ErrNoHelper):
			writeCode(w, http.StatusUnauthorized, "helper-removed", "") // removed since its credential was checked
			return
		case errors.As(err, &refused):
			slog.Warn("a helper's hello was refused", "component", "helpers", "helper", h.ID, "name", h.Name, "detail", refused.Detail())
			writeCode(w, http.StatusBadRequest, "bad-report", sentence(refused.Plain()))
			return
		case err != nil:
			slog.Error("couldn't store a helper's hello", "component", "helpers", "helper", h.ID, "detail", storeDetail(err))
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
		// The list goes only to whoever is waiting for it, and is never stored. One that comes after HOPS stopped
		// waiting (or that nobody asked for) is dropped; the asker was already told the computer didn't answer.
		if !r.helperReg.Deliver(h.ID, rep.Actions.ID, helpers.Listing(l)) {
			slog.Warn("a computer's scripts list came after HOPS stopped waiting for it, so it was dropped",
				"component", "helpers", "helper", h.ID, "name", h.Name)
		}
	default:
		r.helperRuns.Accept(h.ID, rep.Events)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Settings › HOPS helpers (admin) ----

// helperView is a computer as the admin's list shows it, from the tables. Times are UTC (tenet 13). LastSeen
// is nil while it has never connected; FactsAt is when it said its facts (its last hello, else its pairing).
type helperView struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	NameShortened  bool           `json:"nameShortened,omitempty"`
	Account        string         `json:"account"`
	OS             string         `json:"os"`
	Arch           string         `json:"arch"`
	Version        string         `json:"version"`
	FactsShortened factsShortened `json:"factsShortened"`
	FactsAt        time.Time      `json:"factsAt"`
	Link           int            `json:"link"` // the link protocol it said at its last hello; 0 before any
	LastSeen       *time.Time     `json:"lastSeen"`
	CreatedAt      time.Time      `json:"createdAt"`
	PairedAt       time.Time      `json:"pairedAt"`
	Online         bool           `json:"online"`
	// UninstalledAt: when its helper told HOPS it was being uninstalled; nil: it hasn't, or it has connected since.
	UninstalledAt *time.Time `json:"uninstalledAt,omitempty"`
	// LastSeenUnsaved: LastSeen is a later moment HOPS couldn't save, so it
	// is kept only until HOPS restarts (Task 162, L9).
	LastSeenUnsaved bool `json:"lastSeenUnsaved,omitempty"`
}

// factsShortened says which facts HOPS shortened (or whose unreadable bytes it replaced) to keep them.
type factsShortened struct {
	OS      bool `json:"os"`
	Arch    bool `json:"arch"`
	Version bool `json:"version"`
	Account bool `json:"account"`
}

func utcMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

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
	now = now.UTC() // kept and sent as UTC with a Z (tenet 13)
	err := store.HelperSeen(context.Background(), r.storeDB, id, now.UnixMilli())
	r.helperSeen.mu.Lock()
	defer r.helperSeen.mu.Unlock()
	if err == nil || errors.Is(err, store.ErrNoHelper) {
		delete(r.helperSeen.at, id)
		return
	}
	slog.Warn("couldn't record when a helper was last seen", "component", "helpers", "helper", id, "detail", storeDetail(err))
	if r.helperSeen.at == nil {
		r.helperSeen.at = map[string]time.Time{}
	}
	r.helperSeen.at[id] = now
}

// helperListView is h as the list shows it, with a later unsaved "last seen".
func (r *Router) helperListView(h store.Helper) helperView {
	sh := h.FactsShortened
	v := helperView{ID: h.ID, Name: h.Name, NameShortened: h.NameShortened, Account: h.Facts.Account, OS: h.Facts.OS,
		Arch: h.Facts.Arch, Version: h.Facts.Version, FactsAt: utcMillis(h.FactsAt), Link: h.Protocol,
		FactsShortened: factsShortened{OS: sh.OS, Arch: sh.Arch, Version: sh.Version, Account: sh.Account},
		CreatedAt:      utcMillis(h.AddedAt), PairedAt: utcMillis(h.PairedAt), Online: r.helperReg.Online(h.ID)}
	if h.LastSeenAt != 0 {
		t := utcMillis(h.LastSeenAt)
		v.LastSeen = &t
	}
	if h.UninstalledAt != 0 {
		t := utcMillis(h.UninstalledAt)
		v.UninstalledAt = &t
	}
	r.helperSeen.mu.Lock()
	t, ok := r.helperSeen.at[h.ID]
	r.helperSeen.mu.Unlock()
	if ok && (v.LastSeen == nil || t.After(*v.LastSeen)) {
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
	const words = "HOPS couldn't read its list of computers. " + plainerr.ReloadAgain

	list, err := store.ListHelpers(req.Context(), r.storeDB)
	if err != nil {
		slog.Error("couldn't list helpers", "component", "helpers", "detail", storeDetail(err))
		writeCode(w, http.StatusInternalServerError, "server-error", words)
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
		r.handleHelperCode(w, req)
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

func (r *Router) handleHelperCode(w http.ResponseWriter, req *http.Request) {
	const words = "HOPS couldn't make a pairing code. " + plainerr.TryAgain

	nowMs := hopstime.NowMillis()
	code, expMs, err := store.MintHelperCode(req.Context(), r.storeDB, nowMs)
	if err != nil {
		slog.Error("couldn't make a pairing code", "component", "helpers", "detail", storeDetail(err))
		writeCode(w, http.StatusInternalServerError, "server-error", words)
		return
	}
	now, exp := utcMillis(nowMs), utcMillis(expMs)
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

	switch err := store.RenameHelper(req.Context(), r.storeDB, id, *body.Name); {
	case errors.Is(err, store.ErrHelperName):
		writeCode(w, http.StatusBadRequest, "bad-name", "A computer's name is 1 to "+counted.Text(store.HelperNameMax)+" characters.")
		return
	case errors.Is(err, store.ErrNoHelper):
		writeCode(w, http.StatusNotFound, "helper-unknown", "That computer isn't set up on this HOPS.")
		return
	case err != nil:
		slog.Error("couldn't rename a helper", "component", "helpers", "helper", id, "detail", storeDetail(err))
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't rename it. "+plainerr.TryAgain)
		return
	}
	h, err := store.GetHelper(req.Context(), r.storeDB, id)
	if err != nil {
		slog.Error("couldn't read a renamed helper back", "component", "helpers", "helper", id, "detail", storeDetail(err))
		writeCode(w, http.StatusInternalServerError, "server-error", "Renamed, but HOPS couldn't read it back. "+plainerr.ReloadAgain)
		return
	}
	writeJSON(w, r.helperListView(h))
}

// handleHelperRemove: DELETE /api/helpers/{id} (admin). While remote script tiles in the tables run on the computer it
// is refused with 409 in-use: the store's words naming the tiles (message), how many (tiles) and each one
// (uses: its dashboard and place; at most the store's listed, moreUses the rest). There is no Remove anyway
// (the owner's ruling): a force=1 is ignored. Nothing is changed on any refusal.
func (r *Router) handleHelperRemove(w http.ResponseWriter, req *http.Request, id string) {

	if r.removeHelperWith(w, id, func(id string) error { return store.RemoveHelper(req.Context(), r.storeDB, id) }) {
		slog.Info("helper removed", "component", "helpers", "helper", id)
		w.WriteHeader(http.StatusNoContent)
	}
}

// helperUse is one tile that runs on a computer, as a removal's refusal lists it.
type helperUse struct {
	Dashboard string `json:"dashboard"`
	Place     string `json:"place"`
}

// removeHelperWith takes helper id out of HOPS with remove: its row (so its credential stops working), its link
// (cut) and its runs (ended lost). On a failure it has answered (404 helper-unknown, 409 in-use or established,
// 500).
func (r *Router) removeHelperWith(w http.ResponseWriter, id string, remove func(string) error) bool {
	var refused *store.HelperRefusal
	switch err := remove(id); {
	case errors.Is(err, store.ErrHelperInUse) && errors.As(err, &refused):
		uses := make([]helperUse, 0, len(refused.Uses))
		for _, u := range refused.Uses {
			uses = append(uses, helperUse{Dashboard: u.Dashboard, Place: u.Place})
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSONBody(w, map[string]any{
			"error":    "in-use",
			"message":  sentence(refused.Plain()),
			"tiles":    len(refused.Uses) + refused.MoreUses,
			"uses":     uses,
			"moreUses": refused.MoreUses,
		})
		return false
	case errors.Is(err, store.ErrHelperEstablished):
		slog.Info("a helper said it is being uninstalled; the computer stays listed until it is removed in Settings › HOPS helpers", "component", "helpers", "helper", id)
		writeCode(w, http.StatusConflict, "established",
			"This computer has already linked to HOPS, so it can only be removed in HOPS (Settings › HOPS helpers).")
		return false
	case errors.Is(err, store.ErrNoHelper):
		writeCode(w, http.StatusNotFound, "helper-unknown", "That computer isn't set up on this HOPS.")
		return false
	case err != nil:
		slog.Error("couldn't remove a helper", "component", "helpers", "helper", id, "detail", storeDetail(err))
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
// while it is unused (never connected or said hello:
// store.RemoveUnusedHelper), so a leaked credential can't take an established
// computer out of HOPS: that is 409 established, and nothing is removed, but
// HOPS keeps that the helper said it is going, so the page and its tiles say
// it was uninstalled and not "check it is switched on" (W3). 204 when removed.
func (r *Router) handleHelperUnpair(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeCode(w, http.StatusMethodNotAllowed, "method-not-allowed", "")
		return
	}
	h, ok := r.helperAuth(w, req)
	if !ok {
		return
	}
	if r.removeHelperWith(w, h.ID, func(id string) error {
		err := store.RemoveUnusedHelper(req.Context(), r.storeDB, id)
		if errors.Is(err, store.ErrHelperEstablished) {
			// If that can't be saved, the page says the computer is offline, and the uninstall itself still tells the
			// person running it that HOPS lists the computer and to remove it.
			if uerr := store.HelperUninstalled(req.Context(), r.storeDB, id, hopstime.NowMillis()); uerr != nil && !errors.Is(uerr, store.ErrNoHelper) {
				slog.Error("couldn't record that a helper was uninstalled", "component", "helpers", "helper", id, "detail", storeDetail(uerr))
			}
		}
		return err
	}) {
		slog.Info("helper removed itself (its install failed)", "component", "helpers", "helper", h.ID, "name", h.Name)
		w.WriteHeader(http.StatusNoContent)
	}
}

// actionsView is a computer's scripts list, asked live and never stored: either the listing it sent (as it
// sent it: its folder, its scripts, the files it ignored, and folderError when it couldn't read the folder)
// with At (now, UTC: when HOPS got it), or Problem (why HOPS has no list) and nothing else, so nothing old is
// ever shown as current (R3).
type actionsView struct {
	Listing json.RawMessage `json:"listing,omitempty"`
	At      *time.Time      `json:"at,omitempty"`
	Problem string          `json:"problem,omitempty"`
}

// couldntReach is the words for a computer HOPS couldn't get a scripts list from, with why.
func couldntReach(name, why string) string {
	return fmt.Sprintf("Couldn't reach \"%s\" — %s. Check it is switched on and the HOPS helper is running.", name, why)
}

// handleHelperActions: GET /api/helpers/{id}/actions asks the computer for its scripts list and waits at most
// listWait. Not connected, an older helper, and no answer in time are each a problem of their own; a listing
// with no scripts, or with folderError, is a listing (reached), never a problem.
func (r *Router) handleHelperActions(w http.ResponseWriter, req *http.Request, id string) {

	h, err := store.GetHelper(req.Context(), r.storeDB, id)
	if errors.Is(err, store.ErrNoHelper) {
		writeCode(w, http.StatusNotFound, "computer-unknown", runErrorText(helpers.CodeUnknown, ""))
		return
	}
	if err != nil {
		slog.Error("couldn't read a helper", "component", "helpers", "helper", id, "detail", storeDetail(err))
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't read that computer. "+plainerr.ReloadAgain)
		return
	}
	if h.UninstalledAt != 0 && !r.helperReg.Online(id) {
		writeJSON(w, actionsView{Problem: fmt.Sprintf("The HOPS helper was uninstalled from \"%s\", so it has no scripts to run. "+
			"Choose another computer, or add that one again (Settings › HOPS helpers › Add a computer) and choose it here.", h.Name)})
		return
	}
	if h.Protocol != 0 && h.Protocol != helpers.ProtocolVersion {
		writeJSON(w, actionsView{Problem: runErrorText(helpers.CodeOutdated, h.Name)})
		return
	}
	l, err := r.helperReg.ListActions(req.Context(), id, listWait)
	if err == nil {
		now := time.Now().UTC()
		writeJSON(w, actionsView{Listing: l, At: &now})
		return
	}
	var problem string
	switch {
	case errors.Is(err, helpers.ErrOutdated):
		problem = runErrorText(helpers.CodeOutdated, h.Name)
	case errors.Is(err, helpers.ErrOffline):
		problem = couldntReach(h.Name, "it isn't connected to HOPS")
	case errors.Is(err, helpers.ErrNoAnswer):
		slog.Warn("a computer didn't send its scripts list in time", "component", "helpers", "helper", id, "name", h.Name, "wait", listWait)
		problem = couldntReach(h.Name, "it didn't answer within "+hopstime.DurationWords(listWait))
	case req.Context().Err() != nil:
		slog.Info("the page asking for a computer's scripts list went before it came", "component", "helpers", "helper", id)
		return // nobody is left to answer
	default:
		slog.Error("couldn't ask a computer for its scripts list", "component", "helpers", "helper", id, "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't ask that computer for its scripts. "+plainerr.TryAgain)
		return
	}
	writeJSON(w, actionsView{Problem: problem})
}
