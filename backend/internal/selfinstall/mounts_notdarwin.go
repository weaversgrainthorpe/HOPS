//go:build !darwin

package selfinstall

// macMounts is only asked on a Mac. A test has its own.
var macMounts = func() ([]string, error) { return nil, ErrNotCovered }
