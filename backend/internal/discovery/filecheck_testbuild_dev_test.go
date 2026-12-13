//go:build dev

package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c c2 (dev build only, tenet 2): with --status-loopback-only (the e2e server's flag) a file check looks
// up and opens nothing but this computer, and says so for every other address, so an e2e run sends nothing out.

// withOnlyThisComputer switches the test build's rule on for one test.
func withOnlyThisComputer(t *testing.T) {
	t.Helper()
	FileChecksOnlyOnThisComputer()
	t.Cleanup(func() { fileOnlyThisComputer.Store(false) })
}

// zonesAsked records every address the check worked out a zone for (every one it could dial is zoned first).
func zonesAsked(t *testing.T) func() []netip.Addr {
	t.Helper()
	var mu sync.Mutex
	var asked []netip.Addr
	old := fileZoneOf
	fileZoneOf = func(a netip.Addr, rule FileZone) FileZone {
		mu.Lock()
		asked = append(asked, a)
		mu.Unlock()
		return old(a, rule)
	}
	t.Cleanup(func() { fileZoneOf = old })
	return func() []netip.Addr {
		mu.Lock()
		defer mu.Unlock()
		return append([]netip.Addr(nil), asked...)
	}
}

func TestFileCheckTestBuildOpensOnlyThisComputer(t *testing.T) {
	withOnlyThisComputer(t)
	asked := zonesAsked(t)
	dns := withFakeFileDNS(t, map[string][]string{"public.example.com": {"127.0.0.1"}, "nas.lan": {"127.0.0.1"}})
	page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Here</title>") }))
	sends := loopSite(t, http.RedirectHandler("http://192.0.2.10/", http.StatusFound))
	outside := []FileAddress{{Scheme: "http", Host: "192.0.2.10"}, {Scheme: "https", Host: "public.example.com"},
		{Scheme: "http", Host: "nas.lan"}}
	here := []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: page}, {Scheme: "http", Host: "localhost", Port: page}}
	redirect := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: sends}
	o, _, _, rows := runFileCheckFor(t, append(append(append([]FileAddress{}, outside...), here...), redirect), nil)
	if len(rows) != len(here) {
		t.Fatalf("rows = %+v", rows)
	}
	for _, a := range outside {
		if why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(a)); !ok || why.Reason != scanfacts.FileTestBuildOnly {
			t.Errorf("%s: %+v (%v)", FileAddressText(a), why, ok)
		}
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(redirect)); why.Reason != scanfacts.FileTestBuildOnly {
		t.Errorf("a redirect out of this computer: %+v", why)
	}
	if q := dns.questions; q != 0 {
		t.Errorf("%d DNS questions asked (%v): the test build looks up nothing", q, dns.asked)
	}
	for _, a := range asked() {
		if !a.IsLoopback() {
			t.Errorf("%s was zoned, so it could have been opened", a)
		}
	}
	addsUp(t, notesOf(t, o).Summary)
}

// The test build's dial refuses anything not on this computer before it looks it up or connects.
func TestFileDialTestBuildRefuses(t *testing.T) {
	withOnlyThisComputer(t)
	dns := withFakeFileDNS(t, map[string][]string{"public.example.com": {"127.0.0.1"}})
	fr := newFileResolver()
	fr.fileCheck = true
	for _, addr := range []string{"192.0.2.10:80", "public.example.com:80", "nas.lan:80"} {
		for _, zone := range []FileZone{FileZoneHome, FileZoneInternet} {
			if _, err := fr.dialIn(zone)(context.Background(), "tcp", addr); !errors.Is(err, errTestBuildOnly) {
				t.Errorf("%s (zone %d): %v", addr, zone, err)
			}
		}
	}
	if dns.questions != 0 {
		t.Errorf("%d DNS questions asked", dns.questions)
	}
	// localhost is this computer: answered without a DNS question.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	conn, err := fr.dialIn(FileZoneHome)(context.Background(), "tcp", net.JoinHostPort("localhost", fmt.Sprint(l.Addr().(*net.TCPAddr).Port)))
	if err != nil {
		t.Fatalf("localhost: %v", err)
	}
	conn.Close()
	if dns.questions != 0 {
		t.Errorf("localhost was asked of the DNS server")
	}
}

// Off (every test build without the flag, and HOPS), nothing changes: tested by every other file check test.

// With the switch on, HOPS's own rule opens this computer (phase 3.7c d6): the e2e's sites listen there. Off, the
// same addresses are never opened (TestFileCheckNeverOpensTheComputerTheFileWasWrittenOn).
func TestFileCheckTestBuildOpensThisComputerByHOPSRule(t *testing.T) {
	withOnlyThisComputer(t)
	withHOPSRuleForThisComputer(t)
	page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Here</title>") }))
	here := []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: page}, {Scheme: "http", Host: "localhost", Port: page, Path: "/x"}}
	o, _, _, rows := runFileCheckFor(t, here, nil)
	if len(rows) != len(here) {
		t.Fatalf("rows = %+v, entries %+v", rows, notesOf(t, o).Groups)
	}
	addsUp(t, notesOf(t, o).Summary)
}
