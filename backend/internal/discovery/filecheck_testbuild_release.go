//go:build !dev

package discovery

import "net/netip"

// testBuildRefuses: HOPS refuses no address for being off this computer (a dev
// test build's switch, filecheck_testbuild_dev.go).
func testBuildRefuses(string) bool { return false }

// testBuildAnswer: HOPS answers no name itself (filecheck_testbuild_dev.go).
func testBuildAnswer(string) ([]netip.Addr, bool) { return nil, false }
