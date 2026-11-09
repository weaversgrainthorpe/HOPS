//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/install"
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

// A start writes helper.log in the config folder, refusals included.
func TestStartLogsToHelperLog(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	lock, err := instance.Acquire(filepath.Join(cfg, "hops-helper", "helper.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	devnull, _ := os.Open(os.DevNull)
	stderr := os.Stderr
	os.Stderr = devnull
	run(nil)
	os.Stderr = stderr
	b, err := os.ReadFile(filepath.Join(cfg, "hops-helper", "helper.log"))
	if err != nil || !strings.Contains(string(b), "The HOPS helper is already running") {
		t.Errorf("helper.log %q, %v", b, err)
	}
}

// M3: a development build (version "dev" here) never installs itself.
func TestDevBuildDoesNotInstall(t *testing.T) {
	saved := newInstaller
	defer func() { newInstaller = saved }()
	newInstaller = func(v string) (*install.Installer, error) {
		return &install.Installer{Self: "/somewhere/Downloads/hops-helper", Target: "/home/jo/.local/bin/hops-helper", Version: v}, nil
	}
	r, w, _ := os.Pipe()
	stderr := os.Stderr
	os.Stderr = w
	code := run(nil)
	os.Stderr = stderr
	w.Close()
	out := make([]byte, 400)
	n, _ := r.Read(out)
	if code != 1 || !strings.Contains(string(out[:n]), "development build") {
		t.Errorf("exit %d, said %q", code, out[:n])
	}
}

// A warning from the install (the example script couldn't be written) is
// part of the message the person sees.
func TestInstalledMessageShowsTheWarning(t *testing.T) {
	m := installedMessage(install.Result{Warning: "The example script /x/example-say-hello.sh couldn't be written: denied."})
	if !strings.HasPrefix(m, install.InstalledText) || !strings.Contains(m, "Warning: The example script /x/example-say-hello.sh couldn't be written: denied.") {
		t.Errorf("message %q", m)
	}
	if m := installedMessage(install.Result{}); m != install.InstalledText {
		t.Errorf("no warning: %q", m)
	}
}
