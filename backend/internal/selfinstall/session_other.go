//go:build !linux

package selfinstall

// cantRun is for Linux, where a disk can be mounted so that no program can be started from it.
var cantRun = func(string) (bool, error) { return false, nil }
