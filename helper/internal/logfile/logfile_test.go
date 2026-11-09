package logfile

import (
	"bytes"
	"os"
	"path/filepath"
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
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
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
