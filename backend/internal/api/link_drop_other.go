//go:build !linux && !darwin && !windows

package api

import (
	"errors"
	"time"
)

// setDropAfter: this system has no such limit HOPS knows of.
func setDropAfter(uintptr, time.Duration) error {
	return errors.New("this system has no limit HOPS can set on an unacknowledged connection")
}
