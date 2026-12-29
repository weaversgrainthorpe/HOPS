package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/licences"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// handleGetLicences serves GET /api/licences (public): the download behind About's "download the licence texts",
// the text `hops licences` prints.
func (r *Router) handleGetLicences(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	text := licences.Text(version.String())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+hopstime.DownloadName("licences", "txt", time.Now(), false, "")+`"`)
	w.Header().Set("Cache-Control", "no-store")
	// Its length, so a download cut short is a failed one in the browser, never a short file.
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	if _, err := w.Write([]byte(text)); err != nil {
		slog.Warn("the download of the licences stopped", "component", "api", "error", err)
	}
}
