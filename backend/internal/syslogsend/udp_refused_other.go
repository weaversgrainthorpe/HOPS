//go:build !windows

package syslogsend

import "net"

// hearRefusals: a connected UDP socket already says that nothing listens where a line went (see udp_refused_windows.go).
func hearRefusals(net.Conn) {}
