//go:build dev

package main

import (
	"flag"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// --status-loopback-only (the e2e server's flag) also keeps file checks on this computer (phase 3.7c c2), so an
// e2e run's Sites from a file sends nothing out.
func TestStatusLoopbackOnlyKeepsFileChecksOnThisComputer(t *testing.T) {
	apply := registerDevFlags()
	if err := flag.CommandLine.Set("status-loopback-only", "true"); err != nil {
		t.Fatal(err)
	}
	apply()
	if !discovery.FileChecksAreOnlyOnThisComputer() {
		t.Error("--status-loopback-only left file checks free to open other computers")
	}
}
