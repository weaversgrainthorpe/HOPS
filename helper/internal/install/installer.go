// Package install sets the HOPS helper up on a target computer.
//
// The service install (a start-at-boot service running as the installing
// account, paired with HOPS) is built in a later step; until then Install
// and Uninstall say so. The example script (example.go) is kept for it.
package install

import "errors"

// ErrNotBuilt: the service install isn't in this build yet.
var ErrNotBuilt = errors.New("installing the HOPS helper as a service isn't built yet")

// Messages the person sees after an uninstall.
const (
	// UninstalledText is followed by the folder's path.
	UninstalledText = "The HOPS helper is uninstalled. Your HOPS actions folder was kept: "
	// UninstallFailedText is followed by what went wrong.
	UninstallFailedText = "The HOPS helper couldn't be fully uninstalled: "
)

// Installer installs the helper. ConfigDir is the helper's own folder.
type Installer struct {
	ConfigDir string
}

// Result says what an install did.
type Result struct {
	Folder  string // the HOPS actions folder
	Example string // the example script, when this install put one there
	// Warning: something the person must be told although the install
	// worked (the example script couldn't be written).
	Warning string
}

// Install is not built yet.
func Install(args []string) error { return ErrNotBuilt }

// Uninstall is not built yet.
func Uninstall(args []string) error { return ErrNotBuilt }
