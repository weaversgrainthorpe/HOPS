//go:build !windows

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// G2 (b): a pipe in an old folder is never opened (opening one waits for ever, and with it the whole Settings › Backups
// page); it is listed, and Delete removes it as the clean-up would.
func TestAPipeInAnOldFolderNeverHangsTheList(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(f.dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(f.dir, "icons", "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		list []OldFile
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		l, err := f.s.OldFiles(ctx)
		done <- answer{l, err}
	}()
	var got answer
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		// The list is stuck opening the pipe: open its other end so the test can end, then fail.
		if w, err := os.OpenFile(filepath.Join(f.dir, "icons", "pipe"), os.O_WRONLY, 0); err == nil {
			_ = w.Close()
		}
		<-done
		t.Fatal("the list opened the pipe and waited on it")
	}
	if got.err != nil || len(got.list) != 1 || got.list[0].Path != "icons/pipe" || got.list[0].OwnCopy != "" {
		t.Fatalf("%+v %v", got.list, got.err)
	}
	if err := f.s.DeleteOldFile(ctx, "icons/pipe"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "icons", "pipe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pipe is still there: %v", err)
	}
}
