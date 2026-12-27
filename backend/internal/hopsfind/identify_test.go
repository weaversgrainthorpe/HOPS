package hopsfind

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// builtProgram builds a tiny program whose Go package is pkg inside the module mod, as the file named name, and gives
// the file's path.
func builtProgram(t *testing.T, mod, pkg, name string) string {
	t.Helper()
	src := t.TempDir()
	dir := filepath.Join(src, filepath.FromSlash(pkg))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{
		filepath.Join(src, "go.mod"):  "module " + mod + "\n\ngo 1.27\n",
		filepath.Join(dir, "main.go"): "package main\n\nfunc main() {}\n",
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), name)
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, "./"+pkg) // #nosec G204 -- the test's own words
	build.Dir = src
	build.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=", "GOPROXY=off", "CGO_ENABLED=0")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	return out
}

// A program is HOPS by what it was built from, whatever its file is called; and a file that can't be read is an
// error, never "not HOPS".
func TestIsHOPS(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o700); err != nil { // #nosec G306 -- a program
			t.Fatal(err)
		}
		return p
	}
	hops := builtProgram(t, "github.com/weaversgrainthorpe/HOPS", "cmd/hops", "x")
	for what, c := range map[string]struct {
		program string
		want    bool
	}{
		"HOPS under another name":     {hops, true},
		"another program called hops": {builtProgram(t, "example.com/other", "cmd/hops", "hops"), false},
		"the helper":                  {builtProgram(t, "github.com/weaversgrainthorpe/HOPS/helper", "cmd/hops-helper", "hops"), false},
		"a missing file":              {filepath.Join(dir, "missing", "hops"), false},
		"a script":                    {write("hops", "#!/bin/sh\nexec /opt/hops/hops\n"), false},
		"an empty file":               {write("empty", ""), false},
		"a folder":                    {dir, false},
	} {
		if got, err := IsHOPS(c.program); got != c.want || err != nil {
			t.Errorf("%s: %v, %v; want %v and no error", what, got, err, c.want)
		}
	}

	if got, err := (Search{}).identify(hops); !got || err != nil {
		t.Errorf("a search looks inside the file unless a test says otherwise: %v, %v", got, err)
	}

	// A link that leads round to itself can't be read, by root either.
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	unreadable := []string{loop}
	if os.Geteuid() > 0 { // root can read any file
		if err := os.Chmod(hops, 0o100); err != nil {
			t.Fatal(err)
		}
		unreadable = append(unreadable, hops)
	}
	for _, p := range unreadable {
		if got, err := IsHOPS(p); got || err == nil {
			t.Errorf("%s can't be read: %v, %v; want false and an error", p, got, err)
		}
	}
}
