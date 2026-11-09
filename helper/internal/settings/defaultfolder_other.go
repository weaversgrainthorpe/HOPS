//go:build !windows

package settings

import (
	"fmt"
	"os"
	"path/filepath"
)

// DefaultFolder is the HOPS actions folder used until one is chosen:
// ~/HOPS actions.
func DefaultFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding your home folder: %w", err)
	}
	return filepath.Join(home, "HOPS actions"), nil
}
