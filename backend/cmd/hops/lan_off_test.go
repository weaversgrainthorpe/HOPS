package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	_ "unsafe" // go:linkname: the discovery engine's LAN senders, reached from these tests only

	"golang.org/x/net/dns/dnsmessage"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The tests never ask the LAN anything (controller decision 5, Task R3.7b): the same stand-ins as the api
// package's tests (internal/api/lan_off_test.go), for any scan HOPS started here would run. A scan runs the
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

// errLANInTest is a LAN send a test scan asked for (refused).
var errLANInTest = errors.New("tests send nothing onto the LAN (refused)")

var lanRefused struct {
	sync.Mutex
	sends []string
}

func refuseLAN(what string) error {
	lanRefused.Lock()
	defer lanRefused.Unlock()
	lanRefused.sends = append(lanRefused.sends, what)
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
}

// No test here starts a scan, so a run in which any LAN question was asked fails, naming each.
func TestMain(m *testing.M) {
	keepOffTheLAN()
	code := m.Run()
	if sends := lanSendsRefused(); len(sends) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: %d LAN questions asked in tests (each refused):\n  %v\n", len(sends), sends)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}
