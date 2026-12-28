package selfinstall

import "errors"

// macUnitText is what the service file of the installed HOPS says on a Mac. OS answers ErrNotCovered there, so nobody gets as far as this.
func macUnitText(Layout, UnitOptions) (string, error) {
	return "", &problem{"this HOPS isn't built with the part that writes its service on a Mac", errors.ErrUnsupported}
}
