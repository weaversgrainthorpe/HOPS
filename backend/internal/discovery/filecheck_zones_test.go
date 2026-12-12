package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c c1 (owner 2026-12-12): a file check opens every address of the file, internet sites included, each
// in its own zone: a home site only at its home addresses, an internet site only at its internet ones, both
// pinned to the check's own lookup, and never an address HOPS never opens. In these tests 127.0.0.2 stands for
// an internet site (withInternetAt): nothing leaves this computer.

// HOPS's own rule (no test rule): which zone each kind of address is in.
func TestFileZoneRule(t *testing.T) {
	old := fileZoneOf
	fileZoneOf = nil
	t.Cleanup(func() { fileZoneOf = old })
	for s, want := range map[string]FileZone{
		"192.168.1.20": FileZoneHome, "10.0.0.5": FileZoneHome, "100.64.0.9": FileZoneHome, "fd12::5": FileZoneHome,
		"127.0.0.1": FileZoneHome, "::1": FileZoneHome,
		"203.0.113.5": FileZoneInternet, "198.51.100.9": FileZoneInternet, "2001:db8::5": FileZoneInternet,
		"::ffff:203.0.113.5": FileZoneInternet, "64:ff9b::cb00:7105": FileZoneInternet,
		"169.254.169.254": FileZoneNever, "fe80::1": FileZoneNever, "100.100.100.200": FileZoneNever,
		"fd00:ec2::254": FileZoneNever, "0.0.0.0": FileZoneNever, "224.0.0.251": FileZoneNever,
		"255.255.255.255": FileZoneNever, "::ffff:169.254.169.254": FileZoneNever,
	} {
		if got := newFileResolver().zoneOfIP(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: zone %d, want %d", s, got, want)
		}
	}
}

// HOPS's own computer and the networks it sits on are home, whatever their addresses (3.7c review M1): a global
// IPv6 /64 the internet provider gave the home, a public IPv4 address bound on this computer. Others stay internet.
func TestFileZoneOwnNetworksAreHome(t *testing.T) {
	old := fileZoneOf
	fileZoneOf = nil
	t.Cleanup(func() { fileZoneOf = old })
	withOwnNetworks(t, "2001:db8:1:2::5/64", "203.0.113.7/24", "127.0.0.1/8", "fe80::1/64", "::ffff:198.51.100.9/120")
	own, err := ownNetworks()
	if err != nil {
		t.Fatal(err)
	}
	fr := newFileResolver()
	fr.own = own
	for s, want := range map[string]FileZone{
		"2001:db8:1:2::5": FileZoneHome, "2001:db8:1:2::10": FileZoneHome, "203.0.113.7": FileZoneHome,
		"203.0.113.200": FileZoneHome, "::ffff:203.0.113.9": FileZoneHome, "198.51.100.20": FileZoneHome,
		"2001:db8:1:3::10": FileZoneInternet, "203.0.114.1": FileZoneInternet, "198.51.101.1": FileZoneInternet,
		"fe80::2": FileZoneNever, "169.254.169.254": FileZoneNever,
	} {
		if got := fr.zoneOfIP(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: zone %d, want %d", s, got, want)
		}
	}
}

// When HOPS can't read its own computer's network addresses (or reads none), it can't tell which sites are on
// your home network: the check isn't started, said in words, and the latest scan stays as it was.
func TestStartFileCheckNeedsOwnNetworks(t *testing.T) {
	for name, read := range map[string]func() ([]net.Addr, error){
		"error": func() ([]net.Addr, error) { return nil, fmt.Errorf("netlink refused") },
		"none":  func() ([]net.Addr, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			old := ownNetworksOf
			ownNetworksOf = read
			t.Cleanup(func() { ownNetworksOf = old })
			o, _ := newLimitsOrchestrator(t)
			_, err := o.StartFileCheck(&FilePlan{Addresses: []FileAddress{{Scheme: "http", Host: "192.0.2.10"}}})
			if !errors.Is(err, ErrOwnNetworks) {
				t.Fatalf("err = %v, want ErrOwnNetworks", err)
			}
			if d := sinkOf(t, o).snapshot(); d.scan != nil {
				t.Errorf("a scan was started: %+v", d.scan)
			}
			if !o.Reserve() {
				t.Fatal("the scan slot was taken")
			}
			o.Release()
		})
	}
	if !strings.Contains(OwnNetworksText, "None of them were checked") {
		t.Errorf("words = %q", OwnNetworksText)
	}
}

// An internet site never leads HOPS to its own computer or to a device on its own networks, whatever their
// addresses (3.7c review M1): a redirect to the home's global IPv6 /64 or to this computer's public IPv4 network is
// into your home network, refused, never opened.
func TestFileCheckInternetSiteNeverLeadsToHOPSOwnNetworks(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	withOwnNetworks(t, "127.0.0.1/8", "2001:db8:1:2::5/64", "203.0.113.7/24")
	page := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nas":
			http.Redirect(w, r, "http://[2001:db8:1:2::10]:8080/", http.StatusFound)
		case "/box":
			http.Redirect(w, r, "http://203.0.113.7:8006/", http.StatusFound)
		case "/named":
			http.Redirect(w, r, "http://nas.example.net:8080/", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	withFakeFileDNS(t, map[string][]string{"nas.example.net": {"2001:db8:1:2::10"}})
	var addrs []FileAddress
	for _, p := range []string{"/nas", "/box", "/named"} {
		addrs = append(addrs, FileAddress{Scheme: "http", Host: "127.0.0.2", Port: page, Path: p})
	}
	o, _, _, rows := runFileCheckFor(t, addrs, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, a := range addrs {
		if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.FileIntoHome {
			t.Errorf("%s: the redirect to HOPS's own network: %+v", a.Path, why)
		}
	}
}

// Add fetches an internet site's page icon that HOPS no longer holds only from the internet, as the check did
// (3.7c review S1): never from your home network, by its address or by a name that now leads there, and not when
// HOPS can't read its own computer's networks.
func TestFetchInternetImageNeverFromHome(t *testing.T) {
	var hits atomic.Int32
	icon := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngIcon)
	})
	home := loopSiteAt(t, "127.0.0.1", 0, icon)
	withInternetAt(t, "127.0.0.2")
	cloud := loopSiteAt(t, "127.0.0.2", 0, icon)
	withFakeFileDNS(t, map[string][]string{"icons.example.com": {"127.0.0.1"}, "cdn.example.com": {"127.0.0.2"}})
	fetch := func(raw string) (*FetchedImage, error) {
		u, err := ParseLookupURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		return FetchInternetImage(context.Background(), u, 1<<20)
	}
	for _, raw := range []string{fmt.Sprintf("http://127.0.0.1:%d/i.png", home), fmt.Sprintf("http://icons.example.com:%d/i.png", home)} {
		img, err := fetch(raw)
		if fe, ok := IsImageFetchError(err); img != nil || !ok || fe.Reason != NotInternetIconReason {
			t.Errorf("%s: %v, %v", raw, img, err)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("your home network got %d requests for an internet site's icon", n)
	}
	if img, err := fetch(fmt.Sprintf("http://cdn.example.com:%d/i.png", cloud)); err != nil || img == nil || hits.Load() != 1 {
		t.Errorf("the internet site's icon: %v, %v (%d requests)", img, err, hits.Load())
	}
	old := ownNetworksOf
	ownNetworksOf = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	t.Cleanup(func() { ownNetworksOf = old })
	img, err := fetch(fmt.Sprintf("http://cdn.example.com:%d/i.png", cloud))
	if fe, ok := IsImageFetchError(err); img != nil || !ok || fe.Reason != OwnNetworksIconReason || hits.Load() != 1 {
		t.Errorf("own networks unreadable: %v, %v", img, err)
	}
}

// An address written in an old spelling (2130706433, 0x7f.1: 127.0.0.1) is an address, as zoning and the dial
// read it (netguard.ParseIP): never sent to the DNS server as a name (3.7c review N2).
func TestFileCheckOldAddressSpellingsAreNotNames(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Wiki</title>") }))
	dns := withFakeFileDNS(t, map[string][]string{})
	addrs := []FileAddress{{Scheme: "http", Host: "2130706433", Port: port}, {Scheme: "http", Host: "0x7f.1", Port: port}}
	o, _, d, rows := runFileCheckFor(t, addrs, nil)
	if len(dns.asked) != 0 {
		t.Errorf("asked the DNS server about %v", dns.asked)
	}
	if len(rows) != 2 || rows[0].HostName != "" || rows[1].HostName != "" {
		t.Errorf("rows = %+v, entries = %+v", rows, d.entries)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// An internet site in the file is checked like a home one: its row has its page's name and its own icon, held
// for Add, whether it is written as a name or as its address.
func TestFileCheckOpensAnInternetSite(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	port := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><head><title>Example Cloud</title><link rel="icon" href="/i.png"></head></html>`)
		case "/i.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngIcon)
		default:
			http.NotFound(w, r)
		}
	}))
	withFakeFileDNS(t, map[string][]string{"cloud.example.com": {"127.0.0.2"}})
	for _, a := range []FileAddress{{Scheme: "http", Host: "cloud.example.com", Port: port}, {Scheme: "http", Host: "127.0.0.2", Port: port}} {
		t.Run(a.Host, func(t *testing.T) {
			o, _, d, rows := runFileCheckFor(t, []FileAddress{a}, nil)
			if len(rows) != 1 {
				t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
			}
			if r := rows[0]; r.Name != "Example Cloud" || r.URL != fileURLWith(a, "http") || !strings.HasSuffix(r.PageIconURL, "/i.png") || !r.Internet {
				t.Errorf("row = %+v", r)
			}
			if icon, ok := o.FoundIcon(1); !ok || !strings.HasPrefix(icon.DataURL(), "data:image/png") {
				t.Errorf("the page's icon isn't held (%v)", ok)
			}
			s := notesOf(t, o).Summary
			if s.Rows != 1 || len(d.entries) != 0 {
				t.Errorf("summary = %+v, entries = %+v", s, d.entries)
			}
			addsUp(t, s)
		})
	}
}

// A name with a home address and an internet one is a home site: only its home address is opened (a NAS with a
// home IPv4 address and a public IPv6 one).
func TestFileCheckNameWithAHomeAddressStaysHome(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	var home, internet atomic.Int32
	port := loopSiteAt(t, "127.0.0.1", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		home.Add(1)
		fmt.Fprint(w, "<title>NAS</title>")
	}))
	loopSiteAt(t, "127.0.0.2", port, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internet.Add(1)
		fmt.Fprint(w, "<title>Not the NAS</title>")
	}))
	// The internet address first: a dial that tried every address would open it.
	withFakeFileDNS(t, map[string][]string{"nas.example.com": {"127.0.0.2", "127.0.0.1"}})
	_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "nas.example.com", Port: port}}, nil)
	if len(rows) != 1 || rows[0].Name != "NAS" || rows[0].Internet {
		t.Fatalf("rows = %+v", rows)
	}
	if home.Load() == 0 || internet.Load() != 0 {
		t.Errorf("home address opened %d times, internet one %d: want only the home one", home.Load(), internet.Load())
	}
}

// A name whose every address is one HOPS never opens (link-local, cloud metadata) isn't opened: it is listed
// with the names, saying why.
func TestFileCheckNameLeadingOnlyToAddressesNeverOpened(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"meta.example.com": {"169.254.169.254", "fd00:ec2::254"}})
	a := FileAddress{Scheme: "http", Host: "meta.example.com"}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, ok := reasonIn(t, o, FileGroupLookup, FileAddressText(a)); !ok || why.Reason != scanfacts.FileNameBlocked {
		t.Errorf("lookup group = %+v (%v)", why, ok)
	}
	s := notesOf(t, o).Summary
	if s.LookupFailed != 1 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// An address HOPS never opens, written as itself in the file, is refused and listed with why.
func TestFileCheckAddressesNeverOpenedAreListed(t *testing.T) {
	addrs := []FileAddress{{Scheme: "http", Host: "169.254.169.254"}, {Scheme: "http", Host: "fe80::1", Port: 8080},
		{Host: "100.100.100.200"}, {Scheme: "https", Host: "fd00:ec2::254"}}
	o, _, _, rows := runFileCheckFor(t, addrs, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, a := range addrs {
		if why, ok := reasonIn(t, o, FileGroupNoAnswer, FileAddressText(a)); !ok || why.NoAnswer != scanfacts.NoAnswerBlocked {
			t.Errorf("%s: %+v (%v)", FileAddressText(a), why, ok)
		}
	}
	s := notesOf(t, o).Summary
	if s.NoAnswer != len(addrs) {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// An internet page never makes HOPS open your home network: not by its icon, its /favicon.ico or a redirect.
func TestFileCheckInternetPageNeverReachesHome(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	var homeHits atomic.Int32
	homePort := loopSiteAt(t, "127.0.0.1", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		homeHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngIcon)
	}))
	homeAt := func(p string) string { return fmt.Sprintf("http://nas.lan:%d%s", homePort, p) }
	page := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, `<html><head><title>Cloud</title><link rel="icon" href=%q><link rel="icon" href="/i.png"></head></html>`, homeAt("/i.png"))
		case "/i.png", "/favicon.ico":
			http.Redirect(w, r, homeAt(r.URL.Path), http.StatusFound)
		case "/go":
			http.Redirect(w, r, homeAt("/"), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	withFakeFileDNS(t, map[string][]string{"cloud.example.com": {"127.0.0.2"}, "nas.lan": {"127.0.0.1"}})
	site := FileAddress{Scheme: "http", Host: "cloud.example.com", Port: page}
	sends := FileAddress{Scheme: "http", Host: "127.0.0.2", Port: page, Path: "/go"}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{site, sends}, nil)
	if len(rows) != 1 || rows[0].Name != "Cloud" {
		t.Fatalf("rows = %+v", rows)
	}
	if _, held := o.FoundIcon(1); held || rows[0].PageIconURL != "" {
		t.Errorf("an icon from your home network was kept for an internet page: %+v (held %v)", rows[0], held)
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(sends)); why.Reason != scanfacts.FileIntoHome {
		t.Errorf("the redirect into your home network: %+v", why)
	}
	if n := homeHits.Load(); n != 0 {
		t.Errorf("your home network got %d requests from an internet page", n)
	}
}

// A home page never makes HOPS open the internet (as before internet sites were checked).
func TestFileCheckHomePageNeverReachesTheInternet(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	var internetHits atomic.Int32
	cloud := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internetHits.Add(1)
		fmt.Fprint(w, "<title>Cloud</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"cloud.example.com": {"127.0.0.2"}})
	page := loopSiteAt(t, "127.0.0.1", 0, http.RedirectHandler(fmt.Sprintf("http://cloud.example.com:%d/", cloud), http.StatusFound))
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: page}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.FileOutside {
		t.Errorf("not a page = %+v", why)
	}
	if n := internetHits.Load(); n != 0 {
		t.Errorf("the internet site got %d requests from a home page", n)
	}
}

// Each zone's dial opens only that zone's addresses, pinned to the check's own lookup.
func TestFileDialKeepsEachZone(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	port := loopSiteAt(t, "127.0.0.1", 0, ok)
	loopSiteAt(t, "127.0.0.2", port, ok)
	withFakeFileDNS(t, map[string][]string{
		"nas.lan": {"127.0.0.1"}, "cloud.example.com": {"127.0.0.2"}, "both.example.com": {"127.0.0.2", "127.0.0.1"},
		"meta.example.com": {"169.254.169.254"},
	})
	fr := newFileResolver()
	at := func(host string) string { return net.JoinHostPort(host, fmt.Sprint(port)) }
	for _, tc := range []struct {
		zone FileZone
		host string
		want string // the address dialled, "" refused
	}{
		{FileZoneHome, "127.0.0.1", "127.0.0.1"}, {FileZoneHome, "nas.lan", "127.0.0.1"}, {FileZoneHome, "both.example.com", "127.0.0.1"},
		{FileZoneHome, "127.0.0.2", ""}, {FileZoneHome, "cloud.example.com", ""}, {FileZoneHome, "meta.example.com", ""},
		{FileZoneInternet, "127.0.0.2", "127.0.0.2"}, {FileZoneInternet, "cloud.example.com", "127.0.0.2"},
		{FileZoneInternet, "both.example.com", "127.0.0.2"},
		{FileZoneInternet, "127.0.0.1", ""}, {FileZoneInternet, "nas.lan", ""}, {FileZoneInternet, "meta.example.com", ""},
		{FileZoneInternet, "169.254.169.254", ""}, {FileZoneNever, "127.0.0.1", ""}, {FileZoneNever, "127.0.0.2", ""},
	} {
		conn, err := fr.dialIn(tc.zone)(context.Background(), "tcp", at(tc.host))
		got := ""
		if err == nil {
			got = conn.RemoteAddr().(*net.TCPAddr).IP.String()
			conn.Close()
		}
		if got != tc.want {
			t.Errorf("zone %d, %s: dialled %q (%v), want %q", tc.zone, tc.host, got, err, tc.want)
		}
	}
}

// Under test, an internet address outside this computer is never opened (TestMain's rule): what a file of them
// shows.
func TestFileCheckInTestsOpensNoInternet(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.6"}})
	name := FileAddress{Scheme: "https", Host: "public.example.com"}
	ip := FileAddress{Scheme: "https", Host: "203.0.113.5"}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{name, ip}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupLookup, FileAddressText(name)); why.Reason != scanfacts.FileNameBlocked {
		t.Errorf("name: %+v", why)
	}
	if why, _ := reasonIn(t, o, FileGroupNoAnswer, FileAddressText(ip)); why.NoAnswer != scanfacts.NoAnswerBlocked {
		t.Errorf("address: %+v", why)
	}
	addsUp(t, notesOf(t, o).Summary)
}
