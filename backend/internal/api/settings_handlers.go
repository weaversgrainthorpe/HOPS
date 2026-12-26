package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// inContainer reports whether HOPS runs in a Docker or Podman container (how to restart it). A variable so tests can
// set it.
var inContainer = func() bool { return detectContainerIn("/") }

// portMapped reports whether that container is on its own network, where the container's port mapping, not Settings,
// decides HOPS's port and who can reach it. On the host's own network (network_mode: host, which the guide suggests
// for Discovery) there is no mapping, and both are set here as on any computer. A variable so tests can set it.
var portMapped = discovery.InDockerNetwork

// detectContainerIn looks for the marker file Docker (/.dockerenv) or Podman
// (/run/.containerenv) puts in a container's root (discovery.DetectContainerIn,
// which Discovery also uses to tell a Docker host from the router). A Proxmox
// LXC container has neither, and changing the port there works as on any host.
func detectContainerIn(root string) bool { return discovery.DetectContainerIn(root) }

// The Settings page's routes (phase 3.5), on the one settings row (store.LiveSettings):
//   GET    /api/settings        every setting as the database holds it now (store.SettingsAnswer)
//   PUT    /api/settings/{key}  save one setting ({"value": …}) or one list ({"list": […]}); chosen
//   DELETE /api/settings/{key}  Reset: back to "not set", so HOPS's default applies
// Admin-only (r.protected in setupRoutes). Nothing is half-saved: each is one transaction in the store.

// timeZoneRow fills in the time zone's row: the zone in use instead of the stored "" (nothing saved), and
// the computer's zone as its default.
func timeZoneRow(d *store.SettingRow) {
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

// settingsError is a store error as the answer: a refusal in its plain words (400), a failure in its plain
// words (500, the technical part in the log only, R4). key is the setting being saved or reset ("" for a
// read): a refusal then names it (settingRefusalWords).
func settingsError(w http.ResponseWriter, err error, what, key string) {
	var refused *store.Refused
	if errors.As(err, &refused) {
		slog.Info("a setting change was refused", "component", "settings", "detail", refused.Detail())
		writeJSONError(w, settingRefusalWords(key, sentence(refused.Plain())), http.StatusBadRequest)
		return
	}
	var failure *store.Failure
	if errors.As(err, &failure) {
		slog.Error("the settings: "+what+" failed", "component", "settings", "detail", failure.Detail())
		writeJSONError(w, sentence(failure.Plain()), http.StatusInternalServerError)
		return
	}
	writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't "+what, plainerr.ReloadAgain, err)
}

// settingRefusalWords is a refused save's words with the setting named first, by the label its row has on
// Settings › Global settings: `"Number of backups kept": use a whole number from 3 to 1000.` The words can
// then be read anywhere (a toast, the log) and still say which setting. The page shows the part after the
// name beside the setting, so it isn't named twice there. A list's refusal already names the entry at
// fault, and a key with no row has no label: both are left as they are. The first word loses its capital
// after the colon unless it is a name ("HOPS").
func settingRefusalWords(key, plain string) string {
	label, onPage := store.PageSettingLabels()[key]
	if !onPage || plain == "" || settings.IsList(key) {
		return plain
	}
	first, size := utf8.DecodeRuneInString(plain)
	if next, _ := utf8.DecodeRuneInString(plain[size:]); unicode.IsUpper(first) && unicode.IsLower(next) {
		plain = string(unicode.ToLower(first)) + plain[size:]
	}
	return `"` + label + `": ` + plain
}

// handleSettingsList answers every setting as the database holds it now: read fresh, so a database that
// can't be read is said (the page shows "couldn't read the settings" with Retry), never the defaults or an
// older copy shown as the saved values.
func (r *Router) handleSettingsList(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fresh, err := r.settings.Fresh(req.Context())
	if err != nil {
		settingsError(w, err, "read the settings", "")
		return
	}
	rows := fresh.Rows()
	for i := range rows {
		d := &rows[i]
		switch {
		case d.Key == settings.KeyProxyTrustedCIDRs:
			// The list the running HOPS trusts was read at start ("" says none).
			inUse := strings.Join(r.trustedInUse, ", ")
			d.InUse = &inUse
			d.PendingRestart = !slices.Equal(r.trustedInUse, fresh.TrustedProxies)
		case d.RestartRequired:
			if v, ok := r.inUseValue(d.Key); ok {
				d.InUse = &v
				def, _ := settings.Lookup(d.Key)
				d.PendingRestart = !sameSettingValue(def, d.Value, v)
			}
		}
		if d.Type == "time_zone" {
			timeZoneRow(d)
		}
		if d.Key == settings.KeyServerOtherNames {
			d.OwnNames, d.OwnNamesUnread = r.hosts.ComputerNames()
			d.TurnedAway = r.hosts.TurnedAway()
		}
	}
	serving := r.servingNow()
	runtime := store.SettingsRuntime{RestartRuntime: restartRuntime(), PortMapped: portMapped(), Port: serving.Port, Listen: serving.Listen, HostOverride: serving.HostOverride}
	if serving.Fallback != nil {
		runtime.Fallback = serving.Fallback
		runtime.FallbackText = listenFallbackText(serving.Fallback)
	}
	writeJSON(w, store.SettingsAnswer{Settings: rows, Runtime: runtime, SyslogOn: fresh.Settings.SyslogOn()})
}

// handleSetting saves (PUT) or resets (DELETE) one setting by key: /api/settings/<key>.
func (r *Router) handleSetting(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPut && req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	key := strings.TrimPrefix(req.URL.Path, "/api/settings/")
	if key == "" || strings.Contains(key, "/") {
		writeDevRefusal(w, "Setting key required", http.StatusBadRequest)
		return
	}
	def, ok := settings.Lookup(key)
	if !ok {
		writeDevRefusal(w, "Unknown setting", http.StatusNotFound)
		return
	}
	isList := settings.IsList(key)

	// Reset is a save of "not set": the default applies (for a list, none).
	var body store.SettingSave
	if req.Method == http.MethodPut {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			writeDevRefusal(w, "Invalid JSON body", http.StatusBadRequest)
			return
		}
		if isList != (body.List != nil) || isList == (body.Value != nil) {
			writeDevRefusal(w, "A list setting is saved with \"list\", any other with \"value\"", http.StatusBadRequest)
			return
		}
	}

	var warning string
	var err error
	switch {
	case key == settings.KeyProxyTrustedCIDRs:
		warning, err = r.settings.SetTrustedProxies(req.Context(), body.List) // Reset: an empty list
	case key == settings.KeySyslogCertificate:
		warning, err = r.settings.SetSyslogCertificates(req.Context(), body.List)
	case key == settings.KeyServerOtherNames:
		// Never a save that turns away the page saving it: the admin would be shut out of this tab at once.
		if why := r.namesLeaveThisPage(req, body.List); why != "" {
			writeJSONError(w, why, http.StatusConflict)
			return
		}
		warning, err = r.settings.SetHostNames(req.Context(), body.List) // Reset: an empty list
	case req.Method == http.MethodDelete:
		// Port and Listen on: never reset to a default HOPS couldn't use after the restart (server_state.go).
		if why := r.checkServerSetting(req, key, def.Default); why != "" {
			writeJSONError(w, why, http.StatusConflict)
			return
		}
		warning, err = r.settings.Reset(req.Context(), key)
	default:
		// Port and Listen on: never saved when HOPS couldn't use them after the restart. The value is
		// checked first, so a wrong one is refused in the setting's own words.
		if _, bad := settings.CheckValue(key, *body.Value); bad == nil {
			if why := r.checkServerSetting(req, key, *body.Value); why != "" {
				writeJSONError(w, why, http.StatusConflict)
				return
			}
		}
		warning, err = r.settings.Set(req.Context(), key, *body.Value)
	}
	if err != nil {
		settingsError(w, err, "save the setting", key)
		return
	}
	slog.Info("setting saved", "component", "settings", "key", key, "reset", req.Method == http.MethodDelete)
	writeJSON(w, store.SettingSaved{Success: true, Warning: warning})
}
