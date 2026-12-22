package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Edit leases: HOPS's own record of which dashboards are open in an edit
// session, so a write from another browser or device is refused up front
// instead of being caught only when the editor saves.
//
// An edit session takes the lease when it begins (POST
// /api/dashboards/{id}/edit-lease with an empty token: the SERVER makes the
// token, 128 random bits, and returns it), renews it with that token on every
// apply and every 60 s while the session is open, and releases it (DELETE)
// when the session closes. The session sends its token in the
// X-HOPS-Edit-Lease header on its own writes, so it is never refused by its
// own lease. Every other write to that dashboard is refused with a 409 that
// says who holds it (editLeaseRefusal).
//
// A lease expires 2 minutes after its last renewal (a closed laptop, a crashed
// tab), or after the dashboard's edit idle timeout without an apply, whichever
// comes first (an idle timeout of 0 means no idle limit).
//
// Leases live in memory only and are deliberately lost on restart: they
// protect live sessions, nothing else. After a restart an open session finds
// its lease gone on its next renewal and takes it again (or says that another
// browser has it now). Nothing about them is stored or backed up.

const (
	// editLeaseHeader carries the session's token on its own writes.
	editLeaseHeader = "X-HOPS-Edit-Lease"
	// editLeaseRenewWindow: a lease not renewed for this long has expired.
	editLeaseRenewWindow = 2 * time.Minute
	// editLeaseNoIdleCap: with the dashboard's edit idle timeout at 0 (no
	// timeout), a lease still lapses after this long without a change, so a
	// tab forgotten in edit mode never blocks the dashboard (and every restore
	// and reset) for ever. Take over ends one at once.
	editLeaseNoIdleCap = time.Hour
	// editLeaseRevokedKeep: how long a token taken over is remembered (its
	// renewals and saves are refused as taken over, never quietly re-taken).
	editLeaseRevokedKeep = 24 * time.Hour
)

// editLeaseToken is the form of a token the server makes: 32 lowercase hex.
var editLeaseToken = regexp.MustCompile(`^[0-9a-f]{32}$`)

type editLease struct {
	token      string
	since      time.Time // when this token first took it
	lastSeen   time.Time // last take or renewal
	lastActive time.Time // last take or renewal that said the editor changed something
	idle       time.Duration
	holder     string // holderLabel: "Chrome on Windows"
	session    string // the sign-in it was taken or last renewed under (memory only, never sent)
}

// live: renewed within the window and not idle past the dashboard's timeout
// (editLeaseNoIdleCap when that is 0). A sign-out drops its sign-in's leases
// at once (dropSession); an expired sign-in can't renew, so its leases lapse
// within the window.
func (l *editLease) live(now time.Time) bool {
	if now.Sub(l.lastSeen) >= editLeaseRenewWindow {
		return false
	}
	return now.Sub(l.lastActive) < l.idleLimit()
}

// lapsedIdle: renewed recently, but idle past its limit. Only a renewal that
// says the editor changed something brings it back (handleEditLease).
func (l *editLease) lapsedIdle(now time.Time) bool {
	return now.Sub(l.lastSeen) < editLeaseRenewWindow && now.Sub(l.lastActive) >= l.idleLimit()
}

func (l *editLease) idleLimit() time.Duration {
	if l.idle <= 0 {
		return editLeaseNoIdleCap
	}
	return l.idle
}

// editLeases is the in-memory lease map: dashboard id -> lease.
type editLeases struct {
	mu      sync.Mutex
	m       map[string]*editLease
	revoked map[string]revokedLease // tokens taken over (Take over editing), by token
	now     func() time.Time        // time.Now; tests move it
}

// revokedLease is a token whose lease another sign-in took over: when, by
// which browser, and on which dashboard.
type revokedLease struct {
	at          time.Time
	by          string
	dashboardID string
	session     string // the sign-in that took it over (memory only): the same as the reader's is this browser
}

// revokedFor returns the take-over of token, if it was taken over (pruning
// old ones).
func (s *editLeases) revokedFor(token string) (revokedLease, bool) {
	if token == "" {
		return revokedLease{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for t, r := range s.revoked {
		if now.Sub(r.at) > editLeaseRevokedKeep {
			delete(s.revoked, t)
		}
	}
	r, ok := s.revoked[token]
	return r, ok
}

// rekeySession moves the leases of sign-in from to sign-in to (a password
// change gives the caller a new session) and drops every other sign-in's
// leases (the change ended those sign-ins).
func (s *editLeases) rekeySession(from, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, l := range s.m {
		if from != "" && l.session == from {
			l.session = to
		} else {
			delete(s.m, id)
		}
	}
}

// dropSession forgets every lease held under the sign-in session (a sign-out):
// a signed-out editor holds nothing, so other browsers aren't blocked for two
// more minutes. Its unsaved changes stay parked in its page.
func (s *editLeases) dropSession(session string) {
	if session == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, l := range s.m {
		if l.session == session {
			delete(s.m, id)
		}
	}
}

func newEditLeases() *editLeases {
	return &editLeases{m: map[string]*editLease{}, revoked: map[string]revokedLease{}, now: time.Now}
}

// liveOther returns the live lease on id that refuses writer w, or nil: one
// held under another token and another sign-in (see leaseWriter).
func (s *editLeases) liveOther(id string, w leaseWriter) *editLease {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.m[id]
	if l == nil || !l.live(s.now()) || w.holds(l) {
		return nil
	}
	cp := *l
	return &cp
}

// allLive returns every live lease that refuses writer w, by dashboard id.
func (s *editLeases) allLive(w leaseWriter) map[string]editLease {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := map[string]editLease{}
	for id, l := range s.m {
		if !l.live(now) {
			delete(s.m, id) // expired: forget it
		} else if !w.holds(l) {
			out[id] = *l
		}
	}
	return out
}

func newLeaseToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// holderLabel is a short, non-secret description of the browser that holds a
// lease ("Chrome on Windows"), taken from its User-Agent. Only fixed words
// come out, never any part of the header itself.
func holderLabel(ua string) string {
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/") || strings.Contains(ua, "EdgA/") || strings.Contains(ua, "EdgiOS/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/") || strings.Contains(ua, "Opera"):
		browser = "Opera"
	case strings.Contains(ua, "Vivaldi/"):
		browser = "Vivaldi"
	case strings.Contains(ua, "SamsungBrowser/"):
		browser = "Samsung Internet"
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/") || strings.Contains(ua, "Chromium/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	system := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		system = "iPhone"
	case strings.Contains(ua, "iPad"):
		system = "iPad"
	case strings.Contains(ua, "Android"):
		system = "Android"
	case strings.Contains(ua, "CrOS"):
		system = "ChromeOS"
	case strings.Contains(ua, "Windows"):
		system = "Windows"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		system = "macOS"
	case strings.Contains(ua, "Linux"):
		system = "Linux"
	}
	switch {
	case browser != "" && system != "":
		return browser + " on " + system
	case browser != "":
		return browser
	case system != "":
		return "a browser on " + system
	}
	return "an unknown browser"
}

// leaseWriter is who makes a write, as far as leases go: the edit-lease token
// it carries ("" for none) and its sign-in (session id).
//
// Decision: a lease refuses writes from ANOTHER SIGN-IN only. Another browser
// or device has its own sign-in, so the server refuses it (the authority for
// that case). The tabs of one browser share one sign-in: there, this
// browser's own check (editSession.dashboardsBeingEdited, which hears the
// other tabs' edits and leases) refuses first, in its own words, before
// anything is sent. A write carrying the lease's token is its holder's own.
type leaseWriter struct{ token, session string }

func (w leaseWriter) holds(l *editLease) bool {
	return (w.token != "" && w.token == l.token) || (w.session != "" && w.session == l.session)
}

// leaseTokenOf is who makes the write req, for the lease checks.
func leaseTokenOf(req *http.Request) leaseWriter {
	return leaseWriter{token: strings.TrimSpace(req.Header.Get(editLeaseHeader)), session: extractSessionID(req)}
}

// leaseClock is how "since" reads in a refusal: hours and minutes in the HOPS
// time zone (tenet 13). The body also carries `since` (RFC 3339) and this text
// (`sinceText`), so the page can show it in the Date and time style instead.
func leaseClock(t time.Time) string { return hopstime.Clock(t) }

// beingEditedText is the refusal, in words. name is "" when HOPS doesn't know it (review 3.6c list r14, R14-5): the
// dashboard is then "this dashboard", the one the reader is on. sameBrowser: the lease is held under the reader's own
// sign-in, so by another tab or window of this browser, or one closed without letting go (Task 5.A8b, U7: "another
// browser" sent the owner looking for another computer).
func beingEditedText(name string, l editLease, sameBrowser bool) string {
	if sameBrowser {
		return fmt.Sprintf("%s is being edited in another tab or window of this browser (since %s). Save or discard there first; "+
			"a tab closed while editing lets go of it within %s.", leaseSubject(name, "This dashboard"), leaseClock(l.since), leaseLetGo)
	}
	return fmt.Sprintf("%s is being edited in another browser (%s, since %s). Save or discard there first.", leaseSubject(name, "This dashboard"), l.holder, leaseClock(l.since))
}

// leaseLetGo is editLeaseRenewWindow in words.
const leaseLetGo = "2 minutes"

// leaseSubject is a dashboard as a lease refusal names it: its name in double quotes, or unknown when HOPS doesn't
// know it ("This dashboard", "a dashboard"); never "Untitled" for a name merely unknown, never its id.
func leaseSubject(name, unknown string) string {
	if name == "" {
		return unknown
	}
	return "\"" + name + "\""
}

// knownDashboardLabel is a stored dashboard's name for a lease refusal ("Untitled" when blank), or "" when there is no
// stored copy (d nil): the refusal then says "this dashboard", and the browser uses its own name for it.
func knownDashboardLabel(d configdoc.Obj) string {
	if d == nil {
		return ""
	}
	return dashboardLabel(d)
}

// leaseError is the 409 for a write refused by a live lease.
func leaseError(id, name, text string, l editLease, sameBrowser bool) *apiError {
	e := newAPIError(http.StatusConflict, text)
	if sameBrowser {
		e.body["sameBrowser"] = true // the browser's own question says "another tab or window of this browser"
	}
	e.body["detail"] = text
	e.body["editLease"] = true
	e.body["dashboardId"] = id
	e.body["dashboardName"] = name
	e.body["holderLabel"] = l.holder
	e.body["since"] = hopstime.Stamp(l.since)
	e.body["sinceText"] = leaseClock(l.since)
	return e
}

// takenOverText is what an edit whose lease was taken over is told; sameBrowser: by another tab or window of this
// browser.
func takenOverText(name string, rv revokedLease, sameBrowser bool) string {
	if sameBrowser {
		return fmt.Sprintf("Editing %s was taken over in another tab or window of this browser (at %s). Your changes here were not saved there.", leaseSubject(name, "this dashboard"), leaseClock(rv.at))
	}
	return fmt.Sprintf("Editing %s was taken over in another browser (%s, at %s). Your changes here were not saved there.", leaseSubject(name, "this dashboard"), rv.by, leaseClock(rv.at))
}

// takenOverError is the 409 for a renewal or write under a token taken over.
func takenOverError(id, name string, rv revokedLease, reader string) *apiError {
	same := rv.session != "" && rv.session == reader
	text := takenOverText(name, rv, same)
	e := leaseError(id, name, text, editLease{holder: rv.by, since: rv.at}, same)
	e.body["takenOver"] = true
	return e
}

// editLeaseRefusal returns the 409 when dashboard d (stored, with its name) is
// being edited by another writer than w (another token and sign-in); nil otherwise.
//
// It runs inside the write's transaction, but a take is not serialised with
// that transaction: a take landing between this check and the commit lets
// the write through. That is safe: the new editor's base revision is then
// behind, so its Save is refused by the revision check (its draft is kept).
func (r *Router) editLeaseRefusal(id string, d configdoc.Obj, w leaseWriter) *apiError {
	// A write from an edit whose lease another sign-in took over is refused:
	// that edit is told, and keeps its changes (save as a new dashboard).
	if rv, ok := r.leases.revokedFor(w.token); ok && rv.dashboardID == id {
		// Never its id (review 3.6c list r13, R13-11), never "Untitled" for a name HOPS doesn't know (r14, R14-5).
		return takenOverError(id, knownDashboardLabel(d), rv, w.session)
	}
	l := r.leases.liveOther(id, w)
	if l == nil {
		return nil
	}
	name := knownDashboardLabel(d)
	return leaseError(id, name, beingEditedText(name, *l, false), *l, false) // liveOther: another sign-in
}

// anyEditLeaseRefusal is the 409 for a write that replaces every dashboard
// (restore, factory reset) while any lease is live. lead starts the sentence
// ("Nothing was restored: "). It names the dashboard edited longest, and says
// how many more there are. A failure to read the stored names still refuses
// (the dashboard is then "a dashboard", never "Untitled" or its id; review 3.6c list r14, R14-5).
func (r *Router) anyEditLeaseRefusal(lead string, w leaseWriter) *apiError {
	live := r.leases.allLive(w)
	if len(live) == 0 {
		return nil
	}
	ids := make([]string, 0, len(live))
	for id := range live {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := live[ids[i]], live[ids[j]]
		if !a.since.Equal(b.since) {
			return a.since.Before(b.since)
		}
		return ids[i] < ids[j]
	})
	first := ids[0]
	name := "" // unknown when the names can't be read or it isn't stored: "a dashboard", never its id
	if stored, err := r.dashboardsByID(context.Background()); err == nil {
		name = knownDashboardLabel(stored[first])
	} else {
		slog.Warn("edit lease: couldn't read the dashboards' names for a refusal", "component", "edit-lease", "error", err)
	}
	l := live[first]
	text := fmt.Sprintf("%s is being edited in another browser (%s, since %s). Save or discard there first.", leaseSubject(name, "a dashboard"), l.holder, leaseClock(l.since))
	if more := len(ids) - 1; more > 0 {
		text = fmt.Sprintf("%s is being edited in another browser (%s, since %s), and so is %s. Save or discard there first.",
			leaseSubject(name, "a dashboard"), l.holder, leaseClock(l.since), counted.Words(more, "other dashboard", "other dashboards"))
		if more > 1 {
			text = strings.Replace(text, "and so is", "and so are", 1)
		}
	}
	e := leaseError(first, name, lead+text, l, false) // allLive: other sign-ins only
	e.body["others"] = len(ids) - 1
	return e
}

// dashboardsByID is every stored dashboard by its id, each with its name (enough to name it in a message), from the
// tables' index.
func (r *Router) dashboardsByID(ctx context.Context) (map[string]configdoc.Obj, error) {
	index, err := store.Index(ctx, r.storeDB)
	if err != nil {
		return nil, err
	}
	out := make(map[string]configdoc.Obj, len(index))
	for _, e := range index {
		out[e.ID] = configdoc.Obj{"id": e.ID, "name": e.Name}
	}
	return out, nil
}

// handleEditLease: POST takes or renews the lease on dashboard id, DELETE
// releases it. Both are admin-only and CSRF-checked (registered under
// /api/dashboards/, which is protected).
//
// POST body {"token": "", "active": bool}: an empty token takes a new lease
// and the answer carries the token the server made. A token renews that lease;
// if the server no longer has it (a restart, an expiry) and nobody else holds
// the dashboard, the same token takes it again and the answer says
// "retaken": true. "active" says the editor changed something since the last
// renewal (the idle timeout counts from the last active one). A live lease
// under another token is a 409 in words.
//
// DELETE body {"token": "..."}: releases the lease if that token holds it.
// Releasing a lease that is not held (expired, or taken over) is not an
// error: there is nothing left to release ("released": false).
func (r *Router) handleEditLease(w http.ResponseWriter, req *http.Request, id string) {
	var body struct {
		Token  string `json:"token"`
		Active bool   `json:"active"`
		// TakeOver ends another sign-in's live lease and takes it (Take over
		// editing, after the admin confirmed). Its token is remembered as
		// taken over, so that browser's renewals and saves are refused, in
		// words, and it keeps its changes.
		TakeOver bool `json:"takeOver"`
	}
	if req.Method == http.MethodPost || req.ContentLength != 0 {
		if ae := decodeBody(w, req, 1<<12, &body); ae != nil {
			writeAPIError(w, ae)
			return
		}
	}
	if body.Token != "" && !editLeaseToken.MatchString(body.Token) {
		writeJSONError(w, "Not a lease token HOPS made: take a new lease with an empty token", http.StatusBadRequest)
		return
	}
	switch req.Method {
	case http.MethodDelete:
		if body.Token == "" {
			writeDevRefusal(w, "token required: DELETE /api/dashboards/{id}/edit-lease with {\"token\": \"...\"}", http.StatusBadRequest)
			return
		}
		r.leases.mu.Lock()
		released := false
		if l := r.leases.m[id]; l != nil && l.token == body.Token {
			delete(r.leases.m, id)
			released = true
		}
		r.leases.mu.Unlock()
		writeJSON(w, map[string]interface{}{"released": released})
		return
	case http.MethodPost:
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	d, idle, ae := r.leaseDashboard(req, id)
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	label := holderLabel(req.UserAgent())

	s := r.leases
	name := dashboardLabel(d)
	if rv, ok := s.revokedFor(body.Token); ok {
		writeAPIError(w, takenOverError(id, name, rv, extractSessionID(req)))
		return
	}
	s.mu.Lock()
	now := s.now()
	cur := s.m[id]
	tookOver := false
	if cur != nil && cur.live(now) && cur.token != body.Token {
		if !body.TakeOver {
			held := *cur
			s.mu.Unlock()
			same := held.session != "" && held.session == extractSessionID(req)
			writeAPIError(w, leaseError(id, name, beingEditedText(name, held, same), held, same))
			return
		}
		s.revoked[cur.token] = revokedLease{at: now, by: label, dashboardID: id, session: extractSessionID(req)}
		delete(s.m, id)
		cur = nil
		tookOver = true
		body.Token = "" // a new lease, under a new token
	}
	// Lapsed through idleness (still renewed, no change for longer than the
	// idle timeout): a renewal without a change does not bring it back, so
	// an idle editor stops blocking others. A change (active) takes it again.
	if cur != nil && cur.token == body.Token && body.Token != "" && !body.Active && cur.lapsedIdle(now) {
		cur.lastSeen = now
		resp := map[string]interface{}{"token": body.Token, "idle": true, "holderLabel": cur.holder}
		s.mu.Unlock()
		writeJSON(w, resp)
		return
	}
	token := body.Token
	retaken := false
	switch {
	case token == "":
		t, terr := newLeaseToken()
		if terr != nil {
			s.mu.Unlock()
			writeAPIError(w, plainAPIError(http.StatusInternalServerError, "Editing can't start: HOPS hit a problem. Try again", terr))
			return
		}
		token = t
		cur = &editLease{token: token, since: now, lastActive: now}
		s.m[id] = cur
	case cur == nil || !cur.live(now):
		// This session's lease was lost (a restart) or expired, and nobody
		// else has the dashboard: the same token takes it again. Any
		// well-formed token is accepted here (the server made it before a
		// restart, which it can't tell); only admins reach this, and an
		// admin can take a lease anyway.
		retaken = true
		cur = &editLease{token: token, since: now, lastActive: now}
		s.m[id] = cur
	}
	cur.lastSeen = now
	if body.Active {
		cur.lastActive = now
	}
	cur.idle = idle
	cur.holder = label
	cur.session = extractSessionID(req)
	resp := map[string]interface{}{
		"token":       token,
		"since":       hopstime.Stamp(cur.since),
		"holderLabel": cur.holder,
		"retaken":     retaken,
		"takenOver":   tookOver,
	}
	s.mu.Unlock()
	writeJSON(w, resp)
}
