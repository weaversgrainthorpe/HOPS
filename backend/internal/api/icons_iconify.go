package api

import (
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// iconSubsetForTest is a test seam: nil (and unused) unless a test sets it, to make a lookup fail.
var iconSubsetForTest func(prefix string, names []string) ([]byte, error)

// iconifyIconName is one icon name as the Iconify sets spell them.
var iconifyIconName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// serveIconifySet: GET /api/icons/iconify/<prefix>.json?icons=a,b,c (public). The named icons of a
// built-in set (Material Design, Simple Icons, Font Awesome or Iconoir: iconsets.Subset), in the Iconify API's
// form, so the page's icon component draws every built-in icon with no internet
// (#lib/icons/hopsIcons.ts). Any other set is a 404: HOPS includes no other, and never fetches one.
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
	subset := iconsets.Subset
	if iconSubsetForTest != nil {
		subset = iconSubsetForTest
	}
	body, err := subset(prefix, names)
	if err != nil {
		// Never only logged (R2): the admin's sticky notice names the set (iconSetsNotice); the why is in the log.
		r.iconSetsBad.add(prefix)
		slog.Error("a built-in icon set can't be read; its icons show HOPS's plain icon", "component", "icons", "set", prefix, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't read the "+iconsets.Phrase(prefix)+" that come with HOPS", nil, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	// The sets change only with a HOPS update (the same answer for every built-in set).
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(body)
}
