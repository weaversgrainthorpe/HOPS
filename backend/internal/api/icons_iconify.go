package api

import (
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

// iconifyIconName is one icon name as the Iconify sets spell them.
var iconifyIconName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// serveIconifySet: GET /api/icons/iconify/<prefix>.json?icons=a,b,c (public). The named icons of a
// built-in set (Material Design, Simple Icons or Font Awesome: iconsets.Subset), in the Iconify API's
// form, so the page's icon component draws every built-in icon with no internet
// ($lib/icons/hopsIcons.ts). Any other set is a 404: HOPS includes no other, and never fetches one.
// At most iconsets.MaxIcons names a request.
func (r *Router) serveIconifySet(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	file := strings.TrimPrefix(req.URL.Path, "/api/icons/iconify/")
	prefix, ok := strings.CutSuffix(file, ".json")
	if !ok || !iconsets.IsPrefix(prefix) {
		writeJSONError(w, "HOPS has no such icon set.", http.StatusNotFound)
		return
	}
	var names []string
	for _, n := range strings.Split(req.URL.Query().Get("icons"), ",") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if len(n) > 100 || !iconifyIconName.MatchString(n) {
			writeJSONError(w, "That isn't an icon name.", http.StatusBadRequest)
			return
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		writeJSONError(w, "Name the icons to send (icons=a,b).", http.StatusBadRequest)
		return
	}
	if len(names) > iconsets.MaxIcons {
		writeJSONError(w, "Too many icons in one request.", http.StatusBadRequest)
		return
	}
	body, err := iconsets.Subset(prefix, names)
	if err != nil {
		slog.Error("iconify: could not read a built-in icon set", "component", "icons", "set", prefix, "error", err)
		writeJSONError(w, plainFailure("Couldn't read the "+iconsets.Label(prefix)+" icons that come with HOPS", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	// The sets change only with a HOPS update (the same answer for every built-in set).
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(body)
}
