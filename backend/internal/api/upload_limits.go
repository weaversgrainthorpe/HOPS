package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// uploadKind names one of the size-limited uploads (below).
type uploadKind struct {
	key     string // the settings key holding the limit in bytes
	largest string // completes "the largest … is N MB"
	next    string // what to do, when not uploadTooLargeNext
}

var (
	uploadImport     = uploadKind{settings.KeyUploadMaxBytesImport, "file you can import", ""}
	uploadBackground = uploadKind{settings.KeyUploadMaxBytesBackground, "background image allowed", ""}
	uploadIcon       = uploadKind{settings.KeyUploadMaxBytesIcon, "icon file allowed", ""}
	uploadBackup     = uploadKind{settings.KeyUploadMaxBytesBackup, "backup you can upload", ""}
	// Sites from a file reads up to the Largest import file setting (owner 2026-12-12, phase 3.7c c2b).
	uploadFileSites = uploadKind{settings.KeyUploadMaxBytesImport, "file HOPS reads",
		"Choose a smaller file, paste only the part with the addresses, or raise Largest import file on Settings › Global settings › Uploads."}
)

// uploadTooLargeNext is what to do about a file over its limit.
const uploadTooLargeNext = "Choose a smaller file, or raise the limit in Settings › Global settings › Uploads."

// multipartOverhead is the room allowed for the multipart envelope (boundaries,
// part headers, small form fields) on top of the file limit, so that a file
// exactly at the limit is accepted.
const multipartOverhead = 64 << 10

// formatMB renders a byte count the way the admin UI does: whole MB plainly,
// otherwise to one decimal place ("1.5 MB").
func formatMB(n int64) string {
	mb := float64(n) / float64(settings.MB)
	s := strconv.FormatFloat(mb, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	return s + " MB"
}

// uploadTooLargeMessage names both the file's size and the limit.
func uploadTooLargeMessage(kind uploadKind, size, limit int64) string {
	sizeText := "larger than " + formatMB(limit)
	if size > 0 {
		sizeText = formatMB(size)
		if sizeText == formatMB(limit) { // just over: say so rather than "1 MB … 1 MB"
			sizeText = "just over " + formatMB(limit)
		}
	}
	next := kind.next
	if next == "" {
		next = uploadTooLargeNext
	}
	return fmt.Sprintf("This file is %s, but the largest %s is %s. %s", sizeText, kind.largest, formatMB(limit), next)
}

// uploadMaxMemory is how much of a multipart form ParseMultipartForm keeps in
// memory; the rest goes to temp files.
const uploadMaxMemory = 1 << 20

// uploadedFile is the "file" part of a parsed upload form. Its Close also
// removes the form's temp files, so they never outlive the handler: net/http's
// server would remove them when the request ends, but nothing does when a
// handler is called directly (tests), and a second RemoveAll is harmless.
type uploadedFile struct {
	multipart.File
	form *multipart.Form
}

func (f uploadedFile) Close() error {
	err := f.File.Close()
	removeUploadTempFiles(f.form)
	return err
}

// removeUploadTempFiles removes a parsed form's temp files. A failure is
// logged: the upload's own answer has already been given, and a temp file
// left in the system's temp folder harms nothing the admin made.
func removeUploadTempFiles(form *multipart.Form) {
	if form == nil {
		return
	}
	if err := form.RemoveAll(); err != nil {
		slog.Warn("couldn't remove an upload's temp files", "component", "uploads", "error", err)
	}
}

// readLimitedUpload caps the request body, parses the multipart form and
// returns the "file" part. A file over the limit is refused with 413 and a
// message naming the limit and the file's size; one that couldn't be read says
// why (writeUploadUnreadable).
// ok is false when a response has already been written (and the form's temp
// files are already removed). When ok, the caller must Close the file when it
// is done with it: that also removes the form's temp files.
func (r *Router) readLimitedUpload(w http.ResponseWriter, req *http.Request, kind uploadKind) (multipart.File, *multipart.FileHeader, bool) {
	limit := int64(r.settings.Int(kind.key))
	bodyCap := limit + multipartOverhead
	if req.ContentLength > bodyCap {
		// Refuse before reading: the body alone is bigger than any allowed file.
		writeJSONError(w, uploadTooLargeMessage(kind, req.ContentLength, limit), http.StatusRequestEntityTooLarge)
		return nil, nil, false
	}
	// A big file over a slow link takes longer than the server's global
	// timeouts allow: give this request time for the file it may carry.
	expect := bodyCap
	if req.ContentLength > 0 {
		expect = req.ContentLength
	}
	allowLongTransfer(w, expect)
	req.Body = http.MaxBytesReader(w, req.Body, bodyCap)
	// A small in-memory budget: a larger file part spills to a temp file
	// (removed when the caller closes the file, or here on a refusal; a form
	// that fails to parse removes its own), so an upload near its limit never
	// sits in RAM whole before the handler reads it (Pi Zero).
	if err := req.ParseMultipartForm(uploadMaxMemory); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, uploadTooLargeMessage(kind, 0, limit), http.StatusRequestEntityTooLarge)
			return nil, nil, false
		}
		writeUploadUnreadable(w, err, req.ContentLength)
		return nil, nil, false
	}
	// One file per request: a second one would otherwise be ignored silently.
	if n := countFileParts(req.MultipartForm); n > 1 {
		removeUploadTempFiles(req.MultipartForm)
		writeJSONError(w, fmt.Sprintf("Send one file at a time: this request had %d files, so none of them was used.", n), http.StatusBadRequest)
		return nil, nil, false
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		removeUploadTempFiles(req.MultipartForm)
		writeJSONError(w, "Choose a file first.", http.StatusBadRequest)
		return nil, nil, false
	}
	if header.Size > limit {
		file.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		removeUploadTempFiles(req.MultipartForm)
		writeJSONError(w, uploadTooLargeMessage(kind, header.Size, limit), http.StatusRequestEntityTooLarge)
		return nil, nil, false
	}
	return uploadedFile{File: file, form: req.MultipartForm}, header, true
}

// writeUploadUnreadable answers an upload of size bytes that HOPS couldn't read, for its cause, and logs the real one. A
// bigger upload is kept in the system's temporary folder while HOPS reads it (uploadMaxMemory), so that folder can be
// full or not usable; anything else came from what was sent: cut off, too slow, or not a form.
func writeUploadUnreadable(w http.ResponseWriter, err error, size int64) {
	level := slog.LevelError
	if errors.Is(err, io.ErrUnexpectedEOF) || plainerr.ConnReset(err) {
		level = slog.LevelInfo // the page closed, or the connection broke, before all of it arrived: no fault of HOPS's
	}
	slog.Log(context.Background(), level, "couldn't read an upload", "component", "uploads", "error", err, "size", size, "temporary_folder", os.TempDir())
	folder := "the temporary folder (" + os.TempDir() + ") of the computer it runs on"
	room := "room in it for the whole file"
	if size > 0 {
		room = "at least " + formatMB(size) + " of room in it"
	}
	var file *fs.PathError
	switch {
	case plainerr.DiskFull(err):
		writeJSONError(w, "HOPS keeps an upload in "+folder+" while it reads it, and that folder is full. Nothing was changed. "+
			"Make "+room+", then try again; restarting that computer usually empties it.",
			http.StatusInternalServerError)
	case errors.As(err, &file):
		writeJSONError(w, "HOPS couldn't use "+folder+", where it keeps an upload while it reads it. Nothing was changed. "+
			"Check that HOPS is allowed to use that folder, then try again; "+plainerr.IfItKeepsHappening+".", http.StatusInternalServerError)
	default:
		writeJSONError(w, "HOPS couldn't read what your browser sent: the file may not have arrived whole. Nothing was changed. "+
			"Choose the file again and upload it; "+plainerr.IfItKeepsHappening+".", http.StatusBadRequest)
	}
}

// countFileParts is how many files a parsed multipart form holds, under any
// field name.
func countFileParts(form *multipart.Form) int {
	if form == nil {
		return 0
	}
	n := 0
	for _, fhs := range form.File {
		n += len(fhs)
	}
	return n
}

// handleUploadLimits returns the upload limits in bytes so the UI can
// refuse an oversize file before sending it (the server still enforces them).
func (r *Router) handleUploadLimits(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, map[string]int{
		"import":     r.settings.Int(settings.KeyUploadMaxBytesImport),
		"background": r.settings.Int(settings.KeyUploadMaxBytesBackground),
		"icon":       r.settings.Int(settings.KeyUploadMaxBytesIcon),
		"backup":     r.settings.Int(settings.KeyUploadMaxBytesBackup),
	})
}
