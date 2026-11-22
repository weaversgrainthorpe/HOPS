//go:build !dev

package main

import (
	"flag"
	"testing"
)

// Release builds must not register the dev flags (an unknown flag is an error).
func TestReleaseBuildHasNoFrontendFlag(t *testing.T) {
	registerDevFlags()()
	for _, name := range []string{"frontend", "helper-bundle", "no-lan-multicast", "status-loopback-only", "test-held-scans", "test-helper-code-file"} {
		if flag.Lookup(name) != nil {
			t.Fatalf("release build registers --%s", name)
		}
	}
}
