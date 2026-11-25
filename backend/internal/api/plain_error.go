package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// checkDataFolder is the one next step for a file HOPS couldn't read or write
// in its data folder: what to check, and where to find the folder.
const checkDataFolder = "Check that HOPS can read and write its data folder (About HOPS, the ⓘ in the top bar, shows where it is)."

// seeLogs is where a plain failure points for the technical detail.
const seeLogs = plainerr.SeeLogs

// plainCause names a Go error's cause in plain words, or "" (plainerr.Cause).
func plainCause(err error) string { return plainerr.Cause(err) }

// plainFailure is lead ("Couldn't create the backup") plus the plain cause
// when one is known, then where to look: never the raw Go error, which the
// caller logs (writePlainError does both).
func plainFailure(lead string, err error) string {
	return plainFailureNext(lead, err, seeLogs)
}

// plainFailureNext is plainFailure with its own next step (for example
// "Reload the page; if it keeps happening, see Settings › Logs.").
func plainFailureNext(lead string, err error, next string) string {
	lead = strings.TrimRight(strings.TrimSpace(lead), ".:")
	if c := plainCause(err); c != "" {
		return lead + ": " + c + ". " + next
	}
	return lead + ". " + next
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

// writePlainErrorNext is writePlainError with its own next step.
func writePlainErrorNext(w http.ResponseWriter, status int, lead, next string, err error, args ...any) {
	logRaw(lead, err, args...)
	writeJSONError(w, plainFailureNext(lead, err, next), status)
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

// countOf is "1 picture" / "3 pictures": the count with its own words.
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// devRefusalCode marks a refusal only a bug in a page can cause (a body that isn't JSON, a missing id,
// a bad query parameter): the page shows its own plain sentence ("HOPS refused the change as not
// valid. Reload the page and try again.") and keeps these words for the browser console.
const devRefusalCode = "developer_refusal"

// writeDevRefusal writes a developer refusal: {"error": message, "status": status, "code":
// "developer_refusal"}. The message is for developers; users never see it.
func writeDevRefusal(w http.ResponseWriter, message string, status int) {
	// The page shows only a plain sentence, so Settings › Logs keeps what was refused.
	slog.Warn("refused a malformed request (a page bug)", "component", "api", "status", status, "error", message)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeJSONBody(w, map[string]any{"error": message, "status": status, "code": devRefusalCode})
}

// sqliteTimeLayout is how SQLite's datetime('now') and CURRENT_TIMESTAMP write a
// moment: UTC, with no zone marker.
const sqliteTimeLayout = "2006-01-02 15:04:05"

// utcTimeText is a stored moment as the page reads it: RFC 3339 in UTC ("…Z"),
// so a browser never reads SQLite's zone-less form as its own local time
// (Task 162 fix round, I5). Already-zoned forms are normalised too; anything
// else is sent as it is, and the page then says it can't read it.
func utcTimeText(s string) string {
	for _, layout := range []string{time.RFC3339Nano, sqliteTimeLayout, "2006-01-02T15:04:05", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s
}
