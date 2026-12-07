// Package plainerr names a Go error's cause in words a user can act on, so a
// message shown to the user never carries raw Go error text or a path. The
// raw error belongs in the log; callers log it.
package plainerr

import (
	"errors"
	"io/fs"
	"strings"
	"syscall"
)

// SeeLogs is where a plain failure points for the technical detail.
const SeeLogs = "See Settings › Logs."

// ReportWhere is where to report a fault in HOPS, in the one wording every "please report it" uses (review 3.6c list
// r18, R18-1; R29 7, R5, tenet 12): the ⓘ in the top bar opens About HOPS, whose Report issue opens the issues page.
// The browser's twin is REPORT_WHERE (lib/utils/reportWhere.ts), checked to be the same words.
const ReportWhere = "About HOPS (the ⓘ in the top bar) › Report issue"

// Cause is err's cause in plain words, or "" when it is none of the common
// ones (only the log then says what happened).
func Cause(err error) string {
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
		return "HOPS isn't allowed to use a file in its data folder"
	case errors.Is(err, fs.ErrNotExist):
		return "a file HOPS needs is missing"
	}
	// SQLite's own words for the same causes (it wraps no syscall error).
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "database or disk is full") || strings.Contains(s, "no space left on device"):
		return "the disk is full"
	case strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy"):
		return "HOPS's database was busy"
	case strings.Contains(s, "readonly database") || strings.Contains(s, "read-only file system"):
		return "HOPS's data folder is read-only"
	case strings.Contains(s, "permission denied"):
		return "HOPS isn't allowed to use a file in its data folder"
	case strings.Contains(s, "unable to open database file"):
		return "HOPS couldn't create a file it needs (it may not be allowed to write to that folder)"
	}
	return ""
}

// Reason is a clause for a notice ("… failed: <Reason>"): the plain cause, or
// where the details are when it isn't known.
func Reason(err error) string {
	if c := Cause(err); c != "" {
		return c
	}
	return "the details are in Settings › Logs"
}
