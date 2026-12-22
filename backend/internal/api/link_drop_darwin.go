package api

import (
	"time"

	"golang.org/x/sys/unix"
)

// setDropAfter: TCP_RXT_CONNDROPTIME, in seconds (macOS's limit on retransmitting before the connection is dropped).
func setDropAfter(fd uintptr, d time.Duration) error {
	return unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_RXT_CONNDROPTIME, int(d/time.Second)) // #nosec G115 -- fd from the system; 10 s fits
}
