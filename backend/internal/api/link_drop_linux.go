package api

import (
	"time"

	"golang.org/x/sys/unix"
)

// setDropAfter: TCP_USER_TIMEOUT, in milliseconds.
func setDropAfter(fd uintptr, d time.Duration) error {
	return unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, int(d/time.Millisecond)) // #nosec G115 -- fd from the system; 10 s fits
}
