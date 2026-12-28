package selfinstall

import "errors"

// winUnitText is what the service file of the installed HOPS says on Windows. OS answers ErrNotCovered there, so nobody gets as far as this.
func winUnitText(Layout, UnitOptions) (string, error) {
	return "", &problem{"this HOPS isn't built with the part that writes its service on Windows", errors.ErrUnsupported}
}
