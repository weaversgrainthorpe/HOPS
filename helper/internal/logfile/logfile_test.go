package logfile

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCappedLogRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "helper.log")
	l, err := Open(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	line := []byte(strings.Repeat("a", 39) + "\n") // 40 bytes
	for i := 0; i < 2; i++ {
		l.Write(line)
	}
	if b, _ := os.ReadFile(path); len(b) != 80 {
		t.Fatalf("log %d bytes, want 80", len(b))
	}
	l.Write([]byte(strings.Repeat("b", 39) + "\n")) // would pass 100: rotate first
	if b, _ := os.ReadFile(path + ".1"); len(b) != 80 {
		t.Errorf("helper.log.1 has %d bytes, want the old 80", len(b))
	}
	if b, _ := os.ReadFile(path); !bytes.HasPrefix(b, []byte("bbb")) || len(b) != 40 {
		t.Errorf("helper.log after rotation %q", b)
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // Windows files have no Unix permissions
		t.Errorf("mode %v", st.Mode())
	}
	l.Close()

	// Reopening a log already over the cap starts a fresh one.
	os.WriteFile(path, bytes.Repeat([]byte("c"), 150), 0o600)
	l, err = Open(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	l.Write([]byte("new\n"))
	l.Close()
	if b, _ := os.ReadFile(path); string(b) != "new\n" {
		t.Errorf("after reopening an over-cap log: %q", b)
	}
	if b, _ := os.ReadFile(path + ".1"); len(b) != 150 {
		t.Errorf("the over-cap log wasn't kept as .1: %d bytes", len(b))
	}
}

// Tee writes to the log, then to a second writer whose failure (a Windows
// GUI program has no stderr) doesn't stop the log.
func TestTeeSurvivesABrokenSecondWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper.log")
	l, _ := Open(path, 1<<20)
	defer l.Close()
	w := Tee(l, brokenWriter{})
	if n, err := w.Write([]byte("hello\n")); n != 6 || err != nil {
		t.Errorf("Write = %d, %v", n, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "hello\n" {
		t.Errorf("log %q", b)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write(p []byte) (int, error) { return 0, os.ErrInvalid }

// N-M1: a rotation that fails keeps logging (past the cap), says so once,
// and is tried again at the next cap crossing.
func TestFailedRotationKeepsLogging(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "helper.log")
	os.MkdirAll(filepath.Join(path+".1", "blocker"), 0o700) // rename onto it fails
	l, err := Open(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	line := []byte(strings.Repeat("a", 39) + "\n")
	for i := 0; i < 4; i++ {
		if _, err := l.Write(line); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	b, _ := os.ReadFile(path)
	if n := strings.Count(string(b), "couldn't start a new helper.log"); n != 1 {
		t.Errorf("rotation-failure notes: %d, want 1:\n%s", n, b)
	}
	if strings.Count(string(b), strings.Repeat("a", 39)) != 4 {
		t.Errorf("lines were lost:\n%s", b)
	}
	os.RemoveAll(path + ".1")
	for i := 0; i < 4; i++ {
		l.Write(line)
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Errorf("not rotated once it could be: %v", err)
	}
}

// N-M2: AppendLine (used before the lock is held) never rotates, so a
// second copy can't move the running helper's log aside.
func TestAppendLineNeverRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper.log")
	os.WriteFile(path, bytes.Repeat([]byte("c"), 150), 0o600)
	if err := AppendLine(path, "The HOPS helper is already running"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if len(b) <= 150 || !strings.HasSuffix(string(b), "The HOPS helper is already running\n") {
		t.Errorf("log %q", b[140:])
	}
	if _, err := os.Stat(path + ".1"); err == nil {
		t.Error("AppendLine rotated the log")
	}
}
