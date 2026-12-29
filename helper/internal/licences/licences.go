// Package licences holds the licence texts every copy of the HOPS helper carries: the software it is built
// from, and the whole licence of each. scripts/build-licences.sh writes licences.txt.
package licences

import _ "embed"

//go:embed licences.txt
var texts string

// Text is all of it, headed with the version of the HOPS helper that shows it.
func Text(version string) string {
	return "HOPS helper " + version + ": licences\n" + texts
}
