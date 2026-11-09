//go:build windows

package settings

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// DefaultFolder is the HOPS actions folder used until one is chosen:
// "HOPS actions" in the user's real Documents folder, found through
// SHGetKnownFolderPath(FOLDERID_Documents), so a Documents folder moved to
// OneDrive or another drive is followed.
func DefaultFolder() (string, error) {
	docs, err := windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", fmt.Errorf("finding your Documents folder: %w", err)
	}
	return filepath.Join(docs, "HOPS actions"), nil
}
