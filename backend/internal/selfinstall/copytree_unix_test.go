//go:build !windows

package selfinstall

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

// Names a person or another program can give a file: a new line, a quote mark, a code for the terminal, a backslash, and
// (on Linux, where a name is any bytes) one that isn't text at all.
func TestCopyTree_OddNames(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	odd := []string{"new\nline", `quo"te`, "\x1b[31mred", `back\slash`, " ", "-rf", "..."}
	if runtime.GOOS == "linux" {
		odd = append(odd, "caf\xe9", "caf\xe9 folder/in\xffside")
	}
	for _, n := range odd {
		put(t, src, n, n, 0o600, longAgo)
	}
	got, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	if got.Files != len(odd) {
		t.Errorf("Files = %d, want %d", got.Files, len(odd))
	}
	sameTree(t, "the copy", snapshot(t, dst), snapshot(t, src), true)
}

// A hidden character in a name never reaches the terminal as it is.
func TestCopyTree_OddNameInAnError(t *testing.T) {
	dir := tempDir(t)
	src := filepath.Join(dir, "data")
	put(t, src, "hops.db", "x", 0o600, longAgo)
	must(t, os.Symlink("/", filepath.Join(src, "a\x1b[31m")))
	_, err := Measure(src)
	names(t, err, `a\x1b[31m`)
}

// A socket, a pipe or a device can't be copied, and isn't passed over: the error names it.
func TestCopyTree_NotAFile(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	pipe := filepath.Join(src, "icons", "pipe")
	must(t, syscall.Mkfifo(pipe, 0o600))
	_, err := CopyTree(t.Context(), src, dst, nil)
	names(t, err, `"`+pipe+`"`)
	_, err = Measure(src)
	names(t, err, `"`+pipe+`"`)
	must(t, os.Remove(pipe))

	t.Chdir(src) // a socket's full name may be too long to make
	l, err := net.Listen("unix", "socket")
	must(t, err)
	defer func() { _ = l.Close() }()
	_, err = CopyTree(t.Context(), src, dst, nil)
	names(t, err, `"`+filepath.Join(src, "socket")+`"`)
	absent(t, dst, dst+".new")
}

// A folder this account may not look into is an error that names it, never an empty one.
func TestMeasure_CantLook(t *testing.T) {
	src := filepath.Join(tempDir(t), "data")
	dataFolder(t, src, "a")
	locked := filepath.Join(src, "icons")
	must(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	_, err := Measure(src)
	if os.Geteuid() == 0 {
		must(t, err) // nothing is closed to root
		return
	}
	names(t, err, `"`+locked+`"`, "this computer doesn't allow it")
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a locked folder: %v, want fs.ErrPermission", err)
	}
}

// Something swapped for a pipe between being looked at and being opened: an error, and never a wait for a writer that
// doesn't come.
func TestCopyTree_SwappedForAPipe(t *testing.T) {
	for _, what := range []string{"hops.db", "icons"} {
		for _, c := range []struct {
			when string
			nth  int // the time it is looked at: first to copy, then to compare
			run  func(src, dst string) error
		}{
			{"copying", 1, func(src, dst string) error { _, err := CopyTree(t.Context(), src, dst, nil); return err }},
			{"comparing", 2, func(src, dst string) error { _, err := CopyTree(t.Context(), src, dst, nil); return err }},
			{"measuring", 1, func(src, _ string) error { _, err := Measure(src); return err }},
		} {
			if c.when == "measuring" && what == "hops.db" {
				continue // Measure opens no file
			}
			t.Run(c.when+" "+what, func(t *testing.T) {
				quick(t)
				dir := tempDir(t)
				src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
				dataFolder(t, src, "a")
				seen := 0
				do.Looked = func(p string) {
					if p != filepath.Join(src, what) {
						return
					}
					if seen++; seen == c.nth {
						must(t, os.Rename(p, filepath.Join(dir, "was")))
						must(t, syscall.Mkfifo(p, 0o600))
					}
				}
				done := make(chan error, 1)
				go func() { done <- c.run(src, dst) }()
				select {
				case err := <-done:
					names(t, err, `"`+filepath.Join(src, what)+`"`, "changed while it was being")
				case <-time.After(10 * time.Second):
					t.Fatal("it waits for ever")
				}
				absent(t, dst, dst+".new")
			})
		}
	}
}

// A lost+found that can't be looked into is mentioned: nobody knows that it is empty.
func TestMeasure_LostAndFoundClosed(t *testing.T) {
	src := filepath.Join(tempDir(t), "data")
	dataFolder(t, src, "a")
	lost := filepath.Join(src, "lost+found")
	must(t, os.Mkdir(lost, 0))
	got, err := Measure(src)
	must(t, err)
	want := []string{lost}
	if os.Geteuid() == 0 {
		want = nil // nothing is closed to root
	}
	if !slices.Equal(got.LeftOut, want) {
		t.Errorf("LeftOut = %q, want %q", got.LeftOut, want)
	}
}
