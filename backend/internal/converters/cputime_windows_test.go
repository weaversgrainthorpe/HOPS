//go:build windows

package converters

import (
	"syscall"
	"time"
)

// cpuTime is the CPU time this test process has used (user and kernel), for growthCheck: unlike the wall clock it
// doesn't grow while other packages' test binaries take the CPUs (review 3.6c list r16, R16-5).
func cpuTime() time.Duration {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		panic("GetCurrentProcess: " + err.Error())
	}
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		panic("GetProcessTimes: " + err.Error())
	}
	ticks := func(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) } // 100 ns each
	return time.Duration((ticks(kernel) + ticks(user)) * 100)
}

const cpuTimeKind = "CPU time"
