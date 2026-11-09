//go:build !windows

package install

import (
	"fmt"
	"os"
	"path/filepath"
)

// Target is where the helper installs itself: ~/.local/bin/hops-helper.
func Target() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding your home folder: %w", err)
	}
	return filepath.Join(home, ".local", "bin", "hops-helper"), nil
}
