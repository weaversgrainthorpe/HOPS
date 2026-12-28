//go:build !windows

package main

import (
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// In a window nothing changes: the signals stop HOPS, and there is no service to tell anything.
func TestInAWindowTheSignalsStopHOPS(t *testing.T) {
	serviceListens() // no service: nothing happens
	stop := stopRequests()
	t.Cleanup(func() { signal.Reset(os.Interrupt, syscall.SIGTERM) })
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case sig := <-stop:
		if sig != syscall.SIGTERM {
			t.Errorf("got %v", sig)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("SIGTERM didn't reach HOPS")
	}
}
