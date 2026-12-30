//go:build !windows

package store

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// R16-5: unpacking makes its file itself. A file or a link that is there by then is refused, and is neither written nor given an owner.
func TestGunzipOwnedRefusesWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	zw.Write([]byte("new"))
	zw.Close()
	src, victim := filepath.Join(dir, "a.gz"), filepath.Join(dir, "victim")
	os.WriteFile(src, packed.Bytes(), 0o600)
	os.WriteFile(victim, []byte("theirs"), 0o600)
	link, dangling := filepath.Join(dir, "link"), filepath.Join(dir, "dangling")
	if err := errors.Join(os.Symlink(victim, link), os.Symlink(filepath.Join(dir, "none"), dangling)); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{victim, link, dangling} {
		err := gunzipOwned(src, dst, 0, func(*os.File) error { t.Errorf("%s was given an owner", dst); return nil })
		if !errors.Is(err, fs.ErrExist) {
			t.Errorf("%s: %v, want it refused as there already", dst, err)
		}
	}
	if raw, _ := os.ReadFile(victim); string(raw) != "theirs" {
		t.Errorf("the file there holds %q now", raw)
	}
	if _, err := os.Lstat(filepath.Join(dir, "none")); err == nil {
		t.Error("it made a file through the link")
	}
}
