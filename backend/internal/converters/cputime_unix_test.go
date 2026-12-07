//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package converters

import (
	"syscall"
	"time"
)

// cpuTime is the CPU time this test process has used (user and system), for growthCheck: unlike the wall clock it
// doesn't grow while other packages' test binaries take the CPUs (review 3.6c list r16, R16-5).
func cpuTime() time.Duration {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		panic("getrusage: " + err.Error())
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

const cpuTimeKind = "CPU time"
