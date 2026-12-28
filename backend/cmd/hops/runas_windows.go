//go:build windows

package main

import "github.com/weaversgrainthorpe/HOPS/internal/selfinstall"

// defaultAccountOps does no user switching on Windows: run the command as
// Administrator instead.
func defaultAccountOps() accountOps {
	return accountOps{
		on:      selfinstall.Windows,
		euid:    func() int { return -1 },
		limited: func() bool { return !selfinstall.IsAdministrator() },
	}
}
