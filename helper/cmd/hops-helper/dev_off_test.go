//go:build !dev && !windows

package main

import "testing"

// Release builds must not know the test flags.
func TestReleaseHasNoTestFlags(t *testing.T) {
	for _, f := range []string{"--test-hops=http://hops.example.invalid", "--test-code=K7Q", "--test-folder=/tmp", "--test-time-scale=60"} {
		if code := run([]string{"run", f}); code != 2 {
			t.Errorf("run %s: exit %d, want 2 (unknown flag)", f, code)
		}
	}
}
