package api

import (
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/updatecheck"
)

// versionLatestPerMinute: reads of GET /api/version/latest one client may make
// per minute. The page asks once when an admin signs in and once when About
// HOPS opens; the answer is HOPS's own memory, so a client over the limit only
// gets a 429, never a request to GitHub.
const versionLatestPerMinute = 60

// SetVersionCheckClient gives the GitHub version check its HTTP client
// (main.go: updatecheck.DefaultClient). Until it is set every check fails
// visibly, so a test router can never reach GitHub.
func (r *Router) SetVersionCheckClient(c *http.Client) { r.versionCheck.SetClient(c) }

// handleVersionLatest is GET /api/version/latest: the latest HOPS on GitHub
// and what it means for this one (updatecheck.Result), as HOPS last found it.
// Public and read-only, from memory: never a request to GitHub. Only the POST
// (an admin's Check now) asks. The dot on ⓘ is the page's, admin only.
func (r *Router) handleVersionLatest(w http.ResponseWriter, req *http.Request) {
	if !r.versionLimiter.Allow(r.clientIP(req)) {
		w.Header().Set("Retry-After", "60")
		writeJSONError(w, "Too many version checks from here in the last minute. Try again in a minute.", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r.versionCheck.Status()) // from memory: a read never makes HOPS ask GitHub
}

// handleVersionCheckNow is POST /api/version/latest (admin, CSRF): ask GitHub
// now, at most once a minute, and answer with the result.
func (r *Router) handleVersionCheckNow(w http.ResponseWriter, req *http.Request) {
	res, left, err := r.versionCheck.CheckNow(req.Context())
	if errors.Is(err, updatecheck.ErrTooSoon) {
		secs := int(math.Ceil(left.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeJSONError(w, "HOPS asked GitHub less than a minute ago. Try again in "+hopstime.DurationWords(time.Duration(secs)*time.Second)+".", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}
