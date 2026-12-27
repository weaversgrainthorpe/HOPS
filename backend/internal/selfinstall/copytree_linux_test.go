package selfinstall

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The disk fills up partway: the part copy goes, and the caller can tell why.
func TestCopyTree_DiskFull(t *testing.T) {
	seams(t)
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	create := do.Create
	do.Create = func(file string) (*os.File, error) {
		if filepath.Base(file) == "one.png" {
			return os.OpenFile("/dev/full", os.O_WRONLY, 0)
		}
		return create(file)
	}
	_, err := CopyTree(t.Context(), src, dst, nil)
	names(t, err, `"`+filepath.Join(src, "icons", "deep", "er", "one.png")+`"`, "the disk is full", `"`+dst+".new"+`"`)
	if !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("%v, want ENOSPC", err)
	}
	absent(t, dst, dst+".new")
}
