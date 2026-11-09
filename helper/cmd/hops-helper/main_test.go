//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
)

func TestVersionFlag(t *testing.T) {
	if code := run([]string{"--version"}); code != 0 {
		t.Errorf("--version exit %d", code)
	}
}

func TestDefaultFolderFlag(t *testing.T) {
	t.Setenv("HOME", "/home/jo")
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	code := run([]string{"--default-folder"})
	os.Stdout = stdout
	w.Close()
	out := make([]byte, 200)
	n, _ := r.Read(out)
	if code != 0 || string(out[:n]) != "/home/jo/HOPS actions\n" {
		t.Errorf("exit %d, printed %q", code, out[:n])
	}
}

func TestSecondStartRefused(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	lock, err := instance.Acquire(filepath.Join(cfg, "hops-helper", "helper.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	r, w, _ := os.Pipe()
	stderr := os.Stderr
	os.Stderr = w
	code := run(nil)
	os.Stderr = stderr
	w.Close()
	out := make([]byte, 200)
	n, _ := r.Read(out)
	if code != 1 || string(out[:n]) != "The HOPS helper is already running\n" {
		t.Errorf("exit %d, said %q", code, out[:n])
	}
}
