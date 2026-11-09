package instance

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunInfoRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "helper.run")
	if _, err := ReadInfo(path); !os.IsNotExist(err) {
		t.Fatalf("ReadInfo of nothing = %v, want not-exist", err)
	}
	in := Info{PID: 4242, Port: 47822, Version: "3.2.0"}
	if err := WriteInfo(path, in); err != nil {
		t.Fatal(err)
	}
	got, err := ReadInfo(path)
	if err != nil || got != in {
		t.Fatalf("ReadInfo = %+v, %v; want %+v", got, err, in)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadInfo(path); err == nil {
		t.Error("a damaged run file read as fine")
	}
}

func TestHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper.lock")
	if held, err := Held(path); err != nil || held {
		t.Fatalf("Held with no holder = %v, %v", held, err)
	}
	l, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if held, err := Held(path); err != nil || !held {
		t.Fatalf("Held while held = %v, %v", held, err)
	}
	l.Release()
	if held, err := Held(path); err != nil || held {
		t.Fatalf("Held after release = %v, %v", held, err)
	}
}
