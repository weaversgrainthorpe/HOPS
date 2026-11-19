package api

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// POST /api/discovery/site-icon {url} → the site's icon, as a scan sees it
// (Task 89): Add fingerprint and a detector's Add site icon ask for a site's
// address and show its icon, never a number. Admin-only (protected: session +
// CSRF). It is the address lookup's fetch (discovery.SiteIconAt: the shared
// SSRF policy, 5 s, 512 KB, 3 redirects, no credentials) with the lookup's
// per-client rate and its cap on lookups running at once.
//
// The answer is always a 200 for an address HOPS tried:
//
//	{reached, dataUrl?, hash?, problem?, error?, known?}
//
// problem is "no-answer" (error says why), "no-icon" or "unreadable". hash is
// the icon's internal key, sent back on save and never shown. known names the
// fingerprint or detector that already recognises that icon.

// siteIconKnown is who already recognises an icon.
type siteIconKnown struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	DetectorID string `json:"detectorId,omitempty"`
}

type siteIconAnswer struct {
	discovery.SiteIconResult
	Known *siteIconKnown `json:"known,omitempty"`
	// Warning: whether the icon is already recognised couldn't be checked.
	Warning string `json:"warning,omitempty"`
}

func (r *Router) handleSiteIcon(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxLookupBody)).Decode(&body); err != nil {
		writeDevRefusal(w, "The request needs a JSON body with the site's address: {\"url\": \"http://…\"}", http.StatusBadRequest)
		return
	}
	u, err := discovery.ParseLookupURL(body.URL)
	if err != nil {
		writeJSONError(w, "Enter the site's whole address, starting with http:// or https:// (for example http://192.168.1.20:3000).", http.StatusBadRequest)
		return
	}
	if !r.lookupLimiter.Allow(r.clientIP(req)) {
		writeJSONError(w, "Too many addresses were tried in the last minute. Wait a minute, then try again.", http.StatusTooManyRequests)
		return
	}
	select {
	case r.lookupSlots <- struct{}{}:
		defer func() { <-r.lookupSlots }()
	default:
		writeJSONError(w, "HOPS is already looking up several addresses. Try again in a moment.", http.StatusTooManyRequests)
		return
	}

	res := discovery.SiteIconAt(req.Context(), u, discovery.LookupDeps{ReverseLookup: net.DefaultResolver.LookupAddr})
	out := siteIconAnswer{SiteIconResult: res}
	if res.Hash != nil {
		known, warn := r.siteIconClaim(*res.Hash)
		out.Known, out.Warning = known, warn
	}
	writeJSON(w, out)
}

// siteIconClaim is the fingerprint (yours or a built-in that is on) or the
// detector that already recognises icon number h, as GET
// /api/discovery/fingerprints/{hash} answers it. A failed check is a warning,
// never "not recognised".
func (r *Router) siteIconClaim(h int32) (*siteIconKnown, string) {
	if r.discoveryStore != nil {
		f, ok, err := r.discoveryStore.LookupFingerprint(h)
		if err != nil {
			slog.Warn("site icon: fingerprint lookup failed", "component", "discovery", "error", err)
			return nil, plainFailure("HOPS couldn't check whether it already recognises this icon", err)
		}
		if ok {
			return &siteIconKnown{Name: f.Name, Source: f.Source}, ""
		}
	}
	if r.discoveryOrch != nil {
		if id, name := r.discoveryOrch.Registry().FaviconClaimantDetector(h); id != "" {
			return &siteIconKnown{Name: name, Source: "detector", DetectorID: id}, ""
		}
	}
	return nil, ""
}
