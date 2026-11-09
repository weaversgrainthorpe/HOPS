package autostart

// The Windows start-at-login entry: a value in the current user's Run key.
// (No build tag, so the value is unit-tested on Linux.)
const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "HOPS helper"
)

// runCommand is the Run value's data: the path in double quotes, since it
// has spaces ("HOPS helper") and Windows paths can't hold a double quote.
func runCommand(exe string) string { return `"` + exe + `"` }
