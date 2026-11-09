//go:build !windows

package install

import "os"

const elevatedText = "The HOPS helper installs for your own account, so it isn't run as root (sudo). Run it again as yourself, without sudo."

// elevated: running as root.
func elevated() bool { return os.Geteuid() == 0 }
