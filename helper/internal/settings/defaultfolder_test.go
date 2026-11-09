//go:build !windows

package settings

import "testing"

func TestDefaultFolder(t *testing.T) {
	t.Setenv("HOME", "/home/jo")
	if f, _ := DefaultFolder(); f != "/home/jo/HOPS actions" {
		t.Errorf("default folder %q", f)
	}
}
