package api

import (
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// handleHostNameCheck is GET /api/host-name-check?name=…: one entry of Other names for HOPS checked as Save
// checks the list (settings.HostNameCheck), so Add says at once, in Save's words, what to type instead (Task 5.A8b,
// W8). Nothing is stored: {"name": the entry as kept} or {"problem": the sentence}.
func (r *Router) handleHostNameCheck(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	kept, err := settings.HostNameCheck(req.URL.Query().Get("name"))
	if err != nil {
		writeJSON(w, map[string]string{"problem": err.Error()})
		return
	}
	writeJSON(w, map[string]string{"name": kept})
}
