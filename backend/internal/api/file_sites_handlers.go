package api

// Sites from a file (Part 3; Task 142: only this file), Settings › Discovery:
//
//	POST /api/discovery/scan/file   the file's text (raw, ≤ 5 MiB) → a check of its addresses started as the latest
//	                                scan (discovery_scan.go, handleStartFileCheck)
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
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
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

// readUploadedFile reads a file's text sent to a check route and picks out its addresses, within the upload limits:
// at most FileSitesMaxBytes (also for a body of no declared length), one upload read at a time, and a file built to
// use up memory refused. ok false: the refusal is written. Otherwise the caller holds the upload slot until it calls
// done. POST /api/discovery/scan/file uses it.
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
