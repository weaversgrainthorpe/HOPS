package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/net/dns/dnsmessage"
)

// The tests never ask the LAN anything (controller decision 5, Task R3.7b): a scan in a test gets
// no-network stand-ins for every question a scan sends onto the network around this computer: mDNS
// and SSDP multicast, the SNMP sweep (UDP 161), the reverse-name (PTR) questions, the zone
// transfer (AXFR) to the name server in resolv.conf and the check of the real router. Under them,
// the packet senders themselves refuse: a test that reaches one has a scan that would have
// sent onto the LAN, and TestMain fails the run for it (lanSendsRefused). A test that wants a
// source's answers swaps that source's seam for the test, and puts it back.
// Test-only: nothing here is in HOPS itself.

// errLANInTest is a LAN send a test reached.
var errLANInTest = errors.New("a test tried to send onto the LAN (refused)")

// errNoPTRInTest is the stand-in name server's answer: no name for that address (a real answer).
var errNoPTRInTest = &net.DNSError{Err: "no name for that address (tests ask no name server)", IsNotFound: true}

var lanRefused struct {
	sync.Mutex
	sends []string
}

// refuseLAN records a LAN send a test reached, and refuses it.
func refuseLAN(what string) error {
	lanRefused.Lock()
	defer lanRefused.Unlock()
	lanRefused.sends = append(lanRefused.sends, what)
	return fmt.Errorf("%s: %w", what, errLANInTest)
}

// lanSendsRefused is every LAN send a test reached so far.
func lanSendsRefused() []string {
	lanRefused.Lock()
	defer lanRefused.Unlock()
	return append([]string(nil), lanRefused.sends...)
}

// keepOffTheLAN installs the stand-ins (TestMain).
func keepOffTheLAN() {
	// The packet senders refuse: nothing in a test reaches them unless it sets its own fake.
	sendMDNS = func(_ *net.UDPConn, dst *net.UDPAddr, name string, _ dnsmessage.Type) error {
		return refuseLAN("mDNS question " + name + " to " + dst.String())
	}
	sendSSDPSearch = func(_ *net.UDPConn, dst *net.UDPAddr, st string) error {
		return refuseLAN("SSDP search " + st + " to " + dst.String())
	}
	dialUDP = func(_ string, _ *net.UDPAddr, to *net.UDPAddr) (*net.UDPConn, error) {
		return nil, refuseLAN("SNMP question to " + to.String())
	}

	// The sources a scan asks, as no-network stand-ins.
	off := errors.New("LAN multicast is off in tests")
	browseMDNS = func(context.Context, hostAllowlist) ([]mdnsInstance, error) { return nil, off }
	browseSSDP = func(context.Context, hostAllowlist) ([]ssdpDevice, error) { return nil, off }
	snmpSweep = func(context.Context, []string) ([]snmpResult, error) { return nil, nil } // nothing answers SNMP
	lookupAddr = func(context.Context, string) ([]string, error) { return nil, errNoPTRInTest }
	reverseLookup = func(context.Context, string) ([]string, error) { return nil, errNoPTRInTest }
	// No name server settings: no zone transfer is tried.
	resolvConfPath = filepath.Join(os.TempDir(), "hops-tests-have-no-resolv.conf", "absent")
	// Nor do they check the real router: a scan in a test finds no gateway
	// unless the test gives it one (Task 116).
	findGateway = func() (string, error) { return "", errNoDefaultRoute }
	dockerBridged = func() bool { return false }
}
