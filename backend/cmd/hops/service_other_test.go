//go:build !windows

package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On a Mac HOPS writes its log in a file that nothing else keeps small: one that got long is emptied when HOPS starts.
func TestKeepLogSmall(t *testing.T) {
	was := slog.Default()
	t.Cleanup(func() { slog.SetDefault(was) })
	long := strings.Repeat("x", serviceLogMax+1)
	for _, c := range []struct {
		name, has string
		its       bool // what HOPS writes on goes into that file
		emptied   bool
	}{
		{"a long one", long, true, true},
		{"one that is still short", long[1:], true, false},
		{"HOPS started in a window", long, false, false},
	} {
		file := filepath.Join(t.TempDir(), "hops.log")
		if err := os.WriteFile(file, []byte(c.has), 0o600); err != nil {
			t.Fatal(err)
		}
		open := file
		if !c.its {
			open = filepath.Join(t.TempDir(), "window")
		}
		errors, err := os.OpenFile(open, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // as launchd opens it
		if err != nil {
			t.Fatal(err)
		}
		slog.SetDefault(slog.New(slog.NewTextHandler(errors, nil)))
		keepLogSmall(errors, file)
		if _, err := errors.WriteString("what comes next\n"); err != nil {
			t.Fatal(err)
		}
		_ = errors.Close()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !c.emptied {
			if !strings.HasPrefix(string(b), c.has) {
				t.Errorf("%s: it was emptied", c.name)
			}
			continue
		}
		if text := string(b); len(text) > 1000 || !strings.Contains(text, "was over 5 MB, so HOPS emptied it") || !strings.HasSuffix(text, "what comes next\n") {
			t.Errorf("%s: it is %d long: %.300q", c.name, len(text), text)
		}
	}
	keepLogSmall(os.Stderr, "")                                 // Linux, whose systemd has the log
	keepLogSmall(os.Stderr, filepath.Join(t.TempDir(), "none")) // a Mac where HOPS wasn't installed
}
