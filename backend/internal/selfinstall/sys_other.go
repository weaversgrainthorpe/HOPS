//go:build !linux

package selfinstall

// OS is this computer. Only Linux is covered.
func OS(Layout, func(string)) (Sys, error) { return nil, ErrNotCovered }
