package selfinstall

import (
	"net"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// OS is this Mac, with everything in l's places. note gets what a tool of the system's that did its work said besides, for the log: it
// may be a warning.
func OS(l Layout, note func(string)) (Sys, error) { return newMacSys(l, hopsfind.Default(), note), nil }

// OwnAddress is this computer's address on its network, for the line that opens HOPS from another computer. "" when that can't be
// told, and then the screen says to fill it in.
func OwnAddress() string { return macOwnAddress(net.Dial) }
