package discovery

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The tests never send anything onto the LAN (lan_off_test.go): a scan in a test gets no-network
// stand-ins, and a run in which any test reached a real LAN sender fails, naming each send.
// Nor do they open the internet: a file check in a test opens nothing outside this computer
// (internet_off_test.go).
func TestMain(m *testing.M) {
	keepOffTheLAN()
	keepFileChecksOnThisComputer()
	code := m.Run()
	if sends := lanSendsRefused(); len(sends) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: %d LAN sends reached in tests (each refused):\n  %s\n", len(sends), strings.Join(sends, "\n  "))
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}
