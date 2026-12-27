//go:build !windows

package hopsfind

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A unit folder that can't be read is said, never taken for one with no services.
func TestFindDataUnreadableUnitFolder(t *testing.T) {
	looked := func(units string) string {
		return strings.Join(Search{UnitDirs: []string{units}}.DataFolders().Looked, "\n")
	}

	notAFolder := filepath.Join(t.TempDir(), "units")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := looked(notAFolder); !strings.Contains(got, notAFolder+": couldn't read the folder (not a directory)") {
		t.Errorf("looked: %s", got)
	}

	if os.Geteuid() != 0 { // root can read any folder
		units := t.TempDir()
		if err := os.Chmod(units, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(units, 0o700) })
		if got := looked(units); !strings.Contains(got, units+": couldn't read the folder (permission denied)") {
			t.Errorf("looked: %s", got)
		}
	}
}
