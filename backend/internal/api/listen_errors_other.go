//go:build !windows

package api

// The syscall.E* constants ListenProblem checks cover every other platform.
func platformListenErrors(error) (inUse, denied, noAddr bool) { return false, false, false }
