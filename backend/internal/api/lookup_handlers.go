package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// POST /api/lookup {url, iconUrl?} → discovery.LookupResult (batch T): the tile dialog
// asks for a name and icon for the address just typed. Admin-only (protected:
// session + CSRF). Bounded like the other outbound probes: the shared SSRF
// policy and limits live in discovery.LookupURL (5 s, 512 KB, 3 redirects, no
// credentials); here a small request body, a per-client rate and a cap on
// lookups running at once.

const (
	// lookupPerMinute: a person typing addresses never comes near it.
	lookupPerMinute = 30
	// lookupAtOnce: lookups running at the same time, server-wide.
	lookupAtOnce = 4
	// maxLookupBody: {"url": "...", "iconUrl": "..."}, two 2 KB addresses and room to spare.
	maxLookupBody = 8 << 10
)

func (r *Router) handleLookup(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		URL string `json:"url"`
		// IconURL: the icon the page declares (Add to HOPS's bookmark), used
		// as the page's own icon in place of /favicon.ico.
		IconURL string `json:"iconUrl"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxLookupBody)).Decode(&body); err != nil {
		writeDevRefusal(w, "The lookup needs a JSON body with the address: {\"url\": \"http://…\"}", http.StatusBadRequest)
		return
	}
	u, err := discovery.ParseLookupURL(body.URL)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, discovery.ErrLookupAddress) {
			msg = "Only http:// and https:// addresses with a host can be looked up."
		}
		writeJSONError(w, msg, http.StatusBadRequest)
		return
	}
	if !r.lookupLimiter.Allow(r.clientIP(req)) {
		writeJSONError(w, "Too many address lookups in the last minute. Wait a moment and try again.", http.StatusTooManyRequests)
		return
	}
	select {
	case r.lookupSlots <- struct{}{}:
		defer func() { <-r.lookupSlots }()
	default:
		writeJSONError(w, "HOPS is already looking up several addresses. Try again in a moment.", http.StatusTooManyRequests)
		return
	}

	// Reverse DNS names an address with no title by its host name (the name order's step 3).
	deps := discovery.LookupDeps{ReverseLookup: net.DefaultResolver.LookupAddr}
	if body.IconURL != "" {
		if pu, perr := discovery.ParseLookupURL(body.IconURL); perr == nil {
			deps.PageIcon = pu
		}
	}
	var warnings []string
	if r.discoveryOrch != nil {
		dets, warns := r.discoveryOrch.Registry().SpecificForScan()
		deps.Detectors = dets
		for _, w := range warns {
			warnings = append(warnings, "A detector could not be used: "+w)
		}
	} else {
		warnings = append(warnings, "App detection is not available, so no app could be recognised.")
	}
	if r.discoveryStore != nil {
		deps.Fingerprint = r.discoveryStore.LookupFingerprint
		deps.IconName = r.discoveryStore.IconDisplayName
	}
	deps.HasPackagedIcon = hasPackagedIcon
	res := discovery.LookupURL(req.Context(), u, deps)
	res.Warnings = append(warnings, res.Warnings...)
	for _, w := range res.Warnings {
		slog.Warn("address lookup: "+w, "component", "api", "host", res.Host)
	}
	writeJSON(w, res)
}

// hasPackagedIcon says whether a Dashboard Icon of that bare name ships with
// HOPS: the host-name icon guess of the lookup and of Discovery's results.
func hasPackagedIcon(name string) bool {
	_, err := fs.Stat(assets.DashboardIcons, "dashboard-icons/"+name+".svg")
	return err == nil
}
