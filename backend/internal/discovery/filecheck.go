package discovery

// The "From your file" check (Part 3; Task 142: only this file): a scan of
// its own kind (intensity IntensityFile, cidr FileScanCIDR) over the
// addresses of the file just given, held in memory for this check only.
//
//  1. A name and the address it forwards to (a reverse proxy's settings)
//     become one: the address is a note on the name's row (fileproxy.go).
//  2. Classify every address with KeepHome (names looked up on the home DNS
//     server, paced): kept, or put in a group with why (public, its name
//     couldn't be looked up).
//  3. Check the kept ones, one site (scheme, host and port) at a time, with
//     the lookup's safety rules, never leaving the home network: every
//     connection goes to a home IP this check resolved itself (pinned), and a
//     redirect to anywhere else is not followed. A site's first path that
//     answers with a page is its row; its other paths are offered in the
//     row's address box. Every address that isn't a row's link is kept in a
//     group with why (scan_file_entries), so the counts add up.
//
// Nothing here writes or logs the file's text, only addresses and counts.

import (
	"context"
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
	"sync/atomic"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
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
// question gave. With none, it gives the error that says most: a failure
// ("couldn't look it up") rather than "no such name". A nil error with no
// address means the server answered with nothing.
func pacedLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	var out []netip.Addr
	var said error
	for _, network := range [...]string{"ip4", "ip6"} {
		if err := fileDNSPacer.Wait(ctx); err != nil {
			return nil, err
		}
		qctx, cancel := context.WithTimeout(ctx, fileLookupTimeout)
		ips, err := fileQuery(qctx, network, host)
		cancel()
		if err != nil {
			var de *net.DNSError
			if said == nil || (errors.As(said, &de) && de.IsNotFound) {
				said = err
			}
			continue
		}
		out = append(out, ips...)
	}
	if len(out) > 0 {
		return out, nil
	}
	return nil, said
}

// Fixed internal limits of the file check (not settings).
const (
	fileCheckWorkers = 8  // sites checked at once (Pi Zero friendly)
	maxFilePathTries = 10 // path words tried on one address whose main page is no use
)

// errOutsideHome: a connection the file check refused because the address
// is not on the home network.
var errOutsideHome = errors.New("not on your home network")

// FilePlan is what one check looks at: the file's addresses and path words,
// its proxy pairs and what wasn't read. In memory only, for one check.
type FilePlan struct {
	Addresses    []FileAddress
	Paths        []string
	Proxies      []ProxyPair
	NotRead      int
	NotReadHosts map[string][]string
}

// PlanFromExtracted is the check's plan for what a file held.
func PlanFromExtracted(ex Extracted) *FilePlan {
	return &FilePlan{Addresses: ex.Addresses, Paths: ex.Paths, Proxies: ex.Proxies, NotRead: ex.NotRead, NotReadHosts: ex.NotReadHosts}
}

// SubmitFileCheck runs a file check (a scan created with IntensityFile, after
// Reserve) over plan, kept in memory for this scan only.
func (o *Orchestrator) SubmitFileCheck(scanID string, plan *FilePlan) {
	o.filePlansMu.Lock()
	if o.filePlans == nil {
		o.filePlans = map[string]*FilePlan{}
	}
	o.filePlans[scanID] = plan
	o.filePlansMu.Unlock()
	o.Submit(scanID)
}

func (o *Orchestrator) takeFilePlan(scanID string) *FilePlan {
	o.filePlansMu.Lock()
	defer o.filePlansMu.Unlock()
	p := o.filePlans[scanID]
	delete(o.filePlans, scanID)
	return p
}

// fileResolver resolves host names for one check. Each name is looked up at
// most once per check, and every DNS question first waits its turn on the
// shared home-DNS pacer (fileDNSPacer, 15 a second), so a check never floods the
// home DNS server (Pi-hole's default limit is 1,000 a minute). The answer is
// kept for the check, so every connection to a name goes to the same home
// IPs (no rebinding between the classify step and the dial).
type fileResolver struct {
	mu    sync.Mutex
	names map[string]*fileDNSEntry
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
	return fileResolve(ctx, host) // paced and timed per question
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
var errBadPort = lookupSaid("HOPS doesn't open that port: it isn't for web pages")

// dial dials only home addresses: an IP literal must be one, and a name is
// resolved here (paced, once per check) and dialled only at its home IPs,
// pinned. A name with no home IP is refused with errOutsideHome.
func (fr *fileResolver) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if fileBadPorts[port] {
		return nil, errBadPort
	}
	var ips []netip.Addr
	if a, ok := netguard.ParseIP(host); ok {
		ips = []netip.Addr{a}
	} else if ips, err = fr.resolve(ctx, host); err != nil {
		return nil, err
	}
	var home []netip.Addr
	for _, a := range ips {
		if homeAddrIP(a) {
			home = append(home, a)
		}
	}
	if len(home) == 0 {
		if len(ips) == 0 {
			return nil, &net.DNSError{Err: "no address", Name: host, IsNotFound: true}
		}
		return nil, errOutsideHome
	}
	d := &netguard.Dialer{Lookup: func(context.Context, string) ([]netip.Addr, error) { return home, nil }}
	return d.DialContext(ctx, network, net.JoinHostPort(host, port))
}

// isHome: an IP on the home network, or a name with at least one home IP.
func (fr *fileResolver) isHome(ctx context.Context, host string) (bool, error) {
	if a, ok := netguard.ParseIP(host); ok {
		return homeAddrIP(a), nil
	}
	ips, err := fr.resolve(ctx, host)
	if err != nil {
		return false, err
	}
	for _, a := range ips {
		if homeAddrIP(a) {
			return true, nil
		}
	}
	return false, nil
}

// fileClients: the lookup's clients over the check's home-only dial.
type fileClients struct {
	fr                 *fileResolver
	follow, noRedirect *http.Client
}

func newFileClients(fr *fileResolver) fileClients {
	return fileClients{fr: fr, follow: fileFollowClient(fr.dial), noRedirect: lookupClientNoRedirectDial(fr.dial)}
}

// fileFollowClient is the file check's client for everything it fetches with
// redirects followed by the client (a page's declared icon): the same rule
// as fetch, at most fileMaxRedirects redirect, only to the same host (any
// port or scheme), http(s) only, never with credentials.
func fileFollowClient(dial dialFunc) *http.Client {
	c := lookupClientNoRedirectDial(dial)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > fileMaxRedirects {
			return lookupSaid("more than one redirect")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return lookupSaid("a redirect to a non-http(s) address was refused")
		}
		if !sameHost(via[0].URL, req.URL) {
			return lookupSaid("a redirect to another machine was refused")
		}
		req.URL.User = nil
		req.Header.Del("Authorization")
		return nil
	}
	return c
}

// fileAnswer is one address's answer.
type fileAnswer struct {
	state   string // FileCheck*
	status  int
	snap    *HTTPSnapshot
	final   *url.URL
	errText string // why, in words (no-answer, outside, a refused redirect)
	// cut: the check was stopped before this address had an answer (it is
	// "not checked", never "didn't answer").
	cut bool
}

// fileMaxRedirects: the check follows one redirect at most, and only to the
// same host (any port or scheme, so http to https works), so a LAN server
// can't send it on to another machine, such as the HOPS machine's own
// loopback. Every fetch of the check keeps this rule: the page (fetch) and
// its declared icon (fileFollowClient).
const fileMaxRedirects = 1

// fetch GETs raw within LookupTimeout, following at most fileMaxRedirects
// redirect by hand, only to the same host. ctx is the check's.
func (fc fileClients) fetch(ctx context.Context, raw string) fileAnswer {
	tctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	cur := raw
	var prev *fileAnswer
	for hop := 0; ; hop++ {
		snap, final, err := lookupFetch(tctx, fc.noRedirect, cur, LookupMaxBody)
		if err != nil {
			if ctx.Err() != nil {
				return fileAnswer{state: FileCheckNoAnswer, cut: true}
			}
			why := lookupErrorText(err)
			if errors.Is(err, errOutsideHome) {
				why = "its name now leads outside your home network, so HOPS didn't open it"
			}
			if prev != nil {
				// The address answered (a redirect); where it sends
				// visitors didn't. Its answer is the redirect.
				next, _ := url.Parse(cur)
				prev.state, prev.errText = FileCheckError, "Sends visitors to "+capText(next.Host, maxTargetLen)+", which didn't answer ("+why+")"
				return *prev
			}
			return fileAnswer{state: FileCheckNoAnswer, errText: why}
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
		if hop >= fileMaxRedirects {
			ans.state, ans.errText = FileCheckError, "Keeps sending visitors to another page (more than once)"
			return ans
		}
		home, herr := fc.fr.isHome(tctx, next.Hostname())
		if herr != nil {
			if ctx.Err() != nil {
				return fileAnswer{state: FileCheckNoAnswer, cut: true}
			}
			ans.state, ans.errText = FileCheckError, "Sends visitors to "+capText(next.Hostname(), maxTargetLen)+", which couldn't be looked up"
			return ans
		}
		if !home {
			ans.state, ans.errText = FileCheckOutside, OutsideHomeText
			return ans
		}
		if !sameHost(final, next) {
			// Still at home, but another machine: not followed. The address
			// answered; its answer is the redirect.
			ans.errText = fmt.Sprintf(otherAddressText, capText(next.Host, maxTargetLen))
			return ans
		}
		next.User, next.Fragment = nil, ""
		cur = next.String()
		prev = &ans
	}
}

// otherAddressText: a redirect to another home machine, not followed.
const otherAddressText = "Sends visitors to %s. HOPS follows a redirect only when it stays on the same name, so it didn't open that one."

// sameHost reports whether b is on a's host (any port or scheme).
func sameHost(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname())
}

// pageProblem says why an answer isn't a web page a person can open (the
// rule a scan's fallback uses, WebPageProblem), or "" when it is one. A
// redirect the check didn't follow gives its own reason (errText).
func pageProblem(a fileAnswer) string {
	if a.state == FileCheckNoAnswer {
		return a.errText
	}
	why := ""
	if a.state == FileCheckOutside {
		why = OutsideHomeText
	} else {
		why = WebPageProblem(a.snap)
	}
	if why != "" && a.errText != "" {
		return a.errText
	}
	return why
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

// fileNameOutcome is what one name's lookup gave (KeepHome's lookups, seen
// through classifyLookup), so each ignored address can say why.
type fileNameOutcome int

const (
	nameAnswered fileNameOutcome = iota + 1
	nameNoAddress
	nameFailed
)

// fileCheckNoPlanText: the check's addresses are gone (they live in memory
// only, and HOPS restarted before the check began).
const fileCheckNoPlanText = "HOPS no longer has the addresses from this file (it keeps them only while the check runs), so nothing was checked. Give it the file again on Settings › Discovery › Sites from a file."

// fileCheckRun is one check's shared state.
type fileCheckRun struct {
	o       *Orchestrator
	scanID  string
	fr      *fileResolver
	clients fileClients
	dets    []Detector
	paths   []string
	// behindNotes: each name's forwarded-to addresses, said on its row.
	behindNotes map[string][]string
	// rowHosts: the hosts that became a row (a name a proxy answers for wins
	// over the address it forwards to only when it did).
	rowHosts map[string]bool
	// noSiteName: forwarded-to addresses checked themselves because their
	// name gave no row, by host:port and by address text: that name.
	noSiteName     map[string]string
	noSiteNameText map[string]string
	// secondPass: checking the addresses whose names gave no site.
	secondPass bool

	mu      sync.Mutex
	sum     FileCheckSummary
	entries []fileGroupEntry
	saveErr bool
	done    atomic.Int64
	total   int
}

// runFileCheck is the body of a file check (runScan branches here before
// expandTargets). The caller sets the terminal state from ctx.
func (o *Orchestrator) runFileCheck(ctx context.Context, scan *Scan) {
	scanID := scan.ID
	plan := o.takeFilePlan(scanID)
	if err := o.store.SetScanState(scanID, StateRunning, ""); err != nil {
		o.progressNotSaved(scanID, "check", err)
	}
	if plan == nil {
		o.addWarning(scanID, fileCheckNoPlanText)
		if err := o.store.UpdateScanProgress(scanID, 0, 0); err != nil {
			o.progressNotSaved(scanID, "check", err)
		}
		return
	}
	fr := newFileResolver()
	run := &fileCheckRun{o: o, scanID: scanID, fr: fr, clients: newFileClients(fr), paths: plan.Paths,
		rowHosts: map[string]bool{}, noSiteName: map[string]string{}, noSiteNameText: map[string]string{}}
	run.sum.ScanID = scanID
	run.sum.Found = len(plan.Addresses) + plan.NotRead
	run.sum.NotRead = plan.NotRead
	for _, why := range []string{NotReadTooMany, NotReadNmapCap} {
		for _, h := range plan.NotReadHosts[why] {
			run.entry(FileGroupNotRead, h, why)
		}
	}
	slog.Info("discovery file check started", "component", "discovery", "scan_id", scanID, "addresses", len(plan.Addresses))

	addrs, behind, notes := splitBehind(plan.Addresses, plan.Proxies)
	run.behindNotes = notes
	kept := run.classify(ctx, addrs)
	if ctx.Err() == nil {
		var detWarnings []string
		run.dets, detWarnings = o.registry.SpecificForScan()
		for _, w := range detWarnings {
			o.addWarning(scanID, w)
		}
	}
	run.check(ctx, kept)
	// An address a name forwards to is "behind your proxy" only when that
	// name became a row. Otherwise it is checked as an address of its own,
	// saying what happened to its name: never dropped for a row that isn't there.
	var retry []FileAddress
	for _, a := range plan.Addresses {
		names, ok := behind[a]
		if !ok {
			continue
		}
		if i := slices.IndexFunc(names, func(n string) bool { return run.rowHosts[n] }); i >= 0 {
			run.sum.BehindProxy++
			run.entry(FileGroupBehind, FileAddressText(a), names[i])
			continue
		}
		name := strings.Join(names, " or ")
		retry = append(retry, a)
		run.noSiteName[hostPortKey(a)] = name
		run.noSiteNameText[FileAddressText(a)] = name
	}
	if len(retry) > 0 {
		// A second, shorter pass: its phase says so, so the progress starting
		// again from 0 isn't read as a restart.
		run.secondPass = true
		run.check(ctx, run.classify(ctx, retry))
	}
	run.saveEntries()
	run.sayOutcome(run.saveSummary(ctx))
}

// passLead leads the second pass's phase words.
func (r *fileCheckRun) passLead() string {
	if r.secondPass {
		return "Now the addresses whose names gave no site: "
	}
	return ""
}

// hostPortKey is a's host and written port.
func hostPortKey(a FileAddress) string { return a.Host + ":" + strconv.Itoa(a.Port) }

// noSiteText is said with an address checked because its name gave no row.
func noSiteText(name string) string {
	return "its name " + name + " gave no site, so HOPS checked this address instead"
}

// entry puts an address in a group, with why.
func (r *fileCheckRun) entry(group, address, reason string) {
	if name, ok := r.noSiteNameText[address]; ok && group != FileGroupPublic {
		if reason == "" {
			reason = noSiteText(name)
		} else {
			reason += " (" + noSiteText(name) + ")"
		}
	}
	r.mu.Lock()
	r.entries = append(r.entries, fileGroupEntry{group: group, FileEntry: FileEntry{Address: address, Reason: reason}})
	r.mu.Unlock()
}

// classify sorts the addresses with KeepHome and puts every one that isn't
// kept in its group, with why. Progress counts the names looked up (then
// check counts the addresses checked, from 0: each count is true on its own).
func (r *fileCheckRun) classify(ctx context.Context, addrs []FileAddress) []FileAddress {
	names := map[string]bool{}
	for _, a := range addrs {
		if _, err := netip.ParseAddr(a.Host); err != nil && !hasHomeSuffix(a.Host) {
			names[a.Host] = true
		}
	}
	r.total = min(len(names), maxFileLookupNames)
	r.o.setProgressOf(r.scanID, "names")
	if err := r.o.store.UpdateScanProgress(r.scanID, 0, r.total); err != nil {
		r.o.progressNotSaved(r.scanID, "check", err)
	}
	if len(names) > 0 {
		r.o.setPhase(r.scanID, r.passLead()+lookingUpNames(r.total))
	}

	var mu sync.Mutex
	outcome := map[string]fileNameOutcome{}
	lookup := func(lctx context.Context, name string) ([]net.IP, error) {
		got, err := fileResolve(lctx, name)
		if err == nil || ctx.Err() == nil {
			r.fr.put(name, got, err) // the check's connections use this answer
		}
		var ips []net.IP
		for _, a := range got {
			ips = append(ips, net.IP(a.Unmap().AsSlice()))
		}
		mu.Lock()
		switch {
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
	res := KeepHome(ctx, addrs, lookup)

	publicHosts := map[string]bool{}
	for _, a := range res.Ignored {
		why := ""
		if names[a.Host] {
			switch outcome[a.Host] {
			case nameFailed:
				why = LookupFailedText
			case nameNoAddress:
				why = NoAddressText
			case nameAnswered:
			default:
				why = NotLookedUpText
			}
		}
		if why != "" {
			r.sum.LookupFailed++
			r.entry(FileGroupLookup, FileAddressText(a), why)
			continue
		}
		// Not on the home network: counted, and listed by host name only
		// (its full link isn't kept).
		r.sum.Public++
		if !publicHosts[a.Host] {
			publicHosts[a.Host] = true
			r.entry(FileGroupPublic, a.Host, "")
		}
	}
	r.done.Store(int64(r.total))
	return res.Kept
}

func (r *fileCheckRun) progress(n int) {
	done := r.done.Add(int64(n))
	if err := r.o.store.UpdateScanProgress(r.scanID, int(done), r.total); err != nil {
		r.o.progressNotSaved(r.scanID, "check", err)
	}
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

// check checks the kept addresses, one site at a time, fileCheckWorkers
// sites at once. Every address ends in a row or a group.
func (r *fileCheckRun) check(ctx context.Context, kept []FileAddress) {
	r.total = len(kept)
	r.done.Store(0)
	r.o.setProgressOf(r.scanID, "addresses")
	if err := r.o.store.UpdateScanProgress(r.scanID, 0, r.total); err != nil {
		r.o.progressNotSaved(r.scanID, "check", err)
	}
	if len(kept) == 0 {
		return
	}
	r.o.setPhase(r.scanID, r.passLead()+"Checking "+counted.Words(len(kept), "address", "addresses")+" from your file…")
	sites := fileSites(kept)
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
			r.notChecked(s.addrs)
		}
	}
}

// notChecked puts addresses the check stopped before in their group.
func (r *fileCheckRun) notChecked(addrs []FileAddress) {
	for _, a := range addrs {
		r.mu.Lock()
		r.sum.NotChecked++
		r.mu.Unlock()
		r.entry(FileGroupNotChecked, FileAddressText(a), NotCheckedText)
	}
}

// fileTried is one address checked, and its answer.
type fileTried struct {
	a      FileAddress
	scheme string
	ans    fileAnswer
}

// uselessText says why a page that answered is no use as a site's link.
func uselessText(ans fileAnswer) string {
	switch ans.status {
	case http.StatusNotFound:
		return "Its page wasn't found (404)"
	case http.StatusGone:
		return "Its page is gone (410)"
	}
	return OutsideHomeText
}

// checkSite checks one site's addresses, main page first then shortest path
// first, until one answers with a page: that is the row, and the site's other
// paths are offered in its address box. When the main page is no use and no
// path of the file gives a page, the file's path words are tried there.
func (r *fileCheckRun) checkSite(ctx context.Context, s *fileSite) {
	var chosen, fallback, root *fileTried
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
			if ans = r.clients.fetch(ctx, fileURLWith(a, sc)); ans.state != FileCheckNoAnswer {
				break
			}
		}
		if ans.cut || ctx.Err() != nil && ans.state == FileCheckNoAnswer {
			break // the check stopped: "not checked", not "didn't answer"
		}
		t := &fileTried{a: a, scheme: scheme, ans: ans}
		if ans.state == FileCheckNoAnswer {
			r.mu.Lock()
			r.sum.NoAnswer++
			r.mu.Unlock()
			r.entry(FileGroupNoAnswer, FileAddressText(a), ans.errText)
			continue
		}
		useless := ans.state == FileCheckOutside || ans.status == http.StatusNotFound || ans.status == http.StatusGone
		if a.Path == "" && useless {
			root = t
		}
		if why := pageProblem(ans); why != "" {
			r.notPage(a, why)
			continue
		}
		if useless {
			if fallback == nil {
				fallback = t // a page, but not found: the row only if nothing better answers
			} else {
				r.notPage(a, uselessText(ans))
			}
			continue
		}
		chosen = t
		i++
		break
	}
	rest := s.addrs[i:]
	if chosen == nil {
		// Unchecked: the check stopped first.
		r.notChecked(rest)
		rest = nil
	}

	// alts: the other paths offered in the row's address box; checkedAlts:
	// those that were checked and answered with a page (the rest weren't
	// checked, and the page says so).
	var alts, checkedAlts []string
	pathWord := false
	if chosen == nil && root != nil && ctx.Err() == nil {
		inFile := map[string]bool{}
		for _, a := range s.addrs {
			inFile[a.Path] = true
		}
		var found []*fileTried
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
			pans := r.clients.fetch(ctx, fileURLWith(pa, root.scheme))
			if pans.cut || pageProblem(pans) != "" {
				continue
			}
			found = append(found, &fileTried{a: pa, scheme: root.scheme, ans: pans})
		}
		if len(found) > 0 {
			r.mu.Lock()
			r.sum.PathsFound += len(found)
			r.mu.Unlock()
			chosen, pathWord = found[0], true
			for _, f := range found[1:] {
				alts = append(alts, fileURLWith(f.a, f.scheme))
				checkedAlts = append(checkedAlts, fileURLWith(f.a, f.scheme))
			}
		}
	}
	if chosen == nil && fallback != nil {
		chosen, fallback = fallback, nil
	}
	if fallback != nil {
		r.notPage(fallback.a, uselessText(fallback.ans))
	}
	if chosen == nil {
		return
	}
	link := fileURLWith(chosen.a, chosen.scheme)
	for _, a := range rest {
		alts = append(alts, fileURLWith(a, chosen.scheme))
		r.mu.Lock()
		r.sum.OtherPaths++
		r.mu.Unlock()
		r.entry(FileGroupOtherPath, FileAddressText(a), OtherPathText+link)
	}
	if !pathWord {
		r.mu.Lock()
		r.sum.Rows++
		r.mu.Unlock()
	}
	r.emit(ctx, chosen, alts, checkedAlts, pathWord)
}

// notPage puts an address that answered without a page a person can open in its group.
func (r *fileCheckRun) notPage(a FileAddress, why string) {
	r.mu.Lock()
	r.sum.NotPage++
	r.mu.Unlock()
	r.entry(FileGroupNotPage, FileAddressText(a), why)
}

func (r *fileCheckRun) saveFailed(err error) {
	r.mu.Lock()
	first := !r.saveErr
	r.saveErr = true
	r.mu.Unlock()
	if first {
		slog.Error("discovery: file check couldn't save what it found", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, "HOPS couldn't save some of what this check found, so the lists below may be missing addresses. "+plainerr.LogsHaveReason+".")
	}
}

// emit writes the result row for a site: t is its link; alts the other
// paths offered in its address box (checkedAlts of them were checked);
// pathWord: found by trying a path word.
func (r *fileCheckRun) emit(ctx context.Context, t *fileTried, alts, checkedAlts []string, pathWord bool) {
	a, scheme, ans := t.a, t.scheme, t.ans
	site := fileURLWith(a, scheme)
	u, err := url.Parse(site)
	if err != nil {
		// Counted as a row already: said like any row that couldn't be saved, never missing quietly.
		slog.Error("discovery: file check couldn't build a row", "component", "discovery", "scan_id", r.scanID, "address", site, "error", err)
		r.o.addWarning(r.scanID, warnResultNotSaved)
		return
	}
	hostname := ""
	if _, err := netip.ParseAddr(a.Host); err != nil {
		hostname = a.Host
	}
	fp := map[string]interface{}{"source": fileRowSource, "httpStatus": ans.status, "state": ans.state,
		"address": FileAddressText(a)}
	if len(checkedAlts) > 0 {
		fp["pathsChecked"] = checkedAlts
	}
	if len(alts) > 0 {
		fp["paths"] = alts
	}
	if notes := r.behindNotes[a.Host]; len(notes) > 0 {
		fp["behind"] = notes
	}
	if name, ok := r.noSiteName[hostPortKey(a)]; ok {
		fp["nameNoSite"] = name
	}
	r.mu.Lock()
	r.rowHosts[a.Host] = true
	r.mu.Unlock()
	if pathWord {
		fp["pathWord"] = true
	}
	res := &Result{
		ID: newID(), ScanID: r.scanID, Host: a.Host, Hostname: hostname, Port: effectivePort(a, scheme),
		DetectorID: FileSiteDetectorID, Confidence: ConfidenceMedium, Category: CategoryOther,
		SuggestedURL: site, CurateState: CuratePending, RawFingerprint: fp,
	}
	ictx, cancel := context.WithTimeout(ctx, LookupTimeout)
	lr := LookupResult{Host: a.Host}
	favicon, hp := identifyPage(ictx, &lr, u, ans.snap, ans.final, r.clients.follow, r.clients.noRedirect, LookupDeps{Detectors: r.dets})
	cancel()
	res.SuggestedName = lr.Name
	fp["nameSource"] = lr.NameSource // Create detector seeds a title signature only from a real title
	if hp != nil {
		res.DetectorID, res.SuggestedIcon = hp.id, hp.icon
		if hp.category != "" {
			res.Category = hp.category
		}
		if hp.confidence != "" {
			res.Confidence = hp.confidence
		}
	} else if favicon != "" {
		fp["favicon_data_url"] = favicon
	}
	if err := r.o.store.InsertResult(res); err != nil {
		slog.Error("discovery: failed to persist result", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, warnResultNotSaved)
	}
}

// saveEntries keeps the groups with the check.
func (r *fileCheckRun) saveEntries() {
	r.mu.Lock()
	entries := r.entries
	r.mu.Unlock()
	if err := r.o.store.saveFileEntries(r.scanID, entries); err != nil {
		r.mu.Lock()
		r.sum.EntriesUnsaved = true // kept with the counts: the groups say why they can't list them
		r.mu.Unlock()
		r.saveFailed(err)
	}
}

// sayOutcome puts in the warnings what the results page can't say from the
// saved counts: the counts themselves when they couldn't be kept (noted
// false), and any address the counts lost (a fault, never quiet).
func (r *fileCheckRun) sayOutcome(noted bool) {
	s, id, o := r.sum, r.scanID, r.o
	if !noted {
		// Each count's verb agrees with it (review 3.6c list r4, R4-4), in the one number style (R4-5).
		o.addWarning(id, "Your file had "+counted.Words(s.Found, "address", "addresses")+": "+counted.Words(s.Rows, "became a result", "became results")+", "+
			counted.Words(s.OtherPaths, "is another path of a result", "are other paths of a result")+", "+
			counted.Words(s.BehindProxy, "is behind your proxy", "are behind your proxy")+", "+
			counted.Words(s.Public, "is a public site", "are public sites")+", "+
			counted.Text(s.LookupFailed)+" had a name HOPS couldn't look up, "+counted.Text(s.NoAnswer)+" didn't answer, "+
			counted.Text(s.NotPage)+" answered without a page, "+counted.Words(s.NotChecked, "wasn't checked", "weren't checked")+
			" and "+counted.Words(s.NotRead, "wasn't read", "weren't read")+".")
	}
	if lost := s.Found - s.Accounted(); lost != 0 {
		slog.Error("discovery: file check counts don't add up", "component", "discovery", "scan_id", id, "found", s.Found, "accounted", s.Accounted())
		o.addWarning(id, fmt.Sprintf("HOPS lost count of %s from your file, so the groups below don't add up. "+plainerr.LogsHaveReason+".", counted.Words(max(lost, -lost), "address", "addresses")))
	}
}

// saveSummary keeps the check's counts with it, and why it stopped early. It
// reports whether they were kept.
func (r *fileCheckRun) saveSummary(ctx context.Context) bool {
	if ctx.Err() != nil {
		maxMinutes := 30
		if r.o.settings != nil {
			if m := r.o.settings.Int(settings.KeyDiscoveryMaxScanMinutes); m > 0 {
				maxMinutes = m
			}
		}
		_, why := r.o.scanEnd(ctx, maxMinutes)
		if why == "" {
			why = "the check was cancelled"
		}
		r.sum.Stopped = why
	}
	noted := true
	if err := r.o.store.saveFileCheckNotesSummary(r.sum); err != nil {
		slog.Error("discovery: file check couldn't keep its counts with it", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, fileCheckCountsNotKept)
		noted = false
	}
	slog.Info("discovery file check finished", "component", "discovery", "scan_id", r.scanID,
		"found", r.sum.Found, "rows", r.sum.Rows, "no_answer", r.sum.NoAnswer)
	return noted
}

// fileCheckCountsNotKept: the check's counts couldn't be kept with it (what
// it found is then said in the warnings).
const fileCheckCountsNotKept = "HOPS couldn't save this check's counts, so this page can't show its groups. " + plainerr.LogsHaveReason + "."

// AddWarning adds a warning to a scan's results page (the API's own
// problems with a scan it started, said where the scan's are).
func (o *Orchestrator) AddWarning(scanID, msg string) { o.addWarning(scanID, msg) }

// lookingUpNames is the progress line while the check looks up n names, agreeing with n, in the one number style
// (review 3.6c list r5, R5-5).
func lookingUpNames(n int) string {
	if n == 1 {
		return "Looking up 1 name to see whether it is on your home network…"
	}
	return "Looking up " + counted.Text(n) + " names to see which are on your home network…"
}
