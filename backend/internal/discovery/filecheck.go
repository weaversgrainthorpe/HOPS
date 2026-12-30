package discovery

// The "From your file" check (Part 3; Task 142: only this file): a scan of
// its own kind (intensity IntensityFile) over the addresses of the file just
// given, held in memory for this check only.
//
//  1. A name and the address it forwards to (a reverse proxy's settings)
//     become one: the address is a note on the name's row (fileproxy.go).
//  2. Sort every address into its zone (names looked up on the home DNS
//     server, paced, once each): on your home network, on the internet
//     (owner 2026-12-12: every address of the file is checked), or one HOPS
//     never opens (link-local, cloud metadata), which is put in a group with
//     why, as is a name that couldn't be looked up.
//  3. Check the kept ones, one site (scheme, host and port) at a time, with
//     the lookup's safety rules, each in its own zone: every connection goes
//     to an IP of the site's zone that this check resolved itself (pinned), so
//     an internet site never leads HOPS into your home network and a home site
//     never onto the internet. A home site's redirect is followed only to the
//     same name, once; an internet site's up to 3 times, each to an internet
//     address. At most FileAddressLimit addresses are checked; a site's
//     addresses are checked one after another, never at once.
//  4. Every address that answers with a page is a result of its own (owner
//     2026-12-13). Addresses share one result only when HOPS sees them end at
//     the same page (after redirects, the same address by the one rule,
//     linkkey.Key): the result is the file's address that is that page, else
//     the first of them in the file, and the others are listed as opening the
//     same page. An address HOPS can't follow to its end is never merged. A
//     copy of an address the file already has is checked once. Every address
//     that isn't a row's link is kept in a group with why (in the latest-scan
//     tables), so the counts add up.
//
// Nothing here writes or logs the file's text, only addresses and counts.

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/linkkey"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// fileResolve resolves a host name for the file check: KeepHome's lookups,
// redirect checks and every dial. A var so tests can swap the whole lookup.
var fileResolve = pacedLookup

// fileQuery asks the DNS server one question: network is "ip4" (the A
// question) or "ip6" (the AAAA question). A var so tests can count the
// questions with a fake DNS server.
var fileQuery = func(ctx context.Context, network, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, network, host)
}

// pacedLookup looks a name up with two DNS questions, IPv4 then IPv6. Each
// question first waits its own turn on the shared pacer (fileDNSPacer), so
// HOPS stays under DNSQueriesPerSecond counted in questions, not names, and
// each has its own fileLookupTimeout. It answers every address either
// question gave, whatever the other gave.
//
// With no address, the error says which of the three it was (phase 3.7c d2:
// "can't reach" is never "there is nothing there"):
//   - "no such name" (a net.DNSError with IsNotFound) when the name server said
//     so for at least one of the two questions: a name that doesn't exist has
//     no address of either kind, so the other question failing (no answer in
//     time, a server failure) doesn't change that. Go's resolver also says
//     IsNotFound when the name exists but has no address of the kind asked, so
//     an IPv6-only name whose IPv6 question failed is said as no such name: rare,
//     and the reason still tells the admin to check the name;
//   - "no answer" (the failed question's error) when a question failed and
//     neither said there is no such name (including when the other answered
//     with nothing: that question's silence isn't the name server's word);
//   - a nil error, and no address, when both answered with nothing.
func pacedLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	var out []netip.Addr
	var notFound, failed error
	for _, network := range [...]string{"ip4", "ip6"} {
		if err := fileDNSPacer.Wait(ctx); err != nil {
			return nil, err
		}
		qctx, cancel := context.WithTimeout(ctx, fileLookupTimeout)
		ips, err := fileQuery(qctx, network, host)
		cancel()
		switch {
		case err == nil:
			out = append(out, ips...)
		case isNameNotFound(err):
			notFound = cmp.Or(notFound, err)
		default:
			failed = cmp.Or(failed, err)
		}
	}
	switch {
	case len(out) > 0:
		return out, nil
	case notFound != nil:
		return nil, notFound
	}
	return nil, failed
}

// isNameNotFound: err is the name server saying there is no such name (pacedLookup's "no such name").
func isNameNotFound(err error) bool {
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

// Fixed internal limits of the file check (not settings).
const (
	fileCheckWorkers = 8  // sites checked at once (Pi Zero friendly)
	maxFilePathTries = 10 // path words tried on one address whose main page is no use
)

// FileAddressLimit is the most addresses one file check checks, over both its
// passes (owner 2026-12-12, E4: a Pi Zero re-reads the whole check every 2
// seconds while it runs; counted in addresses since 2026-12-13, as each one is
// its own result); the rest are listed under Not checked with why
// (AddressLimitText), counted, never dropped, and their names are never looked
// up (controller 2026-12-12).
const FileAddressLimit = 1000

// fileAddressLimit is FileAddressLimit; a var only so tests can lower it.
var fileAddressLimit = FileAddressLimit

// checkingPhase is the check's phase while it checks addresses: this pass's,
// of the first admitted let through the limit out of all the file's (all of
// them, unless the file has more than the limit).
func checkingPhase(addresses, admitted, all int) string {
	w := "Checking " + counted.Words(addresses, "address", "addresses") + " from your file"
	if admitted < all {
		w += ": the first " + counted.Text(admitted) + " of its " + counted.Text(all) + ". HOPS checks at most " +
			counted.Text(fileAddressLimit) + " addresses from one file"
	}
	return w + "…"
}

// errOutsideHome: a connection the file check refused because the address
// is not on the home network.
var errOutsideHome = errors.New("not on your home network")

// errThisComputer: a connection the file check refused because the name leads only to HOPS's own computer
// (onlyThisComputer).
var errThisComputer = errors.New("a name that leads to this computer")

// errNotInternet: a connection to an internet site's name or address that the
// file check refused because it leads into your home network (or to an address
// HOPS never opens).
var errNotInternet = errors.New("not on the internet")

// errTestBuildOnly: a dev test build (--status-loopback-only) refused an
// address that isn't on this computer (testBuildRefuses).
var errTestBuildOnly = errors.New("this test build of HOPS opens only addresses on this computer")

// FileZone is where an address of a file is: each site of a file check is
// opened only in its own zone (owner 2026-12-12, phase 3.7c).
type FileZone uint8

const (
	// FileZoneNever: an address HOPS never opens (netguard's blocked ones:
	// link-local, cloud metadata, multicast, unspecified, reserved).
	FileZoneNever FileZone = iota
	// FileZoneHome: on your home network (IsHomeIP: private, CGNAT, ULA, this computer), or on a
	// network HOPS's own computer is connected to (ownNetworks).
	FileZoneHome
	// FileZoneInternet: any other address.
	FileZoneInternet
)

// fileZoneOf is a test seam (tenet 2: nil, and doing nothing, unless a test
// sets it): given an address and the zone HOPS's rule puts it in, the zone the
// check uses. The tests mark a server on this computer as an internet site
// with it, and keep every address outside this computer unopened, so no test
// sends anything out.
var fileZoneOf func(a netip.Addr, rule FileZone) FileZone

// zoneOfIP is a's zone. HOPS's own computer and the networks it sits on are
// home, whatever their addresses (fr.own: its interfaces' addresses and their
// on-link prefixes, such as a global IPv6 /64 from the internet provider or a
// public IPv4 address bound on this computer), so an internet site can never
// lead HOPS to its own computer or to a device on its own networks.
func (fr *fileResolver) zoneOfIP(a netip.Addr) FileZone {
	a = netguard.Normalize(a)
	z := FileZoneInternet
	switch {
	case netguard.Blocked(a):
		z = FileZoneNever
	case fr.fileCheck && a.IsLoopback() && !testBuildOpensThisComputer():
		// The computer the file was written on: never opened by a file check, so a file can't
		// lead HOPS to what listens on its own computer.
		z = FileZoneNever
	case IsHomeIP(net.IP(a.AsSlice())), fr.onOwnNetwork(a):
		z = FileZoneHome
	}
	if fileZoneOf != nil {
		return fileZoneOf(a, z)
	}
	return z
}

// onOwnNetwork reports whether a is one of HOPS's own computer's addresses or
// on a network one of them sits on (fr.own).
func (fr *fileResolver) onOwnNetwork(a netip.Addr) bool {
	for _, p := range fr.own {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// zoneOfName is the zone of a name that looked up to ips: home when at least
// one is a home address (only those are opened, so a NAS with a home IPv4
// address and a public IPv6 one stays home), else the internet when at least
// one is an internet address (only those are opened), else never (also for
// no address at all).
func (fr *fileResolver) zoneOfName(ips []netip.Addr) FileZone {
	z := FileZoneNever
	for _, a := range ips {
		switch fr.zoneOfIP(a) {
		case FileZoneHome:
			return FileZoneHome
		case FileZoneInternet:
			z = FileZoneInternet
		}
	}
	return z
}

// ownNetworksOf is a test seam (tenet 2: nil, and doing nothing, unless a test
// sets it): the interface addresses ownNetworks reads in place of this
// computer's own, so a test's zones never depend on the machine it runs on.
var ownNetworksOf func() ([]net.Addr, error)

// ErrOwnNetworks: HOPS couldn't read the network addresses of the computer it
// runs on (or read none), so a file check can't tell your home network from
// the internet; the check isn't started (OwnNetworksText).
var ErrOwnNetworks = errors.New("discovery: couldn't read this computer's network addresses")

// OwnNetworksText: the answer to Check file when ErrOwnNetworks refused it.
const OwnNetworksText = "HOPS couldn't read the network addresses of the computer it runs on, so it can't tell which " +
	"sites in your file are on your home network. None of them were checked, and your latest scan or check is still " +
	"there, as it was. " + plainerr.TryAgain

// ownNetworks is every address of HOPS's own computer's network interfaces,
// as the network it sits on (its on-link prefix; the address itself when its
// prefix isn't known), read when a file check starts. An error (or no address
// at all: every computer has at least its loopback one) is ErrOwnNetworks.
func ownNetworks() ([]netip.Prefix, error) {
	read := net.InterfaceAddrs
	if ownNetworksOf != nil {
		read = ownNetworksOf
	}
	addrs, err := read()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOwnNetworks, err)
	}
	var own []netip.Prefix
	for _, ad := range addrs {
		var ip net.IP
		ones := -1
		switch n := ad.(type) {
		case *net.IPNet:
			ip = n.IP
			if o, bits := n.Mask.Size(); bits > 0 {
				ones = o
				if bits == 128 && n.IP.To4() != nil {
					ones = o - 96 // an IPv4 address with an IPv6-length mask
				}
			}
		case *net.IPAddr:
			ip = n.IP
		}
		a, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		a = netguard.Normalize(a)
		if ones < 0 || ones > a.BitLen() {
			ones = a.BitLen()
		}
		own = append(own, netip.PrefixFrom(a, ones).Masked())
	}
	if len(own) == 0 {
		return nil, fmt.Errorf("%w: none found", ErrOwnNetworks)
	}
	return own, nil
}

// FilePlan is what one check looks at: the file's addresses and path words,
// its proxy pairs and what wasn't read. In memory only, for one check.
type FilePlan struct {
	Addresses []FileAddress
	// Copies: how many further times the file has each address of Addresses (Extracted.Copies).
	Copies       []int
	Paths        []string
	Proxies      []ProxyPair
	NotRead      int
	NotReadHosts map[string][]string
	// Favourites: the file's favourites that aren't a website (Extracted.Favourites), each listed under Not checked.
	Favourites []Favourite
	// TurnedOff: the sites the file's proxy settings turn off (Extracted.TurnedOff), each listed under Not checked.
	TurnedOff []string
	// Upload is what the upload read from the file (the check's facts in the tables).
	Upload FileUploadNotes
	// own: HOPS's own computer's networks, read by StartFileCheck as the check starts (ownNetworks).
	own []netip.Prefix
}

// PlanFromExtracted is the check's plan for what a file held.
func PlanFromExtracted(ex Extracted) *FilePlan {
	return &FilePlan{Addresses: ex.Addresses, Copies: ex.Copies, Paths: ex.Paths, Proxies: ex.Proxies, NotRead: ex.NotRead,
		NotReadHosts: ex.NotReadHosts, Favourites: ex.Favourites, TurnedOff: ex.TurnedOff}
}

// fileResolver resolves host names for one check. Each name is looked up at
// most once per check, and every DNS question first waits its turn on the
// shared home-DNS pacer (fileDNSPacer, 15 a second), so a check never floods the
// home DNS server (Pi-hole's default limit is 1,000 a minute). The answer is
// kept for the check, so every connection to a name goes to the same IPs of
// its zone (no rebinding between the classify step and the dial).
type fileResolver struct {
	mu    sync.Mutex
	names map[string]*fileDNSEntry
	// fileCheck: a file check's (not Your domain's): a dev test build's
	// rule (testBuildRefuses) applies to it.
	fileCheck bool
	// own: HOPS's own computer's addresses as the networks they sit on
	// (ownNetworks, read when a file check starts), all home; nil for Your
	// domain's links (home there is the private ranges only).
	own []netip.Prefix
}

type fileDNSEntry struct {
	done chan struct{}
	ips  []netip.Addr
	err  error
}

func newFileResolver() *fileResolver { return &fileResolver{names: map[string]*fileDNSEntry{}} }

// put keeps an answer KeepHome already had (that lookup waited on the pacer).
func (fr *fileResolver) put(host string, ips []netip.Addr, err error) {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	if _, ok := fr.names[host]; ok {
		return
	}
	e := &fileDNSEntry{done: make(chan struct{}), ips: ips, err: err}
	close(e.done)
	fr.names[host] = e
}

// kept is the answer kept for host, if it has one (ok false: none yet).
func (fr *fileResolver) kept(host string) ([]netip.Addr, bool) {
	fr.mu.Lock()
	e, ok := fr.names[host]
	fr.mu.Unlock()
	if !ok {
		return nil, false
	}
	select {
	case <-e.done:
		return e.ips, e.err == nil
	default:
		return nil, false
	}
}

// resolve is the kept answer for host, or one paced lookup.
func (fr *fileResolver) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	fr.mu.Lock()
	e, ok := fr.names[host]
	if !ok {
		e = &fileDNSEntry{done: make(chan struct{})}
		fr.names[host] = e
	}
	fr.mu.Unlock()
	if ok {
		select {
		case <-e.done:
			return e.ips, e.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	e.ips, e.err = fr.lookup(ctx, host)
	if e.err != nil && ctx.Err() != nil {
		// Cut short by the caller, not answered: not kept, so a later
		// connection asks again.
		fr.mu.Lock()
		delete(fr.names, host)
		fr.mu.Unlock()
	}
	close(e.done)
	return e.ips, e.err
}

func (fr *fileResolver) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if fr.fileCheck {
		if testBuildRefuses(host) {
			return nil, errTestBuildOnly
		}
		if ips, ok := testBuildAnswer(host); ok {
			return ips, nil
		}
	}
	return fileResolve(ctx, host) // paced and timed per question
}

// thisComputerName: a name that means the computer it is written on: localhost, a name
// under .localhost, and Docker's host.docker.internal. A file check never opens one (testBuildOpensThisComputer: a
// dev test build's switch opens localhost).
func thisComputerName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "host.docker.internal"
}

// thisComputerAddress: host is written as an address of the computer it is written on (127.x, ::1) or one of its
// names (thisComputerName).
func thisComputerAddress(host string) bool {
	if a, ok := netguard.ParseIP(host); ok {
		return a.IsLoopback()
	}
	return thisComputerName(host)
}

// onlyThisComputer: every address a name looked up to is HOPS's own computer's (127.x, ::1), as when that computer's own
// list of names has its name at 127.0.1.1 (Debian's installer writes it so).
func onlyThisComputer(ips []netip.Addr) bool {
	return len(ips) > 0 && !slices.ContainsFunc(ips, func(a netip.Addr) bool { return !netguard.Normalize(a).IsLoopback() })
}

// fileBadPorts are ports a browser never opens (the WHATWG "bad ports" list):
// they belong to mail, databases, caches and the like, not web pages, so the
// file check doesn't send them a request either.
var fileBadPorts = map[string]bool{}

func init() {
	for _, p := range []int{1, 7, 9, 11, 13, 15, 17, 19, 20, 21, 22, 23, 25, 37, 42, 43, 53, 69, 77, 79, 87, 95,
		101, 102, 103, 104, 109, 110, 111, 113, 115, 117, 119, 123, 135, 137, 139, 143, 161, 179, 389, 427, 465,
		512, 513, 514, 515, 526, 530, 531, 532, 540, 548, 554, 556, 563, 587, 601, 636, 989, 990, 993, 995,
		1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679,
		6697, 10080, 6379, 11211} {
		fileBadPorts[strconv.Itoa(p)] = true
	}
}

// errBadPort: a port that isn't for web pages (fileBadPorts).
var errBadPort = errors.New("discovery: a port that isn't for web pages")

// dialIn is the dial of zone's sites: it opens only addresses of zone. An IP
// literal must be one, and a name is resolved here (paced, once per check) and
// dialled only at its IPs of zone, pinned (netguard's Dialer and Control check
// each again). Anything else is refused: errOutsideHome for a home site
// (errThisComputer when it leads only to HOPS's own computer), errNotInternet
// for an internet one; a site HOPS never opens has no dial.
func (fr *fileResolver) dialIn(zone FileZone) dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if fileBadPorts[port] {
			return nil, errBadPort
		}
		if fr.fileCheck && testBuildRefuses(host) {
			return nil, errTestBuildOnly
		}
		if fr.fileCheck && thisComputerName(host) && !testBuildOpensThisComputer() {
			return nil, errOutsideHome // the computer the file was written on: never opened
		}
		var ips []netip.Addr
		if a, ok := netguard.ParseIP(host); ok {
			ips = []netip.Addr{a}
		} else if ips, err = fr.resolve(ctx, host); err != nil {
			return nil, err
		}
		var in []netip.Addr
		for _, a := range ips {
			if zone != FileZoneNever && fr.zoneOfIP(a) == zone {
				in = append(in, a)
			}
		}
		if len(in) == 0 {
			switch {
			case len(ips) == 0:
				return nil, &net.DNSError{Err: "no address", Name: host, IsNotFound: true}
			case zone == FileZoneInternet:
				return nil, errNotInternet
			case onlyThisComputer(ips):
				return nil, errThisComputer
			}
			return nil, errOutsideHome
		}
		d := &netguard.Dialer{Lookup: func(context.Context, string) ([]netip.Addr, error) { return in, nil }}
		return d.DialContext(ctx, network, net.JoinHostPort(host, port))
	}
}

// zoneOfHost is host's zone: an IP's own, or a name's by its lookup (paced,
// once per check). A name with no address is never opened, nor one that means
// the computer it is written on (thisComputerName).
func (fr *fileResolver) zoneOfHost(ctx context.Context, host string) (FileZone, error) {
	if a, ok := netguard.ParseIP(host); ok {
		return fr.zoneOfIP(a), nil
	}
	if fr.fileCheck && thisComputerName(host) && !testBuildOpensThisComputer() {
		return FileZoneNever, nil
	}
	ips, err := fr.resolve(ctx, host)
	if err != nil {
		return FileZoneNever, err
	}
	return fr.zoneOfName(ips), nil
}

// fileClients: the lookup's clients over the dial of one zone's sites.
type fileClients struct {
	fr                 *fileResolver
	zone               FileZone
	follow, noRedirect *http.Client
}

// newFileClients is the clients of zone's sites. An internet site's certificate is verified (owner ruling N1,
// 2026-12-12: verifiedTLS), redirects and icons included; a home site's isn't (home-made certificates are the
// homelab norm).
func newFileClients(fr *fileResolver, zone FileZone) fileClients {
	dial := fr.dialIn(zone)
	cfg := fileTLS(zone)
	return fileClients{fr: fr, zone: zone, follow: fileFollowClient(dial, cfg), noRedirect: lookupClientNoRedirectTLS(dial, cfg)}
}

// fileTLS is zone's certificate rule: verified for the internet, not for your home network. The file check's, and Look
// up's, From address's and the one-time copy of old pictures' (zoneTLSDial).
func fileTLS(zone FileZone) *tls.Config {
	if zone == FileZoneInternet {
		return verifiedTLS()
	}
	return &tls.Config{
		InsecureSkipVerify: true, // #nosec G402 -- a home site: homelab self-signed certs are the norm; HOPS only reads from it and adds no credentials
	}
}

// fileFollowClient is the file check's client for everything it fetches with
// redirects followed by the client (a page's declared icon): at most
// fileMaxRedirects redirect, only to the same host (any port or scheme),
// http(s) only, never with credentials; cfg is its zone's certificate rule
// (fileTLS).
func fileFollowClient(dial dialFunc, cfg *tls.Config) *http.Client {
	c := lookupClientNoRedirectTLS(dial, cfg)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer") // as lookupClientDial: the address asked before is never told to the next site
		if len(via) > fileMaxRedirects {
			return lookupSaid(plainerr.SentOnTooOften)
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return lookupSaid(plainerr.SentOnNotWeb)
		}
		if !sameHost(via[0].URL, req.URL) {
			return lookupSaid("it sent HOPS on to another computer, which HOPS doesn't follow when it reads a page's icon")
		}
		req.URL.User = nil
		req.Header.Del("Authorization")
		return nil
	}
	return c
}

// fileAnswer is one address's answer.
type fileAnswer struct {
	state  string // FileCheck*
	status int
	snap   *HTTPSnapshot
	final  *url.URL
	// why: why the answer isn't a page a person can open, when the check said
	// so itself (outside the home network, or a redirect it didn't follow), as
	// a not-page entry's reason and values (its address unset); nil otherwise.
	why *scanfacts.FileEntry
	// cause: why there was no answer, as its kind (scanfacts.NoAnswerCauses, or causeThisComputer or
	// causeNameNotLookedUp, which checkSite puts in their own groups).
	cause string
	// cut: the check was stopped before this address had an answer (it is
	// "not checked", never "didn't answer").
	cut bool
	// certNotValid: an internet site (or where it sent visitors) answered
	// with a security certificate that isn't valid: the site is offered,
	// named by its address, and nothing of its page is used (owner ruling
	// N1, 2026-12-12).
	certNotValid bool
}

// fileMaxRedirects: a home site is followed through one redirect at most,
// and only to the same host (any port or scheme, so http to https works), so
// a LAN server can't send it on to another machine, such as the HOPS
// machine's own loopback. A page's declared icon keeps this rule in every
// zone (fileFollowClient).
const fileMaxRedirects = 1

// fileMaxInternetRedirects: an internet site's page is followed through up to
// 3 redirects, each to an internet address (owner 2026-12-12, E3: many sites
// send visitors on, example.com to www.example.com, or to a sign-in page).
const fileMaxInternetRedirects = 3

// fetch GETs raw within LookupTimeout, following redirects by hand: a home
// site's at most fileMaxRedirects, only to the same host; an internet site's
// at most fileMaxInternetRedirects, each to an internet address (its zone's
// dial opens nothing else, pinned to the check's own lookup), never into your
// home network. ctx is the check's.
func (fc fileClients) fetch(ctx context.Context, raw string) fileAnswer {
	tctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	maxHops := fileMaxRedirects
	if fc.zone == FileZoneInternet {
		maxHops = fileMaxInternetRedirects
	}
	cur := raw
	var prev *fileAnswer
	for hop := 0; ; hop++ {
		snap, final, err := lookupFetch(tctx, fc.noRedirect, cur, LookupMaxBody)
		if err != nil {
			if ctx.Err() != nil {
				return fileAnswer{state: FileCheckNoAnswer, cut: true}
			}
			if fc.zone == FileZoneInternet && certNotValid(err) {
				// It answered, but HOPS can't tell it is the site its
				// address names: offered, with nothing of its page used.
				return fileAnswer{state: FileCheckAnswered, certNotValid: true}
			}
			if prev != nil {
				// The address answered (a redirect); where it sends
				// visitors didn't. Its answer is the redirect.
				next, _ := url.Parse(cur)
				prev.state, prev.why = FileCheckError, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileRedirectNoAnswer,
					Target: capText(next.Host, maxTargetLen), NoAnswer: noAnswerCause(err)})
				return *prev
			}
			return fileAnswer{state: FileCheckNoAnswer, cause: noAnswerCause(err)}
		}
		ans := fileAnswer{state: FileCheckAnswered, status: snap.Status, snap: snap, final: final}
		if snap.Status >= 400 {
			ans.state = FileCheckError
		}
		loc := snap.Headers["location"]
		if snap.Status < 300 || snap.Status >= 400 || loc == "" {
			return ans
		}
		next, err := final.Parse(loc)
		if err != nil || (next.Scheme != "http" && next.Scheme != "https") || next.Hostname() == "" {
			return ans // a redirect HOPS won't follow: the answer is the redirect itself
		}
		if hop >= maxHops {
			ans.state, ans.why = FileCheckError, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.LeftOutTwoHops})
			return ans
		}
		if fc.fr.fileCheck && testBuildRefuses(next.Hostname()) {
			ans.state, ans.why = FileCheckError, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileTestBuildOnly})
			return ans
		}
		// Where it sends visitors, by the check's own lookup (the dial opens
		// only that zone's addresses of it, pinned).
		z, herr := fc.fr.zoneOfHost(tctx, next.Hostname())
		if herr != nil {
			if ctx.Err() != nil {
				return fileAnswer{state: FileCheckNoAnswer, cut: true}
			}
			ans.state, ans.why = FileCheckError, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileRedirectNotLookedUp,
				Target: capText(next.Hostname(), maxTargetLen)})
			return ans
		}
		switch {
		case fc.zone == FileZoneHome && z != FileZoneHome:
			// A home site: a redirect outside your home network is said as such.
			ans.state, ans.why = FileCheckOutside, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileOutside})
			return ans
		case fc.zone == FileZoneInternet && z == FileZoneHome:
			// An internet site never leads HOPS into your home network.
			ans.state, ans.why = FileCheckError, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileIntoHome})
			return ans
		case fc.zone == FileZoneInternet && z == FileZoneNever:
			ans.state, ans.why = FileCheckError, notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileRedirectNoAnswer,
				Target: capText(next.Host, maxTargetLen), NoAnswer: scanfacts.NoAnswerBlocked})
			return ans
		}
		if fc.zone == FileZoneHome && !sameHost(final, next) {
			// Another machine (or name): not followed. The address answered;
			// its answer is the redirect.
			ans.why = notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileOtherAddress, Target: capText(next.Host, maxTargetLen)})
			return ans
		}
		next.User, next.Fragment = nil, ""
		cur = next.String()
		prev = &ans
	}
}

// sameHost reports whether b is on a's host (any port or scheme).
func sameHost(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname())
}

// notPageWhy is why an address is in the not-page group: e's reason and its
// values.
func notPageWhy(e scanfacts.FileEntry) *scanfacts.FileEntry {
	e.Group = FileGroupNotPage
	return &e
}

// pageProblem says why an answer isn't a web page a person can open, as the
// entry its address gets (its group, reason and values; the address unset),
// or nil when it is one: no answer (with its cause), or the rule a scan's
// fallback uses (WebPageProblem). A redirect the check didn't follow gives its
// own reason (why).
func pageProblem(a fileAnswer) *scanfacts.FileEntry {
	if a.certNotValid {
		return nil // offered by its address (emit); its page isn't judged
	}
	if a.state == FileCheckNoAnswer {
		return &scanfacts.FileEntry{Group: FileGroupNoAnswer, NoAnswer: a.cause}
	}
	if a.state == FileCheckOutside {
		return a.why
	}
	l := WebPageProblem(a.snap)
	if l == nil {
		return nil
	}
	if a.why != nil {
		return a.why
	}
	return notPageWhy(scanfacts.FileEntry{Reason: l.Reason, HTTPCode: l.HTTPCode, Target: l.Target, FetchFailure: l.FetchFailure})
}

// effectivePort is a's port, or the scheme's default.
func effectivePort(a FileAddress, scheme string) int {
	if a.Port != 0 {
		return a.Port
	}
	if scheme == "https" {
		return 443
	}
	return 80
}

// fileNameOutcome is what one name's lookup gave (KeepHome's lookups), so
// each ignored address can say why.
type fileNameOutcome int

const (
	nameAnswered fileNameOutcome = iota + 1
	nameNoAddress
	nameNotFound // the name server says there is no such name (pacedLookup)
	nameFailed   // HOPS asked and got no answer
)

// fileCheckRun is one check's shared state.
type fileCheckRun struct {
	o      *Orchestrator
	scanID string
	fr     *fileResolver
	// home and internet: the clients of each zone's sites; zones: each kept
	// host's zone (classify's).
	home, internet fileClients
	zones          map[string]FileZone
	dets           []Detector
	paths          []string
	// behindNotes: each name's forwarded-to addresses, said on its row.
	behindNotes map[string][]string
	// rowHosts: the hosts that became a row (a name a proxy answers for wins
	// over the address it forwards to only when it did).
	rowHosts map[string]bool
	// mainRows: the hosts with a row that wasn't found by trying a path word.
	mainRows map[string]bool
	// noSiteName: forwarded-to addresses checked themselves because their
	// name gave no row, by host:port and by address text: that name.
	noSiteName     map[string]string
	noSiteNameText map[string]string
	// secondPass: checking the addresses that their names don't open (the name gave no site, or another one).
	secondPass bool
	// admitted: the addresses let through to be looked up and checked so far, over both passes (at most
	// fileAddressLimit); all: every address of both passes, in the file's order (withinAddressLimit).
	admitted, all int
	// order: each address's place in the file (after copies are taken out), for "the first of them in the file".
	order map[FileAddress]int
	// owners: how many of the addresses being checked could be each page themselves (its linkkey.Key, for each
	// scheme an address is tried with); claims: each page that is a result already, by its key: that result's
	// address; pending: results that may share a page with another address, settled when a pass ends
	// (settlePending); pendingIconBytes: the pictures pending holds.
	owners           map[string]int
	claims           map[string]string
	pending          []pendingRow
	pendingIconBytes int
	// copies: the addresses that are the same as one before them in the file (before anything is opened), each
	// listed when the check ends with what happened to that one (settleCopies); rowAddrs: the file's addresses
	// that are a result's own (counted in Rows).
	copies   []fileCopy
	rowAddrs map[string]bool
	// addressEntries: where the entries of the file's addresses start (after its favourites, turned-off sites and
	// what wasn't read, listed by name or host only).
	addressEntries int

	mu sync.Mutex
	// sum: the check's own count of where every address went, to tell when
	// it lost one (the tables work the counts out from the entries and rows).
	sum     fileTally
	entries []scanfacts.FileEntry
	done    workCount
	total   int
}

// runFileCheck is the body of a file check of plan (never nil: StartFileCheck's; runJob branches here
// before expandTargets). The caller sets the terminal state from ctx.
func (o *Orchestrator) runFileCheck(ctx context.Context, scanID string, plan *FilePlan) {
	fr := newFileResolver()
	fr.fileCheck, fr.own = true, plan.own
	run := &fileCheckRun{o: o, scanID: scanID, fr: fr, home: newFileClients(fr, FileZoneHome),
		internet: newFileClients(fr, FileZoneInternet), zones: map[string]FileZone{}, paths: plan.Paths,
		rowHosts: map[string]bool{}, mainRows: map[string]bool{}, noSiteName: map[string]string{}, noSiteNameText: map[string]string{},
		order: map[FileAddress]int{}, owners: map[string]int{}, claims: map[string]string{}, rowAddrs: map[string]bool{}}
	run.sum.Found = len(plan.Addresses) + copiesOf(plan.Copies) + len(plan.Favourites) + len(plan.TurnedOff) + plan.NotRead
	run.sum.NotRead = plan.NotRead
	// A favourite that isn't a website (a bookmarklet, one of the browser's own pages): listed, never opened.
	for _, f := range plan.Favourites {
		run.sum.NotChecked++
		run.entry(scanfacts.FileEntry{Group: FileGroupNotChecked, Address: f.Name, Reason: f.Why, Target: f.Scheme})
	}
	// A site the proxy's settings turn off: listed once, by its names, never opened.
	for _, n := range plan.TurnedOff {
		run.sum.NotChecked++
		run.entry(scanfacts.FileEntry{Group: FileGroupNotChecked, Address: n, Reason: scanfacts.FileTurnedOff})
	}
	for _, why := range []string{scanfacts.FileNotReadTooMany, scanfacts.FileNotReadNmapCap} {
		for _, h := range plan.NotReadHosts[why] {
			run.entry(scanfacts.FileEntry{Group: FileGroupNotRead, Address: h, Reason: why})
		}
	}
	run.addressEntries = len(run.entries)
	slog.Info("discovery file check started", "component", "discovery", "scan_id", scanID, "addresses", len(plan.Addresses))

	// A copy of an address the file already has (written the same, or the same address by the one rule) is
	// checked once, and listed when the check ends with what happened to the first (settleCopies).
	unique := run.withoutCopies(plan.Addresses)
	kept := map[string]string{} // another spelling of an address: the one that is checked
	for _, c := range run.copies {
		kept[FileAddressText(c.a)] = c.of
	}
	for i, n := range plan.Copies {
		of := FileAddressText(plan.Addresses[i])
		of = cmp.Or(kept[of], of)
		for range n {
			run.copies = append(run.copies, fileCopy{a: plan.Addresses[i], of: of})
		}
	}
	for i, a := range unique {
		run.order[a] = i
	}

	addrs, behind, notes := splitBehind(unique, plan.Proxies)
	run.behindNotes = notes
	toCheck := run.classify(ctx, addrs)
	if ctx.Err() == nil {
		var detWarnings []scanfacts.Warning
		run.dets, detWarnings = o.registry.SpecificForScan()
		for _, w := range detWarnings {
			o.addWarning(scanID, w)
		}
	}
	run.check(ctx, toCheck)
	// An address a name forwards to is "behind your proxy" only when that
	// name became a row. Otherwise it is checked as an address of its own,
	// saying what happened to its name: never dropped for a row that isn't there.
	// So is one forwarded to only from a path of the name (/sonarr), when the name's row is its main page: that row
	// opens something else. When the file's path words gave the row, its paths were tried, so the address is behind it.
	mainUps := map[ProxyPair]bool{}
	for _, p := range plan.Proxies {
		if !p.PathOnly {
			mainUps[ProxyPair{Name: p.Name, Upstream: FileAddress{Host: p.Upstream.Host, Port: upstreamPort(p.Upstream)}}] = true
		}
	}
	var retry []FileAddress
	for _, a := range unique {
		names, ok := behind[a]
		if !ok {
			continue
		}
		if i := slices.IndexFunc(names, func(n string) bool {
			return run.rowHosts[n] && (!run.mainRows[n] || mainUps[ProxyPair{Name: n, Upstream: FileAddress{Host: a.Host, Port: upstreamPort(a)}}])
		}); i >= 0 {
			run.sum.BehindProxy++
			run.entry(scanfacts.FileEntry{Group: FileGroupBehind, Address: FileAddressText(a), Name: names[i]})
			continue
		}
		retry = append(retry, a)
		if slices.ContainsFunc(names, func(n string) bool { return run.rowHosts[n] }) {
			continue // its name gave a site: another one
		}
		name := strings.Join(names, " or ")
		run.noSiteName[hostPortKey(a)] = name
		run.noSiteNameText[FileAddressText(a)] = name
	}
	if len(retry) > 0 {
		// A second, shorter pass: its phase says so, so the progress starting
		// again from 0 isn't read as a restart.
		run.secondPass = true
		run.check(ctx, run.classify(ctx, retry))
	}
	run.settleCopies()
	run.saveEntries()
	run.sayLost()
}

// openKey is what a is before anything is opened: the key (linkkey.Key) of each address it is tried at, in order
// (its scheme's, else https then http). Two addresses with one openKey are opened the same way. "" when a can't be
// keyed (never merged).
func openKey(a FileAddress) string {
	var ks []string
	for _, sc := range schemesFor(a) {
		k := linkkey.Key(fileURLWith(a, sc))
		if k == "" {
			return ""
		}
		ks = append(ks, k)
	}
	return strings.Join(ks, " ")
}

// withoutCopies is addrs with each address that is the same as an earlier one before anything is opened (openKey)
// taken out, to be listed with what happened to that one (settleCopies).
func (r *fileCheckRun) withoutCopies(addrs []FileAddress) []FileAddress {
	first := map[string]FileAddress{}
	out := make([]FileAddress, 0, len(addrs))
	for _, a := range addrs {
		k := openKey(a)
		if f, ok := first[k]; ok && k != "" {
			r.copies = append(r.copies, fileCopy{a: a, of: FileAddressText(f)})
			continue
		}
		if k != "" {
			first[k] = a
		}
		out = append(out, a)
	}
	return out
}

// fileCopy is an address that is the same as one before it in the file (of: that one's address), before anything
// is opened.
type fileCopy struct {
	a  FileAddress
	of string
}

// settleCopies lists each copy of an address in the group its first time ended in, saying the file has it more than
// once: with the result's same-page addresses when the first is a result, else beside the first
// in its group (an address behind your proxy keeps its name, one that didn't answer its cause). So every copy is
// counted where its first time is, and the counts still add up.
func (r *fileCheckRun) settleCopies() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.copies) == 0 {
		return
	}
	first := make(map[string]int, len(r.copies))
	for _, c := range r.copies {
		first[c.of] = -1
	}
	for i := r.addressEntries; i < len(r.entries); i++ {
		e := r.entries[i]
		if k, ok := first[e.Address]; ok && k < 0 {
			first[e.Address] = i
		}
	}
	for _, c := range r.copies {
		e := scanfacts.FileEntry{Group: FileGroupSamePage, Address: FileAddressText(c.a), Reason: scanfacts.FileCopy}
		if i := first[c.of]; !r.rowAddrs[c.of] && i >= 0 {
			was := r.entries[i]
			e.Group, e.NoSiteName = was.Group, was.NoSiteName
			switch was.Group {
			case FileGroupBehind:
				e.Name = was.Name
			case FileGroupNoAnswer:
				e.NoAnswer = was.NoAnswer
			}
		} else if !r.rowAddrs[c.of] {
			// Its first time is in no group and no result (it can't be: every address ends in one): counted with
			// the addresses not checked, never lost.
			e.Group = FileGroupNotChecked
		}
		switch e.Group {
		case FileGroupSamePage:
			r.sum.SamePage++
		case FileGroupBehind:
			r.sum.BehindProxy++
		case FileGroupLookup:
			r.sum.LookupFailed++
		case FileGroupNoAnswer:
			r.sum.NoAnswer++
		case FileGroupNotPage:
			r.sum.NotPage++
		default:
			e.Group = FileGroupNotChecked
			r.sum.NotChecked++
		}
		r.entries = append(r.entries, e)
	}
}

// samePage lists a as opening the same page as link (a result's address), so they share one result.
func (r *fileCheckRun) samePage(a FileAddress, link string) {
	r.mu.Lock()
	r.sum.SamePage++
	r.mu.Unlock()
	r.entry(scanfacts.FileEntry{Group: FileGroupSamePage, Address: FileAddressText(a), Reason: scanfacts.FileSamePage, Link: link})
}

// passLead leads the second pass's phase words.
func (r *fileCheckRun) passLead() string {
	if r.secondPass {
		return "Now the addresses that their names don't open: "
	}
	return ""
}

// hostPortKey is a's host and written port.
func hostPortKey(a FileAddress) string { return a.Host + ":" + strconv.Itoa(a.Port) }

// entry puts an address in its group, with why (e's group, address, reason
// and values). An address checked because its name gave no row carries that
// name, said with it.
func (r *fileCheckRun) entry(e scanfacts.FileEntry) {
	if name, ok := r.noSiteNameText[e.Address]; ok {
		e.NoSiteName = name
	}
	r.mu.Lock()
	r.entries = append(r.entries, e)
	r.mu.Unlock()
}

// classify sorts the addresses into their zones (KeepHome's lookups: names
// looked up on the home DNS server, paced, once each) and keeps every one it
// can open, home or internet. Every one it can't is put in its group, with
// why: a name that couldn't be looked up, led nowhere, wasn't looked up or
// leads only to addresses HOPS never opens; an address HOPS never opens.
// Progress counts the names looked up (then check counts the addresses
// checked, from 0: each count is true on its own).
func (r *fileCheckRun) classify(ctx context.Context, addrs []FileAddress) []FileAddress {
	addrs = r.withinAddressLimit(r.openable(addrs))
	names := map[string]bool{}
	for _, a := range addrs {
		// An address is never a name, in any spelling HOPS reads as one (netguard.ParseIP, as zoning and the dial).
		if _, isIP := netguard.ParseIP(a.Host); !isIP && !hasHomeSuffix(a.Host) {
			names[a.Host] = true
		}
	}
	r.total = min(len(names), maxFileLookupNames)
	r.o.setProgressOf(r.scanID, "names")
	r.o.progress(r.scanID, "check", 0, r.total)
	if len(names) > 0 {
		r.o.setPhase(r.scanID, r.passLead()+lookingUpNames(r.total))
	}

	var mu sync.Mutex
	outcome := map[string]fileNameOutcome{}
	lookup := func(lctx context.Context, name string) ([]net.IP, error) {
		got, err := r.fr.lookup(lctx, name)
		if err == nil || ctx.Err() == nil {
			r.fr.put(name, got, err) // the check's connections use this answer
		}
		var ips []net.IP
		for _, a := range got {
			ips = append(ips, net.IP(a.Unmap().AsSlice()))
		}
		mu.Lock()
		switch {
		case err != nil && ctx.Err() == nil && isNameNotFound(err):
			outcome[name] = nameNotFound
		case err != nil && ctx.Err() == nil:
			outcome[name] = nameFailed
		case err != nil:
			// the whole check ended: KeepHome counts it as not looked up
		case len(ips) == 0:
			outcome[name] = nameNoAddress
		default:
			outcome[name] = nameAnswered
		}
		mu.Unlock()
		r.progress(1)
		return ips, err
	}
	KeepHome(ctx, addrs, lookup) // its lookups: each address's zone is worked out below, from their answers

	var kept []FileAddress
	for _, a := range addrs {
		zone, why := FileZoneHome, ""
		switch {
		case !names[a.Host] && hasHomeSuffix(a.Host):
			// a home name: looked up when it is opened, and only its home IPs dialled
		case !names[a.Host]:
			ip, _ := netguard.ParseIP(a.Host)
			zone = r.fr.zoneOfIP(ip)
		default:
			switch outcome[a.Host] {
			case nameNotFound:
				why = scanfacts.FileNameNotFound
			case nameFailed:
				why = scanfacts.FileLookupFailed
			case nameNoAddress:
				why = scanfacts.FileNoAddress
			case nameAnswered:
				ips, _ := r.fr.kept(a.Host)
				if zone = r.fr.zoneOfName(ips); zone == FileZoneNever {
					if onlyThisComputer(ips) {
						r.thisComputer(a)
						continue
					}
					why = scanfacts.FileNameBlocked
				}
			default:
				why = scanfacts.FileNotLookedUp
			}
		}
		switch {
		case why != "":
			r.sum.LookupFailed++
			r.entry(scanfacts.FileEntry{Group: FileGroupLookup, Address: FileAddressText(a), Reason: why})
		case zone == FileZoneNever && thisComputerAddress(a.Host):
			// The computer the file was written on (127.x, ::1): never opened.
			r.thisComputer(a)
		case zone == FileZoneNever:
			// Written as an address HOPS never opens (link-local, cloud metadata): refused, never dialled.
			r.sum.NoAnswer++
			r.entry(scanfacts.FileEntry{Group: FileGroupNoAnswer, Address: FileAddressText(a), NoAnswer: scanfacts.NoAnswerBlocked})
		default:
			r.mu.Lock()
			r.zones[a.Host] = zone
			r.mu.Unlock()
			kept = append(kept, a)
		}
	}
	r.done.set(r.total)
	return kept
}

// openable is addrs without those the check never looks up or opens, each listed as not checked with why: a name
// that means the computer the file was written on (thisComputerName: localhost, host.docker.internal),
// and in a dev test build everything off this computer (testBuildRefuses). An address of that
// computer (127.x, ::1) is its zone's (classify).
func (r *fileCheckRun) openable(addrs []FileAddress) []FileAddress {
	var keep []FileAddress
	for _, a := range addrs {
		why := ""
		switch {
		case testBuildRefuses(a.Host):
			why = scanfacts.FileTestBuildOnly
		case thisComputerName(a.Host) && !testBuildOpensThisComputer():
			why = scanfacts.FileThisComputer
		default:
			keep = append(keep, a)
			continue
		}
		r.mu.Lock()
		r.sum.NotChecked++
		r.mu.Unlock()
		r.entry(scanfacts.FileEntry{Group: FileGroupNotChecked, Address: FileAddressText(a), Reason: why})
	}
	return keep
}

// withinAddressLimit is the first addrs (in the file's order) that fit in what is left of fileAddressLimit, over
// both passes. Every address past it is listed under Not checked with the limit's reason before any lookup: its
// name is never looked up (controller 2026-12-12, phase 3.7c c2b).
func (r *fileCheckRun) withinAddressLimit(addrs []FileAddress) []FileAddress {
	var keep, past []FileAddress
	for _, a := range addrs {
		r.all++
		if r.admitted < fileAddressLimit {
			r.admitted++
			keep = append(keep, a)
		} else {
			past = append(past, a)
		}
	}
	r.notChecked(past, scanfacts.FileAddressLimit)
	return keep
}

// clientsFor is the clients of host's zone (classify's; home unless it said internet).
func (r *fileCheckRun) clientsFor(host string) fileClients {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.zones[host] == FileZoneInternet {
		return r.internet
	}
	return r.home
}

// progress adds n to the addresses (or names) done and writes the new count, in order (workCount).
func (r *fileCheckRun) progress(n int) {
	r.done.add(n, func(done int) { r.o.progress(r.scanID, "check", done, r.total) })
}

// schemesFor: the written scheme, else https then http.
func schemesFor(a FileAddress) []string {
	if a.Scheme != "" {
		return []string{a.Scheme}
	}
	return []string{"https", "http"}
}

// fileSite is one site of the file: its addresses with one scheme (as
// written), host and port, the main page first, then shortest path first.
type fileSite struct {
	addrs []FileAddress
}

// fileSites groups the kept addresses by scheme (as written), host and port,
// in the order first seen.
func fileSites(kept []FileAddress) []*fileSite {
	type key struct {
		scheme, host string
		port         int
	}
	by := map[key]*fileSite{}
	var out []*fileSite
	for _, a := range kept {
		k := key{a.Scheme, a.Host, a.Port}
		s := by[k]
		if s == nil {
			s = &fileSite{}
			by[k] = s
			out = append(out, s)
		}
		s.addrs = append(s.addrs, a)
	}
	for _, s := range out {
		sort.SliceStable(s.addrs, func(i, j int) bool {
			pi, pj := s.addrs[i].Path, s.addrs[j].Path
			if len(pi) != len(pj) {
				return len(pi) < len(pj)
			}
			return pi < pj
		})
	}
	return out
}

// check checks the kept addresses, one site at a time (its addresses one
// after another, so a site never gets several requests at once),
// fileCheckWorkers sites at once. Every address ends in a row or a group:
// the results that may share a page with another address are settled when
// every site is done (settlePending).
func (r *fileCheckRun) check(ctx context.Context, kept []FileAddress) {
	sites := fileSites(kept) // within the limit already (classify's withinAddressLimit)
	addresses := 0
	for _, s := range sites {
		addresses += len(s.addrs)
		for _, a := range s.addrs {
			for _, sc := range schemesFor(a) {
				if k := linkkey.Key(fileURLWith(a, sc)); k != "" {
					r.owners[k]++
				}
			}
		}
	}
	defer r.settlePending()
	r.total = addresses
	r.done.set(0)
	r.o.setProgressOf(r.scanID, "addresses")
	r.o.progress(r.scanID, "check", 0, r.total)
	if len(sites) == 0 {
		return
	}
	r.o.setPhase(r.scanID, r.passLead()+checkingPhase(addresses, r.admitted, r.all))
	started := make([]bool, len(sites))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(fileCheckWorkers, len(sites)) {
		wg.Go(func() {
			for i := range jobs {
				r.checkSite(ctx, sites[i])
				r.progress(len(sites[i].addrs))
			}
		})
	}
feed:
	for i := range sites {
		if ctx.Err() != nil {
			break
		}
		select {
		case jobs <- i:
			started[i] = true
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	for i, s := range sites {
		if !started[i] {
			r.notChecked(s.addrs, scanfacts.FileNotChecked)
		}
	}
}

// notChecked puts addresses the check didn't open in their group, with why:
// it stopped first (FileNotChecked), or they are past the limit (FileAddressLimit).
func (r *fileCheckRun) notChecked(addrs []FileAddress, why string) {
	for _, a := range addrs {
		r.mu.Lock()
		r.sum.NotChecked++
		r.mu.Unlock()
		r.entry(scanfacts.FileEntry{Group: FileGroupNotChecked, Address: FileAddressText(a), Reason: why})
	}
}

// fileTried is one address checked, and its answer.
type fileTried struct {
	a      FileAddress
	scheme string
	ans    fileAnswer
}

// uselessWhy says why a page that answered is no use as a site's link.
func uselessWhy(ans fileAnswer) *scanfacts.FileEntry {
	switch ans.status {
	case http.StatusNotFound:
		return notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileNotFound404})
	case http.StatusGone:
		return notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileGone410})
	}
	return notPageWhy(scanfacts.FileEntry{Reason: scanfacts.FileOutside})
}

// checkSite checks one site's addresses, main page first then shortest path
// first, one after another: each one that answers with a page is offered as a
// result of its own (offer). When none gives a page and the main page is no
// use, the file's path words are tried there; when nothing better answers, a
// page that wasn't found is the site's result.
func (r *fileCheckRun) checkSite(ctx context.Context, s *fileSite) {
	clients := r.clientsFor(s.addrs[0].Host)
	var pages, useless []*fileTried
	var root *fileTried
	i := 0
	for ; i < len(s.addrs); i++ {
		if ctx.Err() != nil {
			break
		}
		a := s.addrs[i]
		var ans fileAnswer
		scheme := ""
		for _, sc := range schemesFor(a) {
			scheme = sc
			if ans = clients.fetch(ctx, fileURLWith(a, sc)); ans.state != FileCheckNoAnswer {
				break
			}
		}
		if ans.cut || ctx.Err() != nil && ans.state == FileCheckNoAnswer {
			break // the check stopped: "not checked", not "didn't answer"
		}
		t := &fileTried{a: a, scheme: scheme, ans: ans}
		switch ans.cause {
		case causeThisComputer:
			r.thisComputer(a)
			continue
		case causeNameNotLookedUp:
			r.mu.Lock()
			r.sum.LookupFailed++
			r.mu.Unlock()
			r.entry(scanfacts.FileEntry{Group: FileGroupLookup, Address: FileAddressText(a), Reason: scanfacts.FileLookupFailed})
			continue
		}
		if ans.state == FileCheckNoAnswer {
			r.mu.Lock()
			r.sum.NoAnswer++
			r.mu.Unlock()
			r.entry(scanfacts.FileEntry{Group: FileGroupNoAnswer, Address: FileAddressText(a), NoAnswer: ans.cause})
			continue
		}
		isUseless := ans.state == FileCheckOutside || ans.status == http.StatusNotFound || ans.status == http.StatusGone
		if a.Path == "" && isUseless {
			root = t
		}
		if why := pageProblem(ans); why != nil {
			r.notPage(a, why)
			continue
		}
		if isUseless {
			useless = append(useless, t) // a page, but not found: the result only if nothing better answers
			continue
		}
		pages = append(pages, t)
	}
	// Unchecked: the check stopped first.
	r.notChecked(s.addrs[i:], scanfacts.FileNotChecked)

	// A path word's finds: the first is the result, the others offered in its "Other addresses" list (each checked).
	var found []*fileTried
	if len(pages) == 0 && root != nil && ctx.Err() == nil {
		inFile := map[string]bool{}
		for _, a := range s.addrs {
			inFile[a.Path] = true
		}
		tries := 0
		for _, p := range r.paths {
			if tries >= maxFilePathTries || ctx.Err() != nil {
				break
			}
			pa := FileAddress{Scheme: root.scheme, Host: root.a.Host, Port: root.a.Port, Path: p + "/"}
			if inFile[pa.Path] || inFile[p] {
				continue // in the file: checked already
			}
			tries++
			pans := clients.fetch(ctx, fileURLWith(pa, root.scheme))
			if pans.cut || pageProblem(pans) != nil {
				continue
			}
			found = append(found, &fileTried{a: pa, scheme: root.scheme, ans: pans})
		}
	}
	if len(pages) == 0 && len(found) == 0 && len(useless) > 0 {
		pages, useless = useless[:1], useless[1:]
	}
	for _, u := range useless {
		r.notPage(u.a, uselessWhy(u.ans))
	}
	for _, t := range pages {
		r.offer(ctx, clients, t, nil, false)
	}
	if len(found) > 0 {
		var alts []string
		for _, f := range found[1:] {
			alts = append(alts, fileURLWith(f.a, f.scheme))
		}
		r.offer(ctx, clients, found[0], alts, true)
	}
}

// pendingRow is a result that may share its page with another address of the file, held until its pass ends
// (settlePending): built already (its page read, its icon fetched), not yet saved.
type pendingRow struct {
	a        FileAddress
	key      string // the page it ends at (linkkey.Key)
	pathWord bool
	// schemed: the file's address, as written with its scheme, is that page itself.
	schemed bool
	res     scanfacts.NewResult
	icon    FoundIcon
}

// offer makes t a result, unless it shares its page with another address of the file. Where t ends (its final
// address, after redirects) is its page's key; an address whose end HOPS can't tell (a certificate that isn't
// valid, so its page wasn't read) is a result of its own. When t's file address is that page itself, and no other
// address being checked could be, it is the page's result at once. Otherwise it is built and held until its pass
// ends (settlePending). alts: a path word's other finds; pathWord: t was found by trying a path word.
func (r *fileCheckRun) offer(ctx context.Context, clients fileClients, t *fileTried, alts []string, pathWord bool) {
	key := ""
	if !t.ans.certNotValid && t.ans.final != nil {
		key = linkkey.Key(t.ans.final.String())
	}
	own := key != "" && !pathWord && key == linkkey.Key(fileURLWith(t.a, t.scheme))
	r.mu.Lock()
	now := key == "" || (own && r.owners[key] == 1 && r.claims[key] == "")
	if now {
		if key != "" {
			r.claims[key] = fileURLWith(t.a, t.scheme)
		}
		if !pathWord {
			r.sum.Rows++
			r.rowAddrs[FileAddressText(t.a)] = true
		}
	}
	r.mu.Unlock()
	res, icon, ok := r.build(ctx, clients, t, alts, pathWord)
	if now {
		if ok {
			r.save(res, icon)
		}
		return
	}
	if !ok {
		// Said like any row that couldn't be saved (build's warning), and counted as one: never missing quietly.
		if !pathWord {
			r.mu.Lock()
			r.sum.Rows++
			r.rowAddrs[FileAddressText(t.a)] = true
			r.mu.Unlock()
		}
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pendingIconBytes+len(icon.Body) > maxHeldIconBytes {
		icon.Body = nil // past what HOPS holds: Add fetches the picture again from its address (res.PageIconURL)
	}
	r.pendingIconBytes += len(icon.Body)
	r.pending = append(r.pending, pendingRow{a: t.a, key: key, pathWord: pathWord, schemed: own && t.a.Scheme != "", res: res, icon: icon})
}

// settlePending saves the held results: of the addresses that end at one page, the one that is that page as the
// file writes it, else the first in the file, is its result, and each of the others is listed as opening the same
// page (a path word's find that is another result's page is left out: it isn't one of the file's addresses). A
// page that is a result already (a file address that is that page) keeps it.
func (r *fileCheckRun) settlePending() {
	r.mu.Lock()
	pending := r.pending
	r.pending, r.pendingIconBytes = nil, 0
	r.mu.Unlock()
	sort.SliceStable(pending, func(i, j int) bool {
		pi, pj := pending[i], pending[j]
		if pi.pathWord != pj.pathWord {
			return !pi.pathWord
		}
		if pi.schemed != pj.schemed {
			return pi.schemed
		}
		return r.order[pi.a] < r.order[pj.a]
	})
	for _, p := range pending {
		r.mu.Lock()
		link, taken := r.claims[p.key]
		if !taken {
			r.claims[p.key] = p.res.URL
			if !p.pathWord {
				r.sum.Rows++
				r.rowAddrs[FileAddressText(p.a)] = true
			}
		}
		r.mu.Unlock()
		switch {
		case !taken:
			r.save(p.res, p.icon)
		case !p.pathWord:
			r.samePage(p.a, link)
		}
	}
}

// thisComputer lists a as not checked: it means the computer the file was written on (127.x, ::1), or its name leads
// only to HOPS's own computer (onlyThisComputer). ThisComputerWords says which.
func (r *fileCheckRun) thisComputer(a FileAddress) {
	r.notChecked([]FileAddress{a}, scanfacts.FileThisComputer)
}

// notPage puts an address that answered without a page a person can open in
// its group, with why (pageProblem's or uselessWhy's entry).
func (r *fileCheckRun) notPage(a FileAddress, why *scanfacts.FileEntry) {
	r.mu.Lock()
	r.sum.NotPage++
	r.mu.Unlock()
	e := *why
	e.Address = FileAddressText(a)
	r.entry(e)
}

// build is the result for t: its link; alts: a path word's other finds, offered in its "Other addresses" list
// (each checked); pathWord: found by trying a path word. Its page's icon is fetched with clients, its zone's:
// never from the other zone. ok false: it couldn't be built (said in the warnings).
func (r *fileCheckRun) build(ctx context.Context, clients fileClients, t *fileTried, alts []string, pathWord bool) (scanfacts.NewResult, FoundIcon, bool) {
	a, scheme, ans := t.a, t.scheme, t.ans
	site := fileURLWith(a, scheme)
	u, err := url.Parse(site)
	if err != nil {
		// Counted as a row: said like any row that couldn't be saved, never missing quietly.
		slog.Error("discovery: file check couldn't build a row", "component", "discovery", "scan_id", r.scanID, "address", site, "error", err)
		r.o.addWarning(r.scanID, scanfacts.Warning{Kind: scanfacts.WarnResultNotSaved})
		return scanfacts.NewResult{}, FoundIcon{}, false
	}
	hostname := ""
	if _, isIP := netguard.ParseIP(a.Host); !isIP {
		hostname = a.Host
	}
	res := scanfacts.NewResult{
		Host: a.Host, HostName: hostname, Port: effectivePort(a, scheme), URL: site,
		Detector: FileSiteDetectorID, Confidence: ConfidenceMedium, Category: CategoryOther,
		HTTPCode: ans.status, FileAddress: FileAddressText(a), NoSiteName: r.noSiteName[hostPortKey(a)],
		PathWord: pathWord, Behind: r.behindNotes[a.Host], Internet: clients.zone == FileZoneInternet,
	}
	for _, p := range alts {
		res.Paths = append(res.Paths, scanfacts.ResultPath{URL: p})
	}
	if ans.certNotValid {
		// Its certificate isn't valid (owner ruling N1): named by its address
		// (the name order with nothing from a page), no icon, no app.
		res.Name, res.NameSource, _ = TileName(NameInputs{Host: a.Host, Port: res.Port})
		res.CertNotValid = true
		return res, FoundIcon{}, true
	}
	ictx, cancel := context.WithTimeout(ctx, LookupTimeout)
	lr := LookupResult{Host: a.Host}
	icon, hp := identifyPage(ictx, &lr, u, ans.snap, ans.final, clients.follow, clients.noRedirect, LookupDeps{Detectors: r.dets})
	cancel()
	res.Name = lr.Name
	res.NameSource = lr.NameSource // Create detector seeds a title signature only from a real title
	if hp != nil {
		res.Detector, res.Icon = hp.id, hp.icon
		if hp.category != "" {
			res.Category = hp.category
		}
		if hp.confidence != "" {
			res.Confidence = hp.confidence
		}
	}
	// The page's own icon: its address in the tables, its picture held for Add (saveResult).
	res.PageIconURL = icon.URL
	return res, icon, true
}

// save writes res as a row of the check, its page's picture held for Add.
func (r *fileCheckRun) save(res scanfacts.NewResult, icon FoundIcon) {
	r.mu.Lock()
	r.rowHosts[res.Host] = true
	if !res.PathWord {
		r.mainRows[res.Host] = true
	}
	r.mu.Unlock()
	r.o.saveResult(r.scanID, res, icon)
}

// saveEntries writes every address that isn't a row into the tables, in its
// group with why, all at once. If they can't be saved, the check says so on
// its page (the lists, and the counts worked out from them, are missing
// addresses), never only in the log.
func (r *fileCheckRun) saveEntries() {
	r.mu.Lock()
	entries := r.entries
	r.mu.Unlock()
	if len(entries) == 0 {
		return
	}
	run, ok := r.o.runOf(r.scanID)
	err := errNoRun
	if ok {
		err = r.o.sink.AddFileEntries(sinkCtx(), run, entries)
	}
	if err != nil && !r.o.replaced(r.scanID, err) {
		slog.Error("discovery: file check couldn't save what it found", "component", "discovery", "scan_id", r.scanID,
			"addresses", len(entries), "error", err)
		r.o.addWarning(r.scanID, scanfacts.Warning{Kind: scanfacts.WarnFileEntriesNotSaved})
	}
}

// fileTally is a check's own count of where every address of the file went: Found == Accounted() unless it lost
// one (Rows are the file's addresses that are a row's own link; a site found by trying a path word isn't one;
// SamePage the addresses that share another one's result, copies included).
type fileTally struct {
	Found, Rows, SamePage, BehindProxy, LookupFailed, NoAnswer, NotPage, NotChecked, NotRead int
}

// Accounted is the sum of the groups: equal to Found when nothing is lost.
func (s fileTally) Accounted() int {
	return s.Rows + s.SamePage + s.BehindProxy + s.LookupFailed + s.NoAnswer + s.NotPage + s.NotChecked + s.NotRead
}

// sayLost says, in the warnings, any address of the file the check lost count
// of (a fault, never quiet): the tables' counts then don't add up to what the
// file held.
func (r *fileCheckRun) sayLost() {
	s := r.sum
	if lost := s.Found - s.Accounted(); lost != 0 {
		slog.Error("discovery: file check counts don't add up", "component", "discovery", "scan_id", r.scanID, "found", s.Found, "accounted", s.Accounted())
		r.o.addWarning(r.scanID, scanfacts.Warning{Kind: scanfacts.WarnFileCountLost, Count: max(lost, -lost)})
	}
	slog.Info("discovery file check finished", "component", "discovery", "scan_id", r.scanID,
		"found", s.Found, "rows", s.Rows, "no_answer", s.NoAnswer)
}

// lookingUpNames is the progress line while the check looks up n names, agreeing with n, in the one number style
// (review 3.6c list r5, R5-5).
func lookingUpNames(n int) string {
	if n == 1 {
		return "Looking up 1 name from your file…"
	}
	return "Looking up " + counted.Text(n) + " names from your file…"
}
