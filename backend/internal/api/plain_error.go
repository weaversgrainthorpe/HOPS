package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// plainCause names a Go error's cause in plain words, or "" (plainerr.Cause).
func plainCause(err error) string { return plainerr.Cause(err) }

// plainFailure is lead ("Couldn't create the backup") plus the plain cause
// when one is known, then where to look: never the raw Go error, which the
// caller logs (writePlainError does both).
func plainFailure(lead string, err error) string {
	return plainFailureNext(lead, err, plainerr.TryAgain)
}

// plainFailureNext is plainFailure with its own next step (for example
// plainerr.ReloadAgain).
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

// pageClosed says that err is only the page that asked having gone before its answer was ready (closed, reloaded,
// left), and logs that at Info: nothing is wrong, and no one is there to be told. ctx is the request's; what is what
// HOPS was reading. Any other failure is false, for the caller to log and answer.
func pageClosed(ctx context.Context, err error, what string) bool {
	var sqlite interface{ Code() int }
	stopped := errors.Is(err, context.Canceled) || errors.As(err, &sqlite) && sqlite.Code()&0xff == 9 // SQLITE_INTERRUPT
	if !stopped || !errors.Is(ctx.Err(), context.Canceled) {
		return false
	}
	slog.Info("a page closed before HOPS had read "+what, "component", "api")
	return true
}

// pageClosedText is the answer nobody is there to read (pageClosed).
const pageClosedText = "The read was stopped. Reload the page."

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

// devRefusalCode marks a refusal only a bug in a page can cause (a body that isn't JSON, a missing id,
// a bad query parameter): the page shows its own plain sentence ("HOPS refused the change as not
// valid. Reload the page and try again.") and keeps these words for the browser console.
const devRefusalCode = "developer_refusal"

// writeDevRefusal writes a developer refusal: {"error": message, "status": status, "code":
// "developer_refusal"}. The message is for developers; users never see it.
func writeDevRefusal(w http.ResponseWriter, message string, status int) {
	writeAPIError(w, devRefusal(message, status))
}

// devRefusal is writeDevRefusal's answer, for a check that gives its refusal back.
func devRefusal(message string, status int) *apiError {
	// The page shows only a plain sentence, so Settings › Logs keeps what was refused.
	slog.Warn("refused a malformed request (a page bug)", "component", "api", "status", status, "error", message)
	e := newAPIError(status, message)
	e.body["code"] = devRefusalCode
	return e
}
