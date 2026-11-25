package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
)

// The leftover sweep reads its folder by name, so a data folder named with [, * or ? still works,
// and a folder it can't read is a notice, never a silent nothing (R2).
func TestSweepIconLeftovers(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data [1]*?")
	icons := filepath.Join(data, "icons")
	if err := os.MkdirAll(icons, 0o700); err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(icons, "a.png.deleting")
	keep := filepath.Join(icons, "b.png")
	for _, f := range []string{left, keep} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := &Router{config: &config.Config{DataDir: data}}
	r.sweepIconLeftovers()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Error("the leftover wasn't removed from a folder whose name has [ * ?")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("removed a file that isn't a leftover")
	}
	if _, ok := r.iconLeftoverNotice(); ok {
		t.Error("a notice after a clean sweep")
	}

	// No icons folder yet: nothing to say.
	r2 := &Router{config: &config.Config{DataDir: t.TempDir()}}
	r2.sweepIconLeftovers()
	if _, ok := r2.iconLeftoverNotice(); ok {
		t.Error("a notice with no icons folder")
	}

	// A folder it can't read (a file where the folder should be): said in a notice.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "icons"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r3 := &Router{config: &config.Config{DataDir: bad}}
	r3.sweepIconLeftovers()
	n, ok := r3.iconLeftoverNotice()
	if !ok || !strings.Contains(n.Text, "couldn't look in") {
		t.Errorf("an unreadable icons folder: notice %v %q, want it said", ok, n.Text)
	}
}
