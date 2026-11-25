// Package utcstamp is the HOPS helper's one way to write a moment (HOPS's tenet 13, one time zone):
// always UTC, always marked with a Z, never this computer's own zone. The helper is a program of its
// own (it can't use HOPS's internal/hopstime), so this is its copy of the same rule; the
// `one-time-zone` guard refuses time formatting anywhere else in the helper.
package utcstamp

import "time"

// Line is the time at the start of a log line: "2026-11-25T04:20:57Z".
func Line(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// Compact is the time in a file name's suffix: "20261125T042057Z".
func Compact(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
