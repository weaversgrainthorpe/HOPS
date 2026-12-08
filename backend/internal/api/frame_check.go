package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// POST /api/frame-check {url} → status.FrameVerdict: the tile dialog asks,
// when "When clicked, open" is Inside HOPS, whether the site at the address
// lets HOPS show it in a window (status.Checker.CheckFrame: the status
// checker's own guarded probe, one GET, headers only). Admin-only
// (protected: session + CSRF); it runs only on the admin's own action, so it
// works with status checks Off. Bounded like the address lookup: a small
// body, the lookup's per-client rate and its cap on requests running at once.
// The answer is always one of three: opens, refuses, or couldn't check (and
// why); never an empty "fine".

// maxFrameCheckBody: {"url": "..."}, a 2 KB address and room to spare.
const maxFrameCheckBody = 4 << 10

func (r *Router) handleFrameCheck(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxFrameCheckBody)).Decode(&body); err != nil {
		writeDevRefusal(w, "The check needs a JSON body with the address: {\"url\": \"http://…\"}", http.StatusBadRequest)
		return
	}
	r.linkScanMu.Lock()
	scanner := r.linkScanner
	r.linkScanMu.Unlock()
	if scanner == nil {
		writeJSONError(w, "HOPS can't check sites yet: its status checks haven't started. Restart HOPS (Settings › Global settings › Restart HOPS).", http.StatusServiceUnavailable)
		return
	}
	if !r.lookupLimiter.Allow(r.clientIP(req)) {
		writeJSONError(w, "Too many sites checked in the last minute. Wait a moment and try again.", http.StatusTooManyRequests)
		return
	}
	select {
	case r.lookupSlots <- struct{}{}:
		defer func() { <-r.lookupSlots }()
	default:
		writeJSONError(w, "HOPS is already checking several addresses. Try again in a moment.", http.StatusTooManyRequests)
		return
	}
	writeJSON(w, scanner.CheckFrame(req.Context(), strings.TrimSpace(body.URL), hopsOrigin(req, r.isSecureRequest(req))).
		Then(status.FrameNoOriginInDialog))
}

// hopsOrigin is the address the admin's browser uses for HOPS
// ("http://192.168.1.5:8080"): the request's Origin when it is a web origin
// (a browser sends it with every POST), else the Host it asked for, over
// https when the request came that way (secure).
func hopsOrigin(req *http.Request, secure bool) string {
	if o := req.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Path == "" {
			return u.Scheme + "://" + u.Host
		}
	}
	scheme := "http"
	if secure {
		scheme = "https"
	}
	return scheme + "://" + req.Host
}
