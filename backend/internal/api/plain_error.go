package api

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"syscall"
)

// seeLogs is where a plain failure points for the technical detail.
const seeLogs = "See Settings › Logs."

// plainCause names a Go error's cause in words a user can act on, or "" when
// it is none of the common ones (the raw error then goes to the log only).
func plainCause(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, syscall.ENOSPC):
		return "the disk is full"
	case errors.Is(err, syscall.EDQUOT):
		return "the disk quota is used up"
	case errors.Is(err, syscall.EROFS):
		return "HOPS's data folder is read-only"
	case errors.Is(err, fs.ErrPermission):
		return "HOPS isn't allowed to write to its data folder"
	case errors.Is(err, fs.ErrNotExist):
		return "a file HOPS needs is missing"
	}
	// SQLite's own words for the same causes (it wraps no syscall error).
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "database or disk is full"):
		return "the disk is full"
	case strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy"):
		return "HOPS's database was busy"
	case strings.Contains(s, "readonly database") || strings.Contains(s, "read-only"):
		return "HOPS's data folder is read-only"
	case strings.Contains(s, "permission denied"):
		return "HOPS isn't allowed to write to its data folder"
	case strings.Contains(s, "unable to open database file"):
		return "HOPS couldn't create a file it needs (it may not be allowed to write to that folder)"
	}
	return ""
}

// plainFailure is lead ("Couldn't create the backup") plus the plain cause
// when one is known, then where to look: never the raw Go error, which the
// caller logs (writePlainError does both).
func plainFailure(lead string, err error) string {
	lead = strings.TrimRight(strings.TrimSpace(lead), ".:")
	if c := plainCause(err); c != "" {
		return lead + ": " + c + ". " + seeLogs
	}
	return lead + ". " + seeLogs
}

// logRaw logs the raw error behind a plain failure, at Error, so "See
// Settings › Logs" finds it.
func logRaw(lead string, err error, args ...any) {
	slog.Error(lead, append([]any{"component", "api", "error", err}, args...)...)
}

// writePlainError answers a failure in plain words (plainFailure) and logs
// the raw error. args are extra log attributes.
func writePlainError(w http.ResponseWriter, status int, lead string, err error, args ...any) {
	logRaw(lead, err, args...)
	writeJSONError(w, plainFailure(lead, err), status)
}

// plainAPIError is writePlainError for code that returns an *apiError.
func plainAPIError(status int, lead string, err error, args ...any) *apiError {
	logRaw(lead, err, args...)
	return newAPIError(status, plainFailure(lead, err))
}

// plainOr is err's plain cause, or fallback when none is known.
func plainOr(err error, fallback string) string {
	if c := plainCause(err); c != "" {
		return c
	}
	return fallback
}

// contentTypeWord names an upload's declared picture type as a person would
// ("JPEG" for image/jpeg).
func contentTypeWord(ct string) string {
	t := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ct)), "image/")
	switch t {
	case "jpeg", "jpg", "pjpeg":
		return "JPEG"
	case "svg+xml":
		return "SVG"
	case "":
		return "nothing"
	}
	return strings.ToUpper(t)
}
