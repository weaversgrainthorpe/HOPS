package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// inContainer reports whether HOPS runs in a Docker or Podman container, where the port is set
// by the container's port mapping rather than in Settings. A variable so tests can set it.
var inContainer = func() bool { return detectContainerIn("/") }

// detectContainerIn looks for the marker file Docker (/.dockerenv) or Podman
// (/run/.containerenv) puts in a container's root (discovery.DetectContainerIn,
// which Discovery also uses to tell a Docker host from the router). A Proxmox
// LXC container has neither, and changing the port there works as on any host.
func detectContainerIn(root string) bool { return discovery.DetectContainerIn(root) }

// settingDTO is what the API returns for each setting — the definition plus
// the current value. Keeps the frontend from having to merge two arrays.
type settingDTO struct {
	Key             string   `json:"key"`
	Type            string   `json:"type"`
	Value           string   `json:"value"`
	Default         string   `json:"default"`
	RestartRequired bool     `json:"restartRequired"`
	Description     string   `json:"description"`
	Min             int      `json:"min,omitempty"`
	Max             int      `json:"max,omitempty"`
	Enum            []string `json:"enum,omitempty"`
	// ZeroOff: 0 means off; the admin UI shows a tick box (see settings.Definition).
	ZeroOff bool `json:"zeroOff,omitempty"`
	// AdjustedFrom is the value that was stored when the setting was changed
	// on load (out of range, or not one of its choices); absent otherwise. A
	// pointer, so an empty stored value is still reported. The admin UI shows
	// it as a notice until the setting is saved.
	AdjustedFrom *string `json:"adjustedFrom,omitempty"`
	// InUse is, for a setting that applies after a restart, the value the
	// running server uses (read when it started); PendingRestart is true
	// when the saved value differs from it. The page's "Applies after
	// restart" banner comes from these, so it survives a reload.
	InUse          *string `json:"inUse,omitempty"`
	PendingRestart bool    `json:"pendingRestart,omitempty"`
	// The time zone (type time_zone, tenet 13): Zones is every zone it may be set to; Value is the
	// zone in use and Default the computer's (UTC when it can't be read). FromComputer: nothing is
	// saved, so the zone in use was taken from the computer; ComputerUnread: the computer's zone
	// couldn't be read; ConfirmZone: HOPS uses UTC without anyone having chosen it, so the admin is
	// asked to choose one (the time-zone notice), and Save stays available to confirm UTC itself.
	Zones          []string `json:"zones,omitempty"`
	FromComputer   bool     `json:"fromComputer,omitempty"`
	ComputerUnread bool     `json:"computerUnread,omitempty"`
	ConfirmZone    bool     `json:"confirmZone,omitempty"`
}

// timeZoneDTO fills in the time zone's row: the zone in use rather than the stored "" (nothing saved),
// and the computer's zone as its default.
func timeZoneDTO(d *settingDTO) {
	st := hopstime.Current()
	d.Zones = hopstime.Zones()
	d.Value = st.Name
	d.FromComputer = !st.Saved
	d.ComputerUnread = st.Computer == ""
	d.ConfirmZone = st.UsesUTCByDefault()
	d.Default = st.Computer
	if d.Default == "" {
		d.Default = "UTC"
	}
}

// handleSettingsList returns every setting's definition + current value.
// Admin-only (registered via r.protected in setupRoutes).
func (r *Router) handleSettingsList(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	defs := r.settings.AllDefinitions()
	values := r.settings.All()
	adjusted := r.settings.Adjustments()
	out := make([]settingDTO, 0, len(defs))
	for _, d := range defs {
		var inUse *string
		pending := false
		if v, ok := r.inUseValue(d.Key); ok && d.RestartRequired {
			inUse = &v
			pending = !sameSettingValue(d, values[d.Key], v)
		}
		out = append(out, settingDTO{
			Key:             d.Key,
			Type:            d.Type,
			Value:           values[d.Key],
			Default:         d.Default,
			RestartRequired: d.RestartRequired,
			Description:     d.Description,
			Min:             d.Min,
			Max:             d.Max,
			Enum:            d.Enum,
			ZeroOff:         d.ZeroOff,
			AdjustedFrom:    adjustedFrom(adjusted, d.Key),
			InUse:           inUse,
			PendingRestart:  pending,
		})
		if d.Type == "time_zone" {
			timeZoneDTO(&out[len(out)-1])
		}
	}
	serving := r.servingNow()
	runtime := restartRuntime()
	runtime["port"], runtime["listen"] = serving.Port, serving.Listen
	if serving.HostOverride != "" {
		runtime["hostOverride"] = serving.HostOverride
	}
	if serving.Fallback != nil {
		runtime["fallback"] = serving.Fallback
		runtime["fallbackText"] = listenFallbackText(serving.Fallback)
	}
	writeJSON(w, map[string]any{"settings": out, "runtime": runtime})
}

// handleSettingUpdate updates one setting by key. The URL is
// /api/settings/<key> and the body is {"value": "..."}.
func (r *Router) handleSettingUpdate(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPut {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := strings.TrimPrefix(req.URL.Path, "/api/settings/")
	if key == "" || strings.Contains(key, "/") {
		writeDevRefusal(w, "Setting key required", http.StatusBadRequest)
		return
	}
	if _, ok := r.settings.Definition(key); !ok {
		writeDevRefusal(w, "Unknown setting", http.StatusNotFound)
		return
	}

	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}

	// Port and Listen on: never saved when HOPS couldn't use them after the
	// restart (server_state.go).
	if err := r.settings.Validate(key, body.Value); err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if why := r.checkServerSetting(req, key, body.Value); why != "" {
		writeJSONError(w, why, http.StatusConflict)
		return
	}

	if err := r.settings.Set(key, body.Value); err != nil {
		if errors.Is(err, settings.ErrPersist) {
			// Not the value's fault: logged, and said as HOPS's own failure (Task 162, M1).
			logRaw("setting not saved: the database write failed", err, "key", key)
			writeJSONError(w, "HOPS couldn't write the setting to its database. Try again; if it keeps happening, see Settings › Logs.", http.StatusInternalServerError)
			return
		}
		// Validation failures from settings.Set are safe to surface — they
		// describe why the value was rejected (range, format, enum).
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	slog.Info("setting updated", "component", "settings", "key", key)
	writeJSONSuccess(w)
}

// adjustedFrom is the stored value a setting was changed from on load, or nil
// when it wasn't changed (an empty stored value is still reported).
func adjustedFrom(adjusted map[string]string, key string) *string {
	if v, ok := adjusted[key]; ok {
		return &v
	}
	return nil
}
