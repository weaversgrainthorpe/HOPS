//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package converters

import "time"

var cpuStart = time.Now()

// cpuTime is the wall clock where the process's CPU time can't be read: growthCheck says which it measured.
func cpuTime() time.Duration { return time.Since(cpuStart) }

const cpuTimeKind = "time (wall clock: this system's CPU time isn't read)"
