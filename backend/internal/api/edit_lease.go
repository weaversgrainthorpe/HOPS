package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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

// live: renewed within the window and not idle past the dashboard's timeout.
// (A sign-out drops its sign-in's leases at once: dropSession. An expired
// sign-in can't renew, so its leases lapse within the window.)
func (l *editLease) live(now time.Time) bool {
	if now.Sub(l.lastSeen) >= editLeaseRenewWindow {
		return false
	}
	return l.idle <= 0 || now.Sub(l.lastActive) < l.idle
}

// editLeases is the in-memory lease map: dashboard id -> lease.
type editLeases struct {
	mu  sync.Mutex
	m   map[string]*editLease
	now func() time.Time // time.Now; tests move it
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
	return &editLeases{m: map[string]*editLease{}, now: time.Now}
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

// leaseClock is how "since" reads in a refusal: the server's local time,
// hours and minutes. The body also carries `since` (RFC 3339) and this text
// (`sinceText`), so the page can show it in the browser's own time instead.
func leaseClock(t time.Time) string { return t.Local().Format("15:04") }

// beingEditedText is the refusal, in words.
func beingEditedText(name string, l editLease) string {
	return fmt.Sprintf("'%s' is being edited in another browser (%s, since %s). Save or discard there first.", name, l.holder, leaseClock(l.since))
}

// leaseError is the 409 for a write refused by a live lease.
func leaseError(id, name, text string, l editLease) *apiError {
	e := newAPIError(http.StatusConflict, text)
	e.body["detail"] = text
	e.body["editLease"] = true
	e.body["dashboardId"] = id
	e.body["dashboardName"] = name
	e.body["holderLabel"] = l.holder
	e.body["since"] = l.since.UTC().Format(time.RFC3339)
	e.body["sinceText"] = leaseClock(l.since)
	return e
}

// editLeaseRefusal returns the 409 when dashboard d (stored, with its name) is
// being edited by another writer than w (another token and sign-in); nil otherwise.
func (r *Router) editLeaseRefusal(id string, d configdoc.Obj, w leaseWriter) *apiError {
	l := r.leases.liveOther(id, w)
	if l == nil {
		return nil
	}
	name := id
	if d != nil {
		name = dashboardLabel(d)
	}
	return leaseError(id, name, beingEditedText(name, *l), *l)
}

// anyEditLeaseRefusal is the 409 for a write that replaces every dashboard
// (restore, factory reset) while any lease is live. lead starts the sentence
// ("Nothing was restored: "). It names the dashboard edited longest, and says
// how many more there are. A failure to read the stored names still refuses
// (the dashboard is named by its id).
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
	name := first
	if stored, err := configdoc.Load(r.db); err == nil {
		if d, ok := storedDashboards(stored)[first]; ok {
			name = dashboardLabel(d)
		}
	}
	l := live[first]
	text := beingEditedText(name, l)
	if more := len(ids) - 1; more > 0 {
		word := "dashboards"
		if more == 1 {
			word = "dashboard"
		}
		text = fmt.Sprintf("'%s' is being edited in another browser (%s, since %s), and so is %d other %s. Save or discard there first.",
			name, l.holder, leaseClock(l.since), more, word)
		if more > 1 {
			text = strings.Replace(text, "and so is", "and so are", 1)
		}
	}
	e := leaseError(first, name, lead+text, l)
	e.body["others"] = len(ids) - 1
	return e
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
			writeJSONError(w, "token required: DELETE /api/dashboards/{id}/edit-lease with {\"token\": \"...\"}", http.StatusBadRequest)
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
	stored, err := configdoc.Load(r.db)
	if err != nil {
		writeAPIError(w, loadErr(err))
		return
	}
	d, ok := storedDashboards(stored)[id]
	if !ok {
		writeAPIError(w, newAPIError(http.StatusNotFound, "Dashboard not found: "+id))
		return
	}
	idle := time.Duration(configdoc.Resolve(r.settings, d).EditIdleTimeoutMinutes) * time.Minute
	label := holderLabel(req.UserAgent())

	s := r.leases
	s.mu.Lock()
	now := s.now()
	cur := s.m[id]
	if cur != nil && cur.live(now) && cur.token != body.Token {
		held := *cur
		s.mu.Unlock()
		name := dashboardLabel(d)
		writeAPIError(w, leaseError(id, name, beingEditedText(name, held), held))
		return
	}
	token := body.Token
	retaken := false
	switch {
	case token == "":
		t, terr := newLeaseToken()
		if terr != nil {
			s.mu.Unlock()
			writeAPIError(w, newAPIError(http.StatusInternalServerError, "Couldn't make an edit lease token: "+terr.Error()))
			return
		}
		token = t
		cur = &editLease{token: token, since: now, lastActive: now}
		s.m[id] = cur
	case cur == nil || !cur.live(now):
		// This session's lease was lost (a restart) or expired, and nobody
		// else has the dashboard: the same token takes it again.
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
		"since":       cur.since.UTC().Format(time.RFC3339),
		"holderLabel": cur.holder,
		"retaken":     retaken,
	}
	s.mu.Unlock()
	writeJSON(w, resp)
}
