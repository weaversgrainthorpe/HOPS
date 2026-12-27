//go:build !linux

package selfinstall

// OS is this computer. Only Linux is covered.
func OS(Layout) (Sys, error) { return nil, ErrNotCovered }
