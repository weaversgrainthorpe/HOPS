package selfinstall

import "runtime"

// System is the kind of computer that HOPS is installed on.
type System int

// The systems. Linux is the empty value, so a Layout that doesn't say is Linux's.
const (
	Linux System = iota
	Mac
	Windows
)

// ThisSystem is the kind of this computer.
func ThisSystem() System {
	switch runtime.GOOS {
	case "darwin":
		return Mac
	case "windows":
		return Windows
	}
	return Linux
}
