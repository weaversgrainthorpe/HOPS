package api

import (
	"time"

	"golang.org/x/sys/windows"
)

// setDropAfter: TCP_MAXRT, in seconds (Windows's limit on retransmitting before the connection is dropped).
func setDropAfter(fd uintptr, d time.Duration) error {
	return windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_TCP, windows.TCP_MAXRT, int(d/time.Second))
}
