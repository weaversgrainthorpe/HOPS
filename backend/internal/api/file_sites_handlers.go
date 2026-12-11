package api

// Sites from a file (Part 3; Task 142: only this file), Settings › Discovery:
//
//	POST /api/discovery/file-sites   the file's text (raw, ≤ 5 MiB) → a check of its addresses started
//
// A check covers the addresses in the file just given, and nothing else.
// The file's text is read into memory, its addresses picked out, and then
// dropped: it is never written to disk, the logs or the database. The
// addresses are held in memory for the check only; what the check finds is
// kept with it, like any scan. HOPS keeps no list of addresses between
// checks: to check again, give it the file again.

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// FileSitesMaxBytes is the most of a file HOPS reads: a fixed internal limit
// (not a setting), enough for a large bookmarks export.
const FileSitesMaxBytes int64 = 5 << 20

// Words the page shows as they are.
const (
	fileSitesNoneFoundText = "No addresses found in this file."
	fileSitesBusyFileCheck = "HOPS is still checking another file. Give it this file again when that check finishes."
	fileSitesBusyScan      = "A network scan is running. Give HOPS this file again when the scan finishes."
	fileSitesBusyUnknown   = "Another scan or check is running. Give HOPS this file again when it finishes."
	fileSitesUploadBusy    = "HOPS is already reading another file. Try again in a moment."
)

// fileSitesTooBigText: the limit is said from FileSitesMaxBytes, never written twice.
var fileSitesTooBigText = fmt.Sprintf("That file is bigger than %d MB, the most HOPS reads. Use a smaller file, or paste only the part with the addresses.", FileSitesMaxBytes>>20)

func (r *Router) handleFileSites(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodPost:
		r.handleUploadFileSites(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// fileUploadAnswer is POST /api/discovery/file-sites's answer.
type fileUploadAnswer struct {
	// Found: the addresses in the file (NotRead of them past a limit).
	Found          int  `json:"found"`
	NmapOther      int  `json:"nmapOther"`
	NotRead        int  `json:"notRead"`
	NmapSkipped    int  `json:"nmapSkipped"`
	NmapUnreadable bool `json:"nmapUnreadable"`
	// CaddyUnreadable / JSONUnreadable: the file is shaped like Caddy's JSON
	// config / like JSON, but isn't valid JSON.
	CaddyUnreadable bool `json:"caddyUnreadable"`
	JSONUnreadable  bool `json:"jsonUnreadable"`
	// What the proxy settings in the file held that HOPS couldn't use: the
	// same counts a started check keeps (FileUploadNotes). The page says each
	// non-zero one in the words its results page's warnings use, also when no
	// check starts (a Caddy config forwarding only to container names, say).
	ProxyLocal     int `json:"proxyLocal"`
	ProxyNotPaired int `json:"proxyNotPaired"`
	ProxyNoAddress int `json:"proxyNoAddress"`
	ProxyTooDeep   int `json:"proxyTooDeep"`
	// Task 161: an Nginx Proxy Manager export that isn't valid JSON, Caddy's
	// JSON config with no site HOPS can read, and the names the proxy
	// settings forward (above 0: a proxy's settings).
	NPMUnreadable bool    `json:"npmUnreadable"`
	CaddyNoSites  bool    `json:"caddyNoSites"`
	ProxySites    int     `json:"proxySites"`
	ProxyPatterns int     `json:"proxyPatterns"`
	ScanID        *string `json:"scanId"`
	ScanBusy      bool    `json:"scanBusy"`
	// Messages: plain words the page shows as they are ("nothing found",
	// "a scan is running").
	Messages []string `json:"messages"`
}

// readUploadedFile reads a file's text sent to a check route and picks out its addresses, within the upload limits:
// at most FileSitesMaxBytes (also for a body of no declared length), one upload read at a time, and a file built to
// use up memory refused. ok false: the refusal is written. Otherwise the caller holds the upload slot until it calls
// done. Both file routes use it (the old /api/discovery/file-sites until phase 3.7b's b18, and
// /api/discovery/scan/file).
func (r *Router) readUploadedFile(w http.ResponseWriter, req *http.Request) (ex discovery.Extracted, done func(), ok bool) {
	if req.ContentLength > FileSitesMaxBytes {
		writeJSONError(w, fileSitesTooBigText, http.StatusRequestEntityTooLarge)
		return ex, nil, false
	}
	select {
	case r.fileUploadSlot <- struct{}{}:
	default:
		writeJSONError(w, fileSitesUploadBusy, http.StatusConflict)
		return ex, nil, false
	}
	done = func() { <-r.fileUploadSlot }
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, FileSitesMaxBytes))
	if err != nil {
		done()
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSONError(w, fileSitesTooBigText, http.StatusRequestEntityTooLarge)
			return ex, nil, false
		}
		writeJSONError(w, "HOPS couldn't read the file you sent. Try again.", http.StatusBadRequest)
		return ex, nil, false
	}
	ex = discovery.ExtractAddresses(string(body))
	if ex.Refused != "" {
		// A file built to use up memory (nmap XML nested too deep, JSON
		// with far more pieces than a real proxy file): refused
		// in plain words, and nothing is kept.
		done()
		writeJSONError(w, ex.Refused, http.StatusBadRequest)
		return ex, nil, false
	}
	return ex, done, true
}

// uploadFacts is what an upload read from its file, as a check keeps it.
func uploadFacts(ex discovery.Extracted) discovery.FileUploadNotes {
	return discovery.FileUploadNotes{Found: len(ex.Addresses) + ex.NotRead, NotRead: ex.NotRead, NmapOther: ex.NmapOther,
		NmapSkipped: ex.NmapSkipped, NmapUnread: ex.NmapUnreadable, CaddyUnread: ex.CaddyUnreadable,
		JSONUnread: ex.JSONUnreadable, ProxyLocal: ex.ProxyLocal, ProxyNotPaired: ex.ProxyNotPaired,
		ProxyNoAddress: ex.ProxyNoAddress, ProxyTooDeep: ex.ProxyTooDeep, NPMUnread: ex.NPMUnreadable,
		CaddyNoSites: ex.CaddyNoSites, ProxySites: ex.ProxySites, ProxyPatterns: ex.ProxyPatterns}
}

// jsonUnreadWords: a JSON file that couldn't be read, said when no check starts (a started check says it on its
// results page, in the same words).
func jsonUnreadWords(ex discovery.Extracted) []string {
	var out []string
	if ex.CaddyUnreadable {
		out = append(out, discovery.FileCaddyUnreadableText)
	}
	switch {
	case ex.NPMUnreadable:
		out = append(out, discovery.FileNPMUnreadableText)
	case ex.JSONUnreadable:
		out = append(out, discovery.FileJSONUnreadableText)
	}
	if ex.CaddyNoSites {
		out = append(out, discovery.FileCaddyNoSitesText)
	}
	return out
}

func (r *Router) handleUploadFileSites(w http.ResponseWriter, req *http.Request) {
	ex, done, ok := r.readUploadedFile(w, req)
	if !ok {
		return
	}
	defer done()
	ans := fileUploadAnswer{
		Found: len(ex.Addresses) + ex.NotRead, NmapOther: ex.NmapOther, NotRead: ex.NotRead,
		NmapSkipped: ex.NmapSkipped, NmapUnreadable: ex.NmapUnreadable, CaddyUnreadable: ex.CaddyUnreadable,
		JSONUnreadable: ex.JSONUnreadable, ProxyLocal: ex.ProxyLocal, ProxyNotPaired: ex.ProxyNotPaired,
		ProxyNoAddress: ex.ProxyNoAddress, ProxyTooDeep: ex.ProxyTooDeep, Messages: []string{},
		NPMUnreadable: ex.NPMUnreadable, CaddyNoSites: ex.CaddyNoSites, ProxySites: ex.ProxySites,
		ProxyPatterns: ex.ProxyPatterns,
	}
	// When no check starts, the page shows only these sentences, so a JSON
	// file that couldn't be read is said here (a started check says it on its
	// results page, in the same words).
	jsonUnread := func() { ans.Messages = append(ans.Messages, jsonUnreadWords(ex)...) }
	if len(ex.Addresses) == 0 {
		ans.Messages = append(ans.Messages, fileSitesNoneFoundText)
		jsonUnread()
		writeJSON(w, ans)
		return
	}
	id, busy, err := r.startFileCheck(req, discovery.PlanFromExtracted(ex), uploadFacts(ex))
	if err != nil {
		slog.Error("discovery: couldn't start a file check", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("HOPS couldn't start checking the addresses", err, "Give it the file again; "+plainerr.IfItKeepsHappening+"."), http.StatusInternalServerError)
		return
	}
	if busy {
		// Nothing is kept: the file is checked only when given again.
		ans.ScanBusy = true
		ans.Messages = append(ans.Messages, r.fileSitesBusyReason())
		jsonUnread()
	} else {
		ans.ScanID = &id
	}
	writeJSON(w, ans)
}

// fileSitesBusyReason says what is running when an upload can't be checked:
// another file's check, or a network scan. If HOPS can't tell, it says so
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

// startFileCheck starts a check of plan when no scan is running (busy true
// otherwise). upload: what the upload read from its file, kept with the
// check so its results page says it.
func (r *Router) startFileCheck(req *http.Request, plan *discovery.FilePlan, upload discovery.FileUploadNotes) (id string, busy bool, err error) {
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
	if err := r.discoveryStore.SaveFileCheckUpload(id, upload); err != nil {
		// The check still runs, and its counts are in the latest-scan tables from its start (phase 3.7a): only
		// the old page's copy is missing, which the routes stop reading at phase 3.7b.
		slog.Error("discovery: couldn't keep an upload's counts with its check", "component", "discovery", "scan_id", id, "error", err)
	}
	plan.Upload = upload
	r.discoveryOrch.SubmitFileCheck(id, plan)
	return id, false, nil
}
