package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Settings › Discovery › Detectors on the tables (3.7b step b12). A detector is named by its ref: "yours:<id>" for
// one of yours, a built-in's key ("core/plex") for a built-in; in an address the ref is path-escaped
// ("core%2Fplex"), so it is one part of the address.
//
//	GET    /api/discovery/detectors                 the list (store.DetectorsAnswer)
//	POST   /api/discovery/detectors                 Add detector (store.DetectorSave) → 201 store.DetectorSaved
//	PUT    /api/discovery/detectors/{ref}           Edit…: yours, or your copy of a built-in (made on its first save)
//	PATCH  /api/discovery/detectors/{ref}           a detector switched on or off: yours, or a built-in (store.DetectorSwitch)
//	DELETE /api/discovery/detectors/{ref}           yours: Delete (?withResults=1: with its results in the latest
//	                                                scan); a built-in: Reset to built-in
//	POST   /api/discovery/detectors/{ref}/keep      Keep mine: your copy of a built-in that changed since
//	POST   /api/discovery/detectors/reset-bundled   Reset all to built-in
//
// Every change takes HOPS's backup first (tablesChange: owner, 2026-12-11, D1 "a"); a backup that couldn't be made
// is said in the answer's warning. A refusal is said in plain words (400), a failure too (500); a damaged detector
// fails the whole list (the page shows it couldn't load the list, with Retry), never the built-ins alone.

const detectorsPrefix = "/api/discovery/detectors/"

// detectorGoneText: the detector named isn't there (deleted, or a built-in not changed).
const detectorGoneText = "That detector isn't there any more, or has no changes of yours. Reload the page."

// detectorError is a store error as the answer: gone (404), a refusal in its plain words (400), anything else a
// plain failure (500). The technical words go to the log only (R4).
func detectorError(w http.ResponseWriter, err error, what string) {
	if errors.Is(err, store.ErrNoDetector) {
		writeJSONError(w, detectorGoneText, http.StatusNotFound)
		return
	}
	var refused *store.Refused
	if errors.As(err, &refused) {
		slog.Info("a detector change was refused", "component", "discovery", "detail", refused.Detail())
		writeJSONError(w, sentence(refused.Plain()), http.StatusBadRequest)
		return
	}
	var failure *store.Failure
	if errors.As(err, &failure) {
		slog.Error("a detector change failed", "component", "discovery", "what", what, "detail", failure.Detail())
		writeJSONError(w, sentence(failure.Plain()), http.StatusInternalServerError)
		return
	}
	writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't "+what, plainerr.ReloadAgain, err)
}

// detectorRefused is a definition discovery.CheckDefinition refused, in its words.
func detectorRefused(w http.ResponseWriter, err error) bool {
	var ve *discovery.ValidationError
	if !errors.As(err, &ve) {
		return false
	}
	writeJSONError(w, sentence("Couldn't save the detector, nothing was changed: "+ve.Reason), http.StatusBadRequest)
	return true
}

// readDetectorSave reads a save's body: the whole definition. A body HOPS's page never sends is a dev refusal.
func readDetectorSave(w http.ResponseWriter, req *http.Request) (store.DetectorSave, bool) {
	var body store.DetectorSave
	dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeDevRefusal(w, `A detector's save needs a JSON body: {"name", "description", "icon", "category", "urlPath", "confidence", "enabled", "ports", "rules"}`, http.StatusBadRequest)
		return body, false
	}
	return body, true
}

// handleDiscoveryDetectorsCollection: GET (the list) and POST (Add detector) on /api/discovery/detectors.
func (r *Router) handleDiscoveryDetectorsCollection(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil {
		writeJSONError(w, scanNoTablesWords("Couldn't load the detectors"), http.StatusInternalServerError)
		return
	}
	switch req.Method {
	case http.MethodGet:
		list, err := store.ReadDetectorList(req.Context(), r.storeDB)
		if err != nil {
			detectorError(w, err, "load the detectors")
			return
		}
		writeJSON(w, list)
	case http.MethodPost:
		body, ok := readDetectorSave(w, req)
		if !ok {
			return
		}
		d := body.Definition(0)
		if err := discovery.CheckDefinition(&d, false); err != nil {
			if !detectorRefused(w, err) {
				detectorError(w, err, "save the detector")
			}
			return
		}
		id, err := store.SaveDetector(req.Context(), r.storeDB, d, hopstime.NowMillis())
		if err != nil {
			detectorError(w, err, "save the detector")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		writeJSONBody(w, store.DetectorSaved{Ref: store.YoursDetectorRef(id), Warning: backupWarning(req)})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// detectorAddress is the ref an address under /api/discovery/detectors/ names (path-escaped, one part), and what
// follows it ("" or "keep"); false for an address that names none.
func detectorAddress(req *http.Request) (ref, sub string, ok bool) {
	rest, found := strings.CutPrefix(req.URL.EscapedPath(), detectorsPrefix)
	if !found || rest == "" {
		return "", "", false
	}
	part, sub, _ := strings.Cut(rest, "/")
	ref, err := url.PathUnescape(part)
	if err != nil || ref == "" || strings.Contains(sub, "/") {
		return "", "", false
	}
	return ref, sub, true
}

// handleDiscoveryDetectorsItem: one detector (PUT, PATCH, DELETE), Keep mine (POST …/keep) and Reset all to built-in
// (POST …/reset-bundled).
func (r *Router) handleDiscoveryDetectorsItem(w http.ResponseWriter, req *http.Request) {
	ref, sub, ok := detectorAddress(req)
	if !ok || (sub != "" && sub != "keep") {
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	if r.storeDB == nil {
		writeJSONError(w, scanNoTablesWords("Couldn't change the detector"), http.StatusInternalServerError)
		return
	}
	ctx := req.Context()
	switch {
	case ref == "reset-bundled" && sub == "":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		n, err := store.ResetAllBuiltIns(ctx, r.storeDB)
		if err != nil {
			detectorError(w, err, "reset the detectors to built-in")
			return
		}
		writeJSON(w, store.DetectorsReset{Reset: n, Warning: backupWarning(req)})
		return
	case sub == "keep":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if _, yours := store.ParseYours(ref); yours {
			writeJSONError(w, detectorGoneText, http.StatusNotFound) // Keep mine is for a built-in you changed
			return
		}
		if err := store.KeepChangedBuiltIn(ctx, r.storeDB, ref, hopstime.NowMillis()); err != nil {
			detectorError(w, err, "keep your version")
			return
		}
		writeJSON(w, store.DetectorChanged{OK: true, Warning: backupWarning(req)})
		return
	}
	id, yours := store.ParseYours(ref)
	switch req.Method {
	case http.MethodPut:
		body, ok := readDetectorSave(w, req)
		if !ok {
			return
		}
		d := body.Definition(id)
		// A detector that is Off may be saved with nothing to match (one whose only rule was its site icons).
		if err := discovery.CheckDefinition(&d, true); err != nil {
			if !detectorRefused(w, err) {
				detectorError(w, err, "save the detector")
			}
			return
		}
		var err error
		if yours {
			_, err = store.SaveDetector(ctx, r.storeDB, d, hopstime.NowMillis())
		} else {
			d.ID = 0
			_, err = store.SaveChangedBuiltIn(ctx, r.storeDB, ref, d, hopstime.NowMillis())
		}
		if err != nil {
			detectorError(w, err, "save the detector")
			return
		}
		writeJSON(w, store.DetectorSaved{Ref: ref, Warning: backupWarning(req)})
	case http.MethodPatch:
		var body store.DetectorSwitch
		if err := decodeJSONBody(req, &body); err != nil || body.Enabled == nil {
			writeDevRefusal(w, `Switching a detector on or off needs a JSON body: {"enabled": true|false}`, http.StatusBadRequest)
			return
		}
		// A built-in is switched as one of yours is: Off, a scan runs neither your copy of it nor HOPS's own
		// definition (owner 2026-12-12, "off really means off").
		var err error
		if yours {
			err = store.SetDetectorEnabled(ctx, r.storeDB, id, *body.Enabled, hopstime.NowMillis())
		} else {
			err = store.SwitchBuiltIn(ctx, r.storeDB, ref, *body.Enabled, hopstime.NowMillis())
		}
		if err != nil {
			detectorError(w, err, "switch the detector")
			return
		}
		writeJSON(w, store.DetectorChanged{OK: true, Warning: backupWarning(req)})
	case http.MethodDelete:
		if !yours {
			if err := store.ResetBuiltIn(ctx, r.storeDB, ref); err != nil {
				detectorError(w, err, "reset the detector to built-in")
				return
			}
			writeJSON(w, store.DetectorChanged{OK: true, Warning: backupWarning(req)})
			return
		}
		n, err := store.DeleteDetector(ctx, r.storeDB, id, req.URL.Query().Get("withResults") == "1")
		if err != nil {
			detectorError(w, err, "delete the detector")
			return
		}
		writeJSON(w, store.DetectorDeleted{Results: n, Warning: backupWarning(req)})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
