//go:build windows

package install

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// Target is where the helper installs itself:
// %LOCALAPPDATA%\Programs\HOPS helper\hops-helper.exe.
func Target() (string, error) {
	lad, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", fmt.Errorf("finding your local app data folder: %w", err)
	}
	return windowsTarget(lad), nil
}
