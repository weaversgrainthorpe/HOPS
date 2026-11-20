package api

// Sites from a file (Part 3), Settings › Discovery:
//
//	POST   /api/discovery/file-sites        the file's text (raw, ≤ 5 MiB) → addresses remembered, a check started
//	GET    /api/discovery/file-sites        the remembered addresses and the last upload and check
//	DELETE /api/discovery/file-sites        forget them (204)
//	POST   /api/discovery/file-sites/check  check them again → {scanId}, or 409 while a scan runs
//
// The file's text is read into memory, its addresses picked out, and then
// dropped: it is never written to disk, the logs or the database. Only the
// addresses (scheme, host, port and path) and counts are stored. Which ones
// are on the home network is decided in the background check (its name
// lookups are paced and may take minutes), never in this request.

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// fileSitesMaxBytes is the most of a file HOPS reads: a fixed internal limit
// (not a setting), enough for a large bookmarks export.
const fileSitesMaxBytes int64 = 5 << 20

// maxIgnoredSample is how many ignored addresses the list shows by name.
const maxIgnoredSample = 20

// Words the page shows as they are.
const (
	fileSitesTooBigText    = "That file is bigger than 5 MB, the most HOPS reads. Use a smaller file, or paste only the part with the addresses."
	fileSitesNoneFoundText = "No addresses found in this file."
	fileSitesBusyText      = "A scan is running. Try again when it finishes."
)

func (r *Router) handleFileSites(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleListFileSites(w)
	case http.MethodPost:
		r.handleUploadFileSites(w, req)
	case http.MethodDelete:
		r.handleForgetFileSites(w)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// fileUploadAnswer is POST /api/discovery/file-sites's answer.
type fileUploadAnswer struct {
	Found          int     `json:"found"`
	NewCount       int     `json:"newCount"`
	NmapOther      int     `json:"nmapOther"`
	NotRead        int     `json:"notRead"`
	NmapSkipped    int     `json:"nmapSkipped"`
	NmapUnreadable bool    `json:"nmapUnreadable"`
	ScanID         *string `json:"scanId"`
	ScanBusy       bool    `json:"scanBusy"`
	// Message: the plain words for "nothing found" or "a scan is running".
	Message string `json:"message,omitempty"`
}

func (r *Router) handleUploadFileSites(w http.ResponseWriter, req *http.Request) {
	if req.ContentLength > fileSitesMaxBytes {
		writeJSONError(w, fileSitesTooBigText, http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, fileSitesMaxBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSONError(w, fileSitesTooBigText, http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, "HOPS couldn't read the file you sent. Try again.", http.StatusBadRequest)
		return
	}
	ex := discovery.ExtractAddresses(string(body))

	ans := fileUploadAnswer{
		Found: len(ex.Addresses), NmapOther: ex.NmapOther, NotRead: ex.NotRead,
		NmapSkipped: ex.NmapSkipped, NmapUnreadable: ex.NmapUnreadable,
	}
	if len(ex.Addresses) == 0 {
		// Nothing to remember or check: said, and what was remembered before stays.
		ans.Message = fileSitesNoneFoundText
		writeJSON(w, ans)
		return
	}
	n, err := r.discoveryStore.SaveFileAddresses(ex.Addresses)
	if err != nil {
		slog.Error("discovery: couldn't save the addresses from a file", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't save the addresses", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	ans.NewCount = n
	if err := r.discoveryStore.SaveFileUpload(discovery.FileUploadCounts{
		Found: ans.Found, NewCount: n, NmapOther: ans.NmapOther, NotRead: ans.NotRead,
		NmapSkipped: ans.NmapSkipped, NmapUnread: ans.NmapUnreadable,
	}); err != nil {
		slog.Error("discovery: couldn't save a file upload's summary", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("The addresses were saved, but their summary wasn't", err, "Upload the file again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	id, busy, err := r.startFileCheck(req, ex.Paths)
	if err != nil {
		slog.Error("discovery: couldn't start a file check", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("The addresses were saved, but HOPS couldn't start checking them", err, "Press Check again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if busy {
		ans.ScanBusy, ans.Message = true, fileSitesBusyText
	} else {
		ans.ScanID = &id
	}
	writeJSON(w, ans)
}

// startFileCheck starts a file check when no scan is running (busy true
// otherwise). paths are the uploaded file's path words (none on Check again).
func (r *Router) startFileCheck(req *http.Request, paths []string) (id string, busy bool, err error) {
	if !r.discoveryOrch.Reserve() {
		return "", true, nil
	}
	createdBy := 0
	if sid := extractSessionID(req); sid != "" {
		if uid, err := r.authService.ValidateSession(sid); err == nil {
			createdBy = uid
		}
	}
	id = newScanID()
	if _, err := r.discoveryStore.CreateScan(id, discovery.FileScanCIDR, discovery.IntensityFile, "From your file", "", createdBy); err != nil {
		r.discoveryOrch.Release()
		return "", false, err
	}
	r.discoveryOrch.SubmitFileCheck(id, paths)
	return id, false, nil
}

// ignoredSample is one ignored address shown by name, with why.
type ignoredSample struct {
	URL   string `json:"url"`
	State string `json:"state"`
}

func (r *Router) handleListFileSites(w http.ResponseWriter) {
	sites, err := r.discoveryStore.FileSites()
	if err != nil {
		slog.Error("discovery: couldn't read the remembered addresses", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the remembered addresses", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	upload, err := r.discoveryStore.FileUploadSummary()
	if err != nil {
		slog.Error("discovery: couldn't read the file upload summary", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the last upload's summary", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	lastScan, err := r.discoveryStore.LastFileScanID()
	if err != nil {
		slog.Error("discovery: couldn't find the last file check", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't find the last check", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	running, err := r.discoveryStore.FileCheckRunning()
	if err != nil {
		slog.Error("discovery: couldn't tell whether a file check is running", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't tell whether a check is running", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}

	addresses := []discovery.FileSite{}
	ignored := map[string]int{
		discovery.FileStatePublic: 0, discovery.FileStateLookupFail: 0,
		discovery.FileStateNoAddress: 0, discovery.FileStateNotLookedUp: 0,
	}
	sample := []ignoredSample{}
	pending := 0
	for _, s := range sites {
		switch s.State {
		case discovery.FileStateKept, discovery.FileStatePending:
			addresses = append(addresses, s)
			if s.State == discovery.FileStatePending {
				pending++
			}
		default:
			ignored[s.State]++
			if len(sample) < maxIgnoredSample {
				sample = append(sample, ignoredSample{URL: s.URL, State: s.State})
			}
		}
	}
	out := map[string]interface{}{
		"count":         len(sites),
		"pending":       pending,
		"uploadedAt":    nil,
		"upload":        upload,
		"addresses":     addresses,
		"ignored":       ignored,
		"ignoredSample": sample,
		"lastScanId":    nil,
		"checkRunning":  running,
	}
	if upload != nil && upload.At != "" {
		out["uploadedAt"] = upload.At
	}
	if lastScan != "" {
		out["lastScanId"] = lastScan
	}
	writeJSON(w, out)
}

func (r *Router) handleForgetFileSites(w http.ResponseWriter) {
	running, err := r.discoveryStore.FileCheckRunning()
	if err != nil {
		slog.Error("discovery: couldn't tell whether a file check is running", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't forget the addresses", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if running {
		writeJSONError(w, "These addresses are being checked. Wait for the check to finish, or cancel it, then try again.", http.StatusConflict)
		return
	}
	if err := r.discoveryStore.ForgetFileSites(); err != nil {
		slog.Error("discovery: couldn't forget the remembered addresses", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't forget the addresses", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCheckFileSites: POST /api/discovery/file-sites/check (Check again).
func (r *Router) handleCheckFileSites(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sites, err := r.discoveryStore.FileSites()
	if err != nil {
		slog.Error("discovery: couldn't read the remembered addresses", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't start the check", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if len(sites) == 0 {
		writeJSONError(w, "There are no remembered addresses to check. Upload a file first.", http.StatusBadRequest)
		return
	}
	id, busy, err := r.startFileCheck(req, nil)
	if err != nil {
		slog.Error("discovery: couldn't start a file check", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't start the check", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if busy {
		writeJSONError(w, fileSitesBusyText, http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, map[string]string{"scanId": id})
}
