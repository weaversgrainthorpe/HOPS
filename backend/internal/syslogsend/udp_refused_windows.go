package syslogsend

import (
	"context"
	"log/slog"
	"net"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// hearRefusals asks Windows to say on this UDP socket that nothing listens where a line went. Go switches that off on every
// UDP socket it makes (net/fd_windows.go), so without this a syslog server that is down would look as if it took every line.
func hearRefusals(conn net.Conn) {
	err := func() error {
		sc, ok := conn.(syscall.Conn)
		if !ok {
			return windows.ERROR_NOT_SUPPORTED
		}
		raw, err := sc.SyscallConn()
		if err != nil {
			return err
		}
		on, got := [4]byte{1}, uint32(0) // a Windows BOOL that is true
		var set error
		if err := raw.Control(func(fd uintptr) {
			set = windows.WSAIoctl(windows.Handle(fd), windows.SIO_UDP_CONNRESET, &on[0], uint32(len(on)), nil, 0, &got, nil, 0)
		}); err != nil {
			return err
		}
		return set
	}()
	if err != nil {
		// Said on this computer only: the sender never sends its own lines.
		slog.WarnContext(logbuf.LocalOnly(context.Background()), "syslog: Windows won't say when nothing takes a UDP line, so HOPS can't tell if the syslog server is down",
			"component", "syslog", "error", err)
	}
}
