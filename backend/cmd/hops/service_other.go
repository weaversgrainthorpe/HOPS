//go:build !windows

package main

// runAsService: only Windows has a service manager HOPS must answer itself; systemd, launchd and Docker run it as any
// program.
func runAsService(func() bool) (code int, was bool) { return 0, false }
