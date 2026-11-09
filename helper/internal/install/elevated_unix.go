//go:build !windows

package install

import "os"

const elevatedText = "The HOPS helper installs for your own account, so it isn't run as root (sudo). Run it again as yourself, without sudo."

// uninstallRefusesElevated: root's uninstall would act on root's own home,
// not the person's, so it is refused too.
const uninstallRefusesElevated = true

// elevated: running as root.
func elevated() bool { return os.Geteuid() == 0 }
