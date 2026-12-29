// Package licences holds the licence texts every copy of HOPS carries: THIRD_PARTY_NOTICES.md, then the whole
// licence of each piece of software HOPS is built from. scripts/build-licences.sh writes licences.txt.
package licences

import _ "embed"

//go:embed licences.txt
var texts string

// Text is all of it, headed with the version of the HOPS that shows it.
func Text(version string) string {
	return "HOPS " + version + ": licences\n" + texts
}
