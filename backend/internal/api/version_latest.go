package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/updatecheck"
)

// versionLatestPerMinute: reads of GET /api/version/latest one client may make
// per minute. The page asks once when an admin signs in and once when About
// HOPS opens (a few more while GitHub is being asked); the answer is HOPS's
// own memory, so a client over the limit only gets a 429, never a new request
// to GitHub (that is at most every 12 hours whatever the traffic).
const versionLatestPerMinute = 60

// SetVersionCheckClient gives the GitHub version check its HTTP client
// (main.go: updatecheck.DefaultClient). Until it is set every check fails
// visibly, so a test router can never reach GitHub.
func (r *Router) SetVersionCheckClient(c *http.Client) { r.versionCheck.SetClient(c) }

// handleVersionLatest is GET /api/version/latest: the latest HOPS on GitHub
// and what it means for this one (updatecheck.Result). Public and read-only
// for a signed-out caller (never a request to GitHub); a signed-in admin's
// read starts a check when one is due. The dot on ⓘ is the page's, admin only.
func (r *Router) handleVersionLatest(w http.ResponseWriter, req *http.Request) {
	if !r.versionLimiter.Allow(r.clientIP(req)) {
		w.Header().Set("Retry-After", "60")
		writeJSONError(w, "Too many version checks from here in the last minute. Try again in a minute.", http.StatusTooManyRequests)
		return
	}
	sessionDependent(w) // private, no-store; the answer may differ signed in
	// Only a signed-in admin's page may make HOPS ask GitHub; anyone else reads what HOPS already knows.
	if r.signedInAdmin(req) {
		writeJSON(w, r.versionCheck.StatusRefresh())
		return
	}
	writeJSON(w, r.versionCheck.Status())
}

// signedInAdmin reports whether a read carries a valid session (HOPS has one
// account, the admin). A read never extends the session (as in authMiddleware).
func (r *Router) signedInAdmin(req *http.Request) bool {
	id := extractSessionID(req)
	if id == "" {
		return false
	}
	_, err := r.authService.ValidateSession(id)
	return err == nil
}

// handleVersionCheckNow is POST /api/version/latest (admin, CSRF): ask GitHub
// now, at most once a minute, and answer with the result.
func (r *Router) handleVersionCheckNow(w http.ResponseWriter, req *http.Request) {
	res, left, err := r.versionCheck.CheckNow(req.Context())
	if errors.Is(err, updatecheck.ErrTooSoon) {
		secs := int(math.Ceil(left.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeJSONError(w, fmt.Sprintf("HOPS asked GitHub less than a minute ago. Try again in %d seconds.", secs), http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}
