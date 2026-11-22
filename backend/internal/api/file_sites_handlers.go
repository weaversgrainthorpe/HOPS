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
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// fileSitesMaxBytes is the most of a file HOPS reads: a fixed internal limit
// (not a setting), enough for a large bookmarks export.
const fileSitesMaxBytes int64 = 5 << 20

// maxIgnoredSample is how many ignored addresses the list shows by name.
const maxIgnoredSample = 20

// The list's page of kept and pending addresses: ?offset=&limit=&q= (q: a search).
const (
	fileSitesPageDefault = 500
	fileSitesPageMax     = 1000
)

// Words the page shows as they are.
const (
	fileSitesNoneFoundText = "No addresses found in this file."
	fileSitesBusyText      = "A scan is running. Try again when it finishes."
	// fileSitesSavedBusyText names what is running (fileSitesBusyReason) and
	// the page's check button, as it then reads (fileCheckButton).
	fileSitesSavedBusyText = "The addresses were saved, but not checked yet: %s. When it finishes, open Addresses HOPS remembers from your file, below, and click %s."
	fileSitesBusyFileCheck = "the check of your last file is still running"
	fileSitesBusyScan      = "a network scan is running"
	fileSitesBusyUnknown   = "another scan or check is running"
	fileSitesPathsLostText = "This file also names paths (like /grafana) to try on your sites. HOPS only tries them straight after an upload: upload the file again when the scan finishes to try them."
	fileSitesUploadBusy    = "HOPS is already reading another file. Try again in a moment."
	fileCheckRestartedText = "The last check didn't finish (HOPS restarted). Open Addresses HOPS remembers from your file, below, and click Check again."
	fileCheckUnfinished    = "The last check didn't finish. Open Addresses HOPS remembers from your file, below, and click Check again."
	// fileSitesForgotNotTidiedText: the addresses were forgotten, but SQLite's older copy wasn't cleared.
	fileSitesForgotNotTidiedText = "HOPS forgot the addresses, but an older copy may stay in HOPS's data folder until HOPS restarts. Restart HOPS to clear it now. Details are in Settings › Logs."
	fileCheckDeletedText         = "The last check was deleted from Settings › Discovery, so its answers aren't shown. Open Addresses HOPS remembers from your file, below, and click Check again."
	// fileUploadNotesNotKept: what the upload read couldn't be kept with its check.
	fileUploadNotesNotKept = "HOPS couldn't save what it read from your file (how many addresses it found, and any it left out), so this page can't say it. Details are in Settings › Logs."
)

// fileSitesTooBigText: the limit is said from fileSitesMaxBytes, never written twice.
var fileSitesTooBigText = fmt.Sprintf("That file is bigger than %d MB, the most HOPS reads. Use a smaller file, or paste only the part with the addresses.", fileSitesMaxBytes>>20)

// fileSitesPublicText says how many public IP addresses were left out.
func fileSitesPublicText(n int) string {
	what := "addresses in this file aren't on your home network, so HOPS left them out"
	if n == 1 {
		what = "address in this file isn't on your home network, so HOPS left it out"
	}
	return fmt.Sprintf("%d %s. HOPS keeps no list of public sites.", n, what)
}

// fileSitesNotSavedText says how many new addresses the limit kept out.
func fileSitesNotSavedText(n int) string {
	what := "addresses weren't"
	if n == 1 {
		what = "address wasn't"
	}
	return fmt.Sprintf("%d %s added: HOPS remembers at most %d. To start again, open Addresses HOPS remembers from your file, below, and click Forget these.", n, what, discovery.MaxFileSites)
}

func (r *Router) handleFileSites(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleListFileSites(w, req)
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
	Found          int  `json:"found"`
	NewCount       int  `json:"newCount"`
	NmapOther      int  `json:"nmapOther"`
	NotRead        int  `json:"notRead"`
	NmapSkipped    int  `json:"nmapSkipped"`
	NmapUnreadable bool `json:"nmapUnreadable"`
	// NotSaved: new addresses not added because HOPS remembers at most 10,000.
	NotSaved int `json:"notSaved"`
	// Public: IP addresses in the file that aren't on the home network, left
	// out before anything was stored (privacy).
	Public   int     `json:"public"`
	ScanID   *string `json:"scanId"`
	ScanBusy bool    `json:"scanBusy"`
	// Messages: plain words the page shows as they are ("nothing found",
	// "a scan is running", the limit, paths not tried).
	Messages []string `json:"messages"`
}

func (r *Router) handleUploadFileSites(w http.ResponseWriter, req *http.Request) {
	if req.ContentLength > fileSitesMaxBytes {
		writeJSONError(w, fileSitesTooBigText, http.StatusRequestEntityTooLarge)
		return
	}
	select {
	case r.fileUploadSlot <- struct{}{}:
		defer func() { <-r.fileUploadSlot }()
	default:
		writeJSONError(w, fileSitesUploadBusy, http.StatusConflict)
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
	if ex.Refused != "" {
		// A file built to use up memory (nmap XML nested too deep): refused
		// in plain words, and nothing is stored.
		writeJSONError(w, ex.Refused, http.StatusBadRequest)
		return
	}

	ans := fileUploadAnswer{
		Found: len(ex.Addresses), NmapOther: ex.NmapOther, NotRead: ex.NotRead,
		NmapSkipped: ex.NmapSkipped, NmapUnreadable: ex.NmapUnreadable, Messages: []string{},
	}
	if len(ex.Addresses) == 0 {
		// Nothing to remember or check: said, and what was remembered before stays.
		ans.Messages = append(ans.Messages, fileSitesNoneFoundText)
		writeJSON(w, ans)
		return
	}
	// Privacy: an IP address that isn't on the home network needs no lookup to
	// judge, so it is left out now and never stored, listed or backed up.
	home, public := discovery.DropPublicAddresses(ex.Addresses)
	ans.Public = public
	if public > 0 {
		ans.Messages = append(ans.Messages, fileSitesPublicText(public))
	}
	if len(home) == 0 {
		writeJSON(w, ans) // nothing to remember: what was remembered before stays
		return
	}
	n, notSaved, err := r.discoveryStore.SaveFileAddresses(home)
	if err != nil {
		slog.Error("discovery: couldn't save the addresses from a file", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't save the addresses", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	ans.NewCount, ans.NotSaved = n, notSaved
	if notSaved > 0 {
		ans.Messages = append(ans.Messages, fileSitesNotSavedText(notSaved))
	}
	if err := r.discoveryStore.SaveFileUpload(discovery.FileUploadCounts{
		Found: ans.Found, NewCount: n, NmapOther: ans.NmapOther, NotRead: ans.NotRead,
		NmapSkipped: ans.NmapSkipped, NmapUnread: ans.NmapUnreadable,
	}); err != nil {
		slog.Error("discovery: couldn't save a file upload's summary", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("The addresses were saved, but their summary wasn't", err, "Upload the file again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// The page's check button reads Check now until the first check, then Check again (fileCheckButton).
	button := r.fileCheckButton()
	notes := &discovery.FileUploadNotes{FileUploadCounts: discovery.FileUploadCounts{
		Found: ans.Found, NewCount: n, NmapOther: ans.NmapOther, NotRead: ans.NotRead,
		NmapSkipped: ans.NmapSkipped, NmapUnread: ans.NmapUnreadable,
	}, Public: public, NotSaved: notSaved, AlreadyRemembered: len(home) - n - notSaved}
	id, busy, err := r.startFileCheck(req, ex.Paths, home, notes)
	if err != nil {
		slog.Error("discovery: couldn't start a file check", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("The addresses were saved, but HOPS couldn't start checking them", err, "Open Addresses HOPS remembers from your file, below, and click "+button+"; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if busy {
		ans.ScanBusy = true
		ans.Messages = append(ans.Messages, fmt.Sprintf(fileSitesSavedBusyText, r.fileSitesBusyReason(), button))
		if len(ex.Paths) > 0 {
			ans.Messages = append(ans.Messages, fileSitesPathsLostText)
		}
	} else {
		ans.ScanID = &id
	}
	writeJSON(w, ans)
}

// fileSitesBusyReason says what is running when an upload can't be checked:
// the last file's check, or a network scan. If HOPS can't tell, it says so
// without guessing.
func (r *Router) fileSitesBusyReason() string {
	running, err := r.discoveryStore.FileCheckRunning()
	switch {
	case err != nil:
		slog.Error("discovery: couldn't tell whether a file check is running", "component", "discovery", "error", err)
		return fileSitesBusyUnknown
	case running:
		return fileSitesBusyFileCheck
	default:
		return fileSitesBusyScan
	}
}

// fileCheckButton is what the page's check button reads now: "Check now" until
// the remembered addresses have had a check (none started yet), then "Check
// again". If HOPS can't tell, "Check again" (the button the page shows most).
func (r *Router) fileCheckButton() string {
	upload, err := r.discoveryStore.FileUploadSummary()
	if err == nil && (upload == nil || upload.CheckScanID == "") {
		return "Check now"
	}
	return "Check again"
}

// startFileCheck starts a file check when no scan is running (busy true
// otherwise). paths are the uploaded file's path words (none on Check again).
//
// upload: what the upload read from its file (nil on Check again), kept with
// the check so its results page says it (Task 126).
func (r *Router) startFileCheck(req *http.Request, paths []string, fileAddrs []discovery.FileAddress, upload *discovery.FileUploadNotes) (id string, busy bool, err error) {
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
	if _, err := r.discoveryStore.CreateScan(id, discovery.FileScanCIDR, discovery.IntensityFile, "From your file", createdBy); err != nil {
		r.discoveryOrch.Release()
		return "", false, err
	}
	// The last check's answers are cleared now, not when the worker starts:
	// the list never shows them as current meanwhile.
	if err := r.discoveryStore.BeginFileCheck(id); err != nil {
		_ = r.discoveryStore.SetScanState(id, discovery.StateFailed, "HOPS couldn't clear the last check's answers, so it didn't check again.")
		r.discoveryOrch.Release()
		return "", false, err
	}
	if upload != nil {
		if err := r.discoveryStore.SaveFileCheckUpload(id, *upload); err != nil {
			// The check still runs; its results page says what it can't show.
			slog.Error("discovery: couldn't keep an upload's counts with its check", "component", "discovery", "scan_id", id, "error", err)
			r.discoveryOrch.AddWarning(id, fileUploadNotesNotKept)
		}
	}
	r.discoveryOrch.SubmitFileCheck(id, paths, fileAddrs)
	return id, false, nil
}

// ignoredSample is one ignored address shown by name, with why.
type ignoredSample struct {
	URL   string `json:"url"`
	State string `json:"state"`
}

// fileCheckStatus is where the last check stands. State: "none" (never
// checked), "running" (Since: when it started; no older answers are shown
// meanwhile), "done" (the upload's lastCheck is its summary) or "incomplete"
// (it never finished; Problem says so in plain words).
type fileCheckStatus struct {
	State   string `json:"state"`
	ScanID  string `json:"scanId,omitempty"`
	Since   string `json:"since,omitempty"`
	Problem string `json:"problem,omitempty"`
}

func (r *Router) fileCheckStatus(upload *discovery.FileUpload) (fileCheckStatus, error) {
	if upload == nil || upload.CheckScanID == "" {
		return fileCheckStatus{State: "none"}, nil
	}
	st := fileCheckStatus{ScanID: upload.CheckScanID, Since: upload.CheckStartedAt}
	sc, err := r.discoveryStore.GetScan(upload.CheckScanID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		st.State, st.Problem = "incomplete", fileCheckDeletedText
		if upload.LastCheck != nil {
			st.State, st.Problem = "done", "" // the scan was deleted; its summary still stands
		}
		return st, nil
	case err != nil:
		return st, err
	case sc.State == discovery.StatePending || sc.State == discovery.StateRunning:
		st.State = "running"
	case upload.LastCheck != nil:
		st.State = "done"
	case sc.ErrorMessage == discovery.RestartedScanReason:
		st.State, st.Problem = "incomplete", fileCheckRestartedText
	default:
		st.State, st.Problem = "incomplete", fileCheckUnfinished
	}
	return st, nil
}

func (r *Router) handleListFileSites(w http.ResponseWriter, req *http.Request) {
	offset, limit := 0, fileSitesPageDefault
	if v := req.URL.Query().Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeDevRefusal(w, "offset must be a whole number, 0 or more.", http.StatusBadRequest)
			return
		}
		offset = n
	}
	if v := req.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > fileSitesPageMax {
			writeDevRefusal(w, fmt.Sprintf("limit must be a whole number from 1 to %d.", fileSitesPageMax), http.StatusBadRequest)
			return
		}
		limit = n
	}
	fail := func(lead string, err error) {
		slog.Error("discovery: couldn't load the remembered addresses", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext(lead, err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
	}
	counts, err := r.discoveryStore.FileSiteCounts()
	if err != nil {
		fail("Couldn't load the remembered addresses", err)
		return
	}
	listed := []string{discovery.FileStateKept, discovery.FileStatePending}
	query := req.URL.Query().Get("q")
	addresses, matched, err := r.discoveryStore.FileSitesSearch(listed, query, offset, limit)
	if err != nil {
		fail("Couldn't load the remembered addresses", err)
		return
	}
	// Public addresses are not remembered (privacy): they are only a count, from the
	// last check's summary, and never in the sample.
	ignoredStates := []string{discovery.FileStateLookupFail, discovery.FileStateNoAddress, discovery.FileStateNotLookedUp}
	ignoredRows, err := r.discoveryStore.FileSitesPage(ignoredStates, 0, maxIgnoredSample)
	if err != nil {
		fail("Couldn't load the remembered addresses", err)
		return
	}
	upload, err := r.discoveryStore.FileUploadSummary()
	if err != nil {
		fail("Couldn't load the last upload's summary", err)
		return
	}
	check, err := r.fileCheckStatus(upload)
	if err != nil {
		fail("Couldn't tell where the last check stands", err)
		return
	}
	lastScan, err := r.discoveryStore.LastFileScanID()
	if err != nil {
		fail("Couldn't find the last check", err)
		return
	}

	total := 0
	for _, n := range counts {
		total += n
	}
	ignored := map[string]int{}
	for _, st := range ignoredStates {
		ignored[st] = counts[st]
	}
	ignored[discovery.FileStatePublic] = 0
	if upload != nil && upload.LastCheck != nil {
		ignored[discovery.FileStatePublic] = upload.LastCheck.Public
	}
	sample := []ignoredSample{}
	for _, s := range ignoredRows {
		sample = append(sample, ignoredSample{URL: s.URL, State: s.State})
	}
	out := map[string]interface{}{
		"count":       total,
		"max":         discovery.MaxFileSites,
		"kept":        counts[discovery.FileStateKept],
		"pending":     counts[discovery.FileStatePending],
		"uploadedAt":  nil,
		"upload":      upload,
		"check":       check,
		"addresses":   addresses,
		"offset":      offset,
		"limit":       limit,
		"listedTotal": counts[discovery.FileStateKept] + counts[discovery.FileStatePending],
		// matched: how many of the listed ones hold ?q= (all of them with no q).
		"matched":       matched,
		"q":             query,
		"ignored":       ignored,
		"ignoredSample": sample,
		"lastScanId":    nil,
		"checkRunning":  check.State == "running",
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
	if err := r.discoveryStore.ForgetFileSites(); discovery.JournalNotTidied(err) {
		// Forgotten: only an older copy may stay on disk for now. Said, never as a failure.
		slog.Error("discovery: forgot the remembered addresses, but couldn't tidy the database journal", "component", "discovery", "error", err)
		writeJSON(w, map[string]string{"warning": fileSitesForgotNotTidiedText})
		return
	} else if err != nil {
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
	id, busy, err := r.startFileCheck(req, nil, nil, nil)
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
