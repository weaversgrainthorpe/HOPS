package instance

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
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

// A helper started again at once waits for the one being stopped to go (Windows ends a task's program a moment after
// it says so), and still refuses a second copy beside one that stays.
func TestAcquireWithinWaitsForTheOldOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper.lock")
	old, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireWithin(path, 50*time.Millisecond); !errors.Is(err, ErrRunning) {
		t.Fatalf("beside one that stays: %v, want ErrRunning", err)
	}
	gone := time.AfterFunc(300*time.Millisecond, func() { old.Release() })
	defer gone.Stop()
	next, err := AcquireWithin(path, 30*time.Second)
	if err != nil {
		t.Fatalf("once the old one goes: %v", err)
	}
	next.Release()
}
