package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	_ "unsafe" // go:linkname: the discovery engine's LAN senders, reached from these tests only

	"golang.org/x/net/dns/dnsmessage"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The tests never ask the LAN anything (controller decision 5, Task R3.7b). A scan these tests start runs the
// discovery engine, whose LAN senders are package variables there (its own tests swap them the same way,
// discovery/lan_off_test.go). They are reached here by name (go:linkname), so nothing is added to HOPS for
// it: each refuses, so a test scan's mDNS and SSDP multicast, SNMP sweep (UDP 161), reverse-name questions,
// zone transfer and check of the real router never leave this computer. The scan says each refusal as it
// says any failed source (never silent). Test-only.

//go:linkname lanSendMDNS github.com/weaversgrainthorpe/HOPS/internal/discovery.sendMDNS
var lanSendMDNS func(*net.UDPConn, *net.UDPAddr, string, dnsmessage.Type) error

//go:linkname lanSendSSDPSearch github.com/weaversgrainthorpe/HOPS/internal/discovery.sendSSDPSearch
var lanSendSSDPSearch func(*net.UDPConn, *net.UDPAddr, string) error

//go:linkname lanDialSNMP github.com/weaversgrainthorpe/HOPS/internal/discovery.dialUDP
var lanDialSNMP func(string, *net.UDPAddr, *net.UDPAddr) (*net.UDPConn, error)

//go:linkname lanLookupAddr github.com/weaversgrainthorpe/HOPS/internal/discovery.lookupAddr
var lanLookupAddr func(context.Context, string) ([]string, error)

//go:linkname lanReverseLookup github.com/weaversgrainthorpe/HOPS/internal/discovery.reverseLookup
var lanReverseLookup func(context.Context, string) ([]string, error)

//go:linkname lanResolvConfPath github.com/weaversgrainthorpe/HOPS/internal/discovery.resolvConfPath
var lanResolvConfPath string

//go:linkname lanFindGateway github.com/weaversgrainthorpe/HOPS/internal/discovery.findGateway
var lanFindGateway func() (string, error)

// Nor do they open the internet (phase 3.7c, c1): a file check opens internet sites, so a file check these
// tests start never opens an internet address outside this computer: it is one HOPS never opens, here
// (discovery's own tests do the same, discovery/internet_off_test.go).
//
//go:linkname fileZoneOf github.com/weaversgrainthorpe/HOPS/internal/discovery.fileZoneOf
var fileZoneOf func(netip.Addr, discovery.FileZone) discovery.FileZone

// A file check's zones never depend on the machine the tests run on: HOPS's computer has only its loopback
// addresses (discovery's own tests do the same).
//
//go:linkname ownNetworksOf github.com/weaversgrainthorpe/HOPS/internal/discovery.ownNetworksOf
var ownNetworksOf func() ([]net.Addr, error)

func testsOwnNetworks() ([]net.Addr, error) {
	return []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
		&net.IPNet{IP: net.ParseIP("::1"), Mask: net.CIDRMask(128, 128)}}, nil
}

// testsOpenNoInternet is HOPS's rule, but an internet address outside this computer is never opened, and this
// computer's own addresses (which a file check never opens: phase 3.7c d6) stand for home sites, so the tests'
// servers can listen there (discovery's own tests do the same).
func testsOpenNoInternet(a netip.Addr, rule discovery.FileZone) discovery.FileZone {
	switch {
	case rule == discovery.FileZoneInternet && !a.IsLoopback():
		return discovery.FileZoneNever
	case rule == discovery.FileZoneNever && a.IsLoopback():
		return discovery.FileZoneHome
	}
	return rule
}

// errLANInTest is a LAN send a test scan asked for (refused).
var errLANInTest = errors.New("tests send nothing onto the LAN (refused)")

var lanRefused struct {
	sync.Mutex
	sends []string
}

// lanAsked has a value after each refused send, for a test waiting on a scan's questions.
var lanAsked = make(chan struct{}, 1)

func refuseLAN(what string) error {
	lanRefused.Lock()
	defer lanRefused.Unlock()
	lanRefused.sends = append(lanRefused.sends, what)
	select {
	case lanAsked <- struct{}{}:
	default:
	}
	return fmt.Errorf("%s: %w", what, errLANInTest)
}

// lanSendsRefused is every LAN send a test scan asked for so far (each refused).
func lanSendsRefused() []string {
	lanRefused.Lock()
	defer lanRefused.Unlock()
	return append([]string(nil), lanRefused.sends...)
}

// keepOffTheLAN installs the refusing stand-ins (TestMain).
func keepOffTheLAN() {
	lanSendMDNS = func(_ *net.UDPConn, dst *net.UDPAddr, name string, _ dnsmessage.Type) error {
		return refuseLAN("mDNS question " + name + " to " + dst.String())
	}
	lanSendSSDPSearch = func(_ *net.UDPConn, dst *net.UDPAddr, st string) error {
		return refuseLAN("SSDP search " + st + " to " + dst.String())
	}
	lanDialSNMP = func(_ string, _ *net.UDPAddr, to *net.UDPAddr) (*net.UDPConn, error) {
		return nil, refuseLAN("SNMP question to " + to.String())
	}
	noName := &net.DNSError{Err: "no name for that address (tests ask no name server)", IsNotFound: true}
	lanLookupAddr = func(_ context.Context, host string) ([]string, error) {
		_ = refuseLAN("name question for " + host)
		return nil, noName // a real answer (no name), so a scan's words don't change
	}
	lanReverseLookup = lanLookupAddr
	// No name server settings: no zone transfer is tried.
	lanResolvConfPath = filepath.Join(os.TempDir(), "hops-tests-have-no-resolv.conf", "absent")
	lanFindGateway = discovery.NoGateway // tests never check the real router
	fileZoneOf = testsOpenNoInternet
	ownNetworksOf = testsOwnNetworks
}

// withOwnNetworks makes HOPS's computer have the given interface addresses for the test. Tests that start a scan of
// 192.0.2.0/30 (addresses nobody has) put HOPS on that network, as a scan of an internet address is refused.
func withOwnNetworks(t *testing.T, cidrs ...string) {
	t.Helper()
	var addrs []net.Addr
	for _, c := range cidrs {
		ip, n, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, &net.IPNet{IP: ip, Mask: n.Mask})
	}
	old := ownNetworksOf
	ownNetworksOf = func() ([]net.Addr, error) { return addrs, nil }
	t.Cleanup(func() { ownNetworksOf = old })
}

// lanSendsSince is the refused sends after the first n, one per line (for a test's failure message).
func lanSendsSince(n int) string { return strings.Join(lanSendsRefused()[n:], "\n") }

func TestMain(m *testing.M) {
	keepOffTheLAN()
	// The computer's name every test HOPS has (host_check_test.go): the name httptest gives every request.
	hostNameOS = func() (string, error) { return testsComputerName, nil }
	os.Exit(m.Run())
}
