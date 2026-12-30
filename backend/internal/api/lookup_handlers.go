package api

import (
	"encoding/json"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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
// credentials, and no key typed into the address); here a small request body, a per-client rate and a cap on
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
			warnings = append(warnings, store.WarningWords(w)) // each says which detector, and what to do
		}
	} else {
		warnings = append(warnings, "App detection is not available, so no app could be recognised.")
	}
	deps.HasPackagedIcon = hasPackagedIcon
	res := discovery.LookupURL(req.Context(), u, deps)
	if res.IconSource == discovery.IconFromPage && !r.savablePageIcon(res.IconURL) {
		// The site has an icon, but Save would refuse it: said now, never offered.
		res.IconURL, res.IconSource, res.IconProblem = "", "", discovery.IconUnreadable
	}
	res.Warnings = append(warnings, res.Warnings...)
	for _, w := range res.Warnings {
		slog.Warn("address lookup: "+w, "component", "api", "host", res.Host)
	}
	writeJSON(w, res)
}

// savablePageIcon: the page's own icon (a data: address) is one Save takes (picturesAddDataURL).
func (r *Router) savablePageIcon(dataURL string) bool {
	_, data, err := decodeImageDataURL(dataURL)
	if err != nil {
		return false
	}
	_, ok := r.usablePageIcon(data)
	return ok
}

// hasPackagedIcon says whether a Dashboard Icon of that bare name ships with
// HOPS: the host-name icon guess of the lookup and of Discovery's results.
func hasPackagedIcon(name string) bool {
	_, err := fs.Stat(assets.DashboardIcons, "dashboard-icons/"+name+".svg")
	return err == nil
}
