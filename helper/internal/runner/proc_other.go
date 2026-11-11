//go:build !darwin

package runner

// SystemProcs is nil here: systemd (Linux) and the job (Windows) end a
// helper's scripts with it, so runs aren't recorded.
func SystemProcs() ProcTable { return nil }

// LeadSession: nothing outside macOS.
func LeadSession() {}
