package instance

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSecondInstanceRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "helper.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(path); !errors.Is(err, ErrRunning) {
		t.Fatalf("second Acquire = %v, want ErrRunning", err)
	}
	if ErrRunning.Error() != "The HOPS helper is already running" {
		t.Errorf("message %q", ErrRunning.Error())
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	again, err := Acquire(path)
	if err != nil {
		t.Fatalf("Acquire after Release = %v", err)
	}
	again.Release()
}
