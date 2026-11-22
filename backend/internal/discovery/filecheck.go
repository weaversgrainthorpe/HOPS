package discovery

// The "From your file" check (Part 3): a scan of its own kind (intensity
// IntensityFile, cidr FileScanCIDR) over the remembered addresses.
//
//  1. Classify every remembered address with KeepHome (names looked up on
//     the home DNS server, paced): kept, or ignored with why (public, lookup
//     failed, no address, not looked up). Stored per address.
//  2. Check each kept one with the lookup's safety rules, never leaving the
//     home network: every connection goes to a home IP that this check
//     resolved itself (pinned), and a redirect to anywhere else is not
//     followed ("Sends visitors outside your home network"). Any address that
//     answered, also with an error code, becomes a result row; one that
//     didn't answer is said in the scan's warnings and stored as no-answer.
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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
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
	fileCheckWorkers     = 8  // addresses checked at once (Pi Zero friendly)
	maxFilePathTries     = 10 // path words tried on one address whose main page is no use
	maxFileCheckWarnings = 20 // "didn't answer" lines listed one by one
)

// publicNotTidiedText: public addresses were deleted, but their old copies
// may stay in the database's write-ahead log for a while.
const publicNotTidiedText = "HOPS deleted the addresses that aren't on your home network, but an older copy may stay in HOPS's data folder until HOPS restarts. Restart HOPS to clear it now. Details are in Settings › Logs."

// errOutsideHome: a connection the file check refused because the address
// is not on the home network.
var errOutsideHome = errors.New("not on your home network")

// SubmitFileCheck runs a file check (a scan created with IntensityFile, after
// Reserve) with the path-like words of the uploaded file, kept in memory for
// this scan only.
func (o *Orchestrator) SubmitFileCheck(scanID string, paths []string, fileAddrs []FileAddress) {
	if len(fileAddrs) > 0 {
		set := make(map[FileAddress]bool, len(fileAddrs))
		for _, a := range fileAddrs {
			set[a] = true
		}
		o.filePathsMu.Lock()
		if o.fileAddrs == nil {
			o.fileAddrs = map[string]map[FileAddress]bool{}
		}
		o.fileAddrs[scanID] = set
		o.filePathsMu.Unlock()
	}
	if len(paths) > 0 {
		o.filePathsMu.Lock()
		if o.filePaths == nil {
			o.filePaths = map[string][]string{}
		}
		o.filePaths[scanID] = paths
		o.filePathsMu.Unlock()
	}
	o.Submit(scanID)
}

// takeFileAddrs: the addresses of the file that started this check (none on Check again).
func (o *Orchestrator) takeFileAddrs(scanID string) map[FileAddress]bool {
	o.filePathsMu.Lock()
	defer o.filePathsMu.Unlock()
	a := o.fileAddrs[scanID]
	delete(o.fileAddrs, scanID)
	return a
}

func (o *Orchestrator) takeFilePaths(scanID string) []string {
	o.filePathsMu.Lock()
	defer o.filePathsMu.Unlock()
	p := o.filePaths[scanID]
	delete(o.filePaths, scanID)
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

func originKey(a FileAddress, scheme string) string {
	return scheme + "://" + net.JoinHostPort(a.Host, strconv.Itoa(effectivePort(a, scheme)))
}

// fileNameOutcome is what one name's lookup gave (KeepHome's lookups, seen
// through classifyLookup), so each ignored address can say why.
type fileNameOutcome int

const (
	nameAnswered fileNameOutcome = iota + 1
	nameNoAddress
	nameFailed
)

// fileCheckRun is one check's shared state.
type fileCheckRun struct {
	o       *Orchestrator
	scanID  string
	fr      *fileResolver
	clients fileClients
	dets    []Detector
	paths   []string
	// fileAddrs: the addresses of the file that started this check (nil on Check again).
	fileAddrs map[FileAddress]bool
	// keptSet: every kept address (a path word already kept is not tried again).
	keptSet map[FileAddress]bool
	// pathOrigins: origins that have a kept address with a path (a main page
	// that is no use there gives no row of its own).
	pathOrigins map[string]bool

	mu       sync.Mutex
	sum      FileCheckSummary
	recorded map[FileAddress]bool // kept addresses with this check's answer
	noWarn   int
	saveErr  bool
	done     atomic.Int64
	total    int
}

// runFileCheck is the body of a file check (runScan branches here before
// expandTargets). The caller sets the terminal state from ctx.
func (o *Orchestrator) runFileCheck(ctx context.Context, scan *Scan) {
	scanID := scan.ID
	paths := o.takeFilePaths(scanID)
	fileAddrs := o.takeFileAddrs(scanID)
	if err := o.store.SetScanState(scanID, StateRunning, ""); err != nil {
		slog.Error("discovery: failed to mark scan running", "component", "discovery", "scan_id", scanID, "error", err)
	}
	// Old answers out first: if this check doesn't finish, nothing from the
	// last one is shown as its result.
	if err := o.store.BeginFileCheck(scanID); err != nil {
		slog.Error("discovery: file check couldn't clear the last check", "component", "discovery", "scan_id", scanID, "error", err)
		o.addWarning(scanID, "HOPS couldn't clear the last check's answers, so it didn't check again. Details are in Settings › Logs.")
		_ = o.store.UpdateScanProgress(scanID, 0, 0)
		return
	}
	o.setPhase(scanID, "Reading the remembered addresses…")
	sites, err := o.store.FileSites()
	if err != nil {
		slog.Error("discovery: file check couldn't read the remembered addresses", "component", "discovery", "scan_id", scanID, "error", err)
		o.addWarning(scanID, "HOPS couldn't read the remembered addresses, so nothing was checked. Details are in Settings › Logs.")
		_ = o.store.UpdateScanProgress(scanID, 0, 0)
		return
	}
	fr := newFileResolver()
	run := &fileCheckRun{o: o, scanID: scanID, fr: fr, clients: newFileClients(fr), paths: paths, fileAddrs: fileAddrs,
		keptSet: map[FileAddress]bool{}, pathOrigins: map[string]bool{}, recorded: map[FileAddress]bool{}}
	run.sum.ScanID = scanID
	if len(sites) == 0 {
		o.addWarning(scanID, "There are no remembered addresses to check. Upload a file first.")
		_ = o.store.UpdateScanProgress(scanID, 0, 0)
		run.sayOutcome(ctx, run.saveSummary(ctx))
		return
	}
	slog.Info("discovery file check started", "component", "discovery", "scan_id", scanID, "addresses", len(sites))

	kept := run.classify(ctx, sites)
	if ctx.Err() == nil {
		var detWarnings []string
		run.dets, detWarnings = o.registry.SpecificForScan()
		for _, w := range detWarnings {
			o.addWarning(scanID, w)
		}
		run.check(ctx, kept)
	}
	run.markUnfinished(kept)
	run.sayOutcome(ctx, run.saveSummary(ctx))
}

// classify sorts every remembered address with KeepHome and stores why each
// one is kept or ignored. Progress counts the names looked up (then check
// counts the addresses checked, from 0: each count is true on its own).
func (r *fileCheckRun) classify(ctx context.Context, sites []FileSite) []FileAddress {
	addrs := make([]FileAddress, len(sites))
	names := map[string]bool{}
	for i, s := range sites {
		addrs[i] = s.address()
		if _, err := netip.ParseAddr(s.Host); err != nil && !hasHomeSuffix(s.Host) {
			names[s.Host] = true
		}
	}
	r.total = min(len(names), maxFileLookupNames)
	r.o.setProgressOf(r.scanID, "names")
	_ = r.o.store.UpdateScanProgress(r.scanID, 0, r.total)
	if len(names) > 0 {
		r.o.setPhase(r.scanID, fmt.Sprintf("Looking up %d names to see which are on your home network…", r.total))
	}

	var mu sync.Mutex
	outcome := map[string]fileNameOutcome{}
	lookup := func(lctx context.Context, name string) ([]net.IP, error) {
		addrs, err := fileResolve(lctx, name)
		if err == nil || ctx.Err() == nil {
			r.fr.put(name, addrs, err) // the check's connections use this answer
		}
		var ips []net.IP
		for _, a := range addrs {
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
		r.progress()
		return ips, err
	}
	res := KeepHome(ctx, addrs, lookup)

	states := make(map[FileAddress]string, len(addrs))
	for _, a := range res.Kept {
		states[a] = FileStateKept
		r.keptSet[a] = true
		if r.fileAddrs[a] {
			r.sum.KeptFromFile++
		}
	}
	// A failed name is one row in the remembered list (its ports and paths
	// are dropped), so it is counted once: by name.
	failedNames, fileFailedNames, fileFailedAddrs := map[string]bool{}, map[string]bool{}, 0
	for _, a := range res.Ignored {
		st := FileStatePublic
		if names[a.Host] {
			switch outcome[a.Host] {
			case nameFailed:
				st = FileStateLookupFail
			case nameNoAddress:
				st = FileStateNoAddress
			case nameAnswered:
			default:
				st = FileStateNotLookedUp
			}
		}
		states[a] = st
		fromFile := r.fileAddrs[a]
		switch st {
		case FileStateLookupFail:
			failedNames[a.Host] = true
			if fromFile {
				fileFailedNames[a.Host] = true
				fileFailedAddrs++
			}
		case FileStateNoAddress:
			r.sum.NoAddress++
			if fromFile {
				r.sum.FileNoAddress++
			}
		case FileStateNotLookedUp:
			r.sum.NotLookedUp++
			if fromFile {
				r.sum.FileNotLookedUp++
			}
		default:
			r.sum.Public++
			if fromFile {
				r.sum.FilePublic++
			}
		}
	}
	r.sum.FileKnown = true
	r.sum.LookupFailed = len(failedNames)
	r.sum.FileLookupFailed = len(fileFailedNames)
	r.sum.FileSameName = fileFailedAddrs - len(fileFailedNames)
	r.sum.Kept = len(res.Kept)
	if err := r.o.store.setFileStates(states); JournalNotTidied(err) {
		slog.Error("discovery: file check couldn't tidy the database journal after deleting public addresses", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, publicNotTidiedText)
	} else if err != nil {
		slog.Error("discovery: file check couldn't save which addresses are kept", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, "HOPS couldn't save which addresses are on your home network; the list in Settings › Discovery › Sites from a file may be out of date. Details are in Settings › Logs.")
	}
	for a := range r.keptSet {
		if a.Path != "" {
			for _, scheme := range schemesFor(a) {
				r.pathOrigins[originKey(a, scheme)] = true
			}
		}
	}
	r.done.Store(int64(r.total))
	return res.Kept
}

func (r *fileCheckRun) progress() {
	n := r.done.Add(1)
	if err := r.o.store.UpdateScanProgress(r.scanID, int(n), r.total); err != nil {
		slog.Debug("discovery: progress update failed", "component", "discovery", "scan_id", r.scanID, "error", err)
	}
}

// schemesFor: the written scheme, else https then http.
func schemesFor(a FileAddress) []string {
	if a.Scheme != "" {
		return []string{a.Scheme}
	}
	return []string{"https", "http"}
}

// check checks the kept addresses, fileCheckWorkers at a time.
func (r *fileCheckRun) check(ctx context.Context, kept []FileAddress) {
	r.total = len(kept)
	r.done.Store(0)
	r.o.setProgressOf(r.scanID, "addresses")
	_ = r.o.store.UpdateScanProgress(r.scanID, 0, r.total)
	if len(kept) == 0 {
		return
	}
	r.o.setPhase(r.scanID, fmt.Sprintf("Checking %d addresses from your file…", len(kept)))
	jobs := make(chan FileAddress)
	var wg sync.WaitGroup
	for range min(fileCheckWorkers, len(kept)) {
		wg.Go(func() {
			for a := range jobs {
				r.checkOne(ctx, a)
				r.progress()
			}
		})
	}
feed:
	for _, a := range kept {
		select {
		case jobs <- a:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
}

// markUnfinished records every kept address this check gave no answer
// ("not checked (the check was stopped)"), so the counts add up and no
// address is left without a stated state.
func (r *fileCheckRun) markUnfinished(kept []FileAddress) {
	var left []FileAddress
	r.mu.Lock()
	for _, a := range kept {
		if !r.recorded[a] {
			left = append(left, a)
		}
	}
	r.sum.NotChecked = len(left)
	r.mu.Unlock()
	if err := r.o.store.markFileNotChecked(left); err != nil {
		r.saveFailed(err)
	}
}

// checkOne checks one kept address: https then http when no scheme was
// written; on a main page that is no use, the file's path words.
func (r *fileCheckRun) checkOne(ctx context.Context, a FileAddress) {
	if ctx.Err() != nil {
		return
	}
	var ans fileAnswer
	scheme := ""
	for _, sc := range schemesFor(a) {
		scheme = sc
		if ans = r.clients.fetch(ctx, fileURLWith(a, sc)); ans.state != FileCheckNoAnswer {
			break
		}
	}
	if ans.cut || ctx.Err() != nil && ans.state == FileCheckNoAnswer {
		return // the check stopped: "not checked", not "didn't answer"
	}
	r.record(a, ans, true)
	if ans.state == FileCheckNoAnswer {
		r.noAnswer(a, ans)
		return
	}

	useless := ans.state == FileCheckOutside || ans.status == http.StatusNotFound || ans.status == http.StatusGone
	found := 0
	if a.Path == "" && useless {
		tries := 0
		for _, p := range r.paths {
			if tries >= maxFilePathTries || ctx.Err() != nil {
				break
			}
			pa := FileAddress{Scheme: scheme, Host: a.Host, Port: a.Port, Path: p + "/"}
			if r.keptSet[pa] {
				continue // remembered already: checked on its own
			}
			tries++
			pans := r.clients.fetch(ctx, fileURLWith(pa, scheme))
			if pans.cut || pageProblem(pans) != "" {
				continue
			}
			kept, err := r.o.store.addFoundPath(a, pa)
			if err != nil {
				r.saveFailed(err)
			} else if !kept {
				r.mu.Lock()
				r.sum.PathsNotKept++
				r.mu.Unlock()
			}
			r.record(pa, pans, false)
			r.emit(ctx, pa, scheme, pans)
			found++
		}
	}
	r.mu.Lock()
	r.sum.PathsFound += found
	r.mu.Unlock()
	if useless && (found > 0 || r.pathOrigins[originKey(a, scheme)]) {
		return // its sites are the paths: the main page gives no row
	}
	if why := pageProblem(ans); why != "" {
		// Answered, but not with a web page a person can open: no row, and
		// Diagnostics says why (Task 114).
		r.leaveOut(a, scheme, why)
		return
	}
	r.emit(ctx, a, scheme, ans)
}

// leaveOut records an address that answered without a web page.
func (r *fileCheckRun) leaveOut(a FileAddress, scheme, why string) {
	hostname := ""
	if _, err := netip.ParseAddr(a.Host); err != nil {
		hostname = a.Host
	}
	r.o.leaveOut(r.scanID, &LeftOut{ScanID: r.scanID, Host: a.Host, Hostname: hostname,
		Port: effectivePort(a, scheme), URL: fileURLWith(a, scheme), Reason: why})
}

// record stores an address's answer, and counts it among the kept
// addresses' answers when count (a path found is counted in PathsFound).
func (r *fileCheckRun) record(a FileAddress, ans fileAnswer, count bool) {
	answered := ""
	if ans.final != nil {
		// Where it answered, without the part after "?" (a redirect's
		// query may carry a token): never stored (Task 113, 114).
		at := *ans.final
		at.RawQuery, at.ForceQuery, at.User, at.Fragment = "", false, nil, ""
		answered = at.String()
	}
	if err := r.o.store.recordFileCheck(a, ans.state, ans.status, answered, ans.errText); err != nil {
		r.saveFailed(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !count {
		return
	}
	r.recorded[a] = true
	switch ans.state {
	case FileCheckAnswered:
		r.sum.Answered++
	case FileCheckError:
		r.sum.Errors++
	case FileCheckOutside:
		r.sum.Outside++
	case FileCheckNoAnswer:
		r.sum.NoAnswer++
	}
}

func (r *fileCheckRun) saveFailed(err error) {
	r.mu.Lock()
	first := !r.saveErr
	r.saveErr = true
	r.mu.Unlock()
	if first {
		slog.Error("discovery: file check couldn't save an answer", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, "HOPS couldn't save some answers, so the remembered list may show old ones. Details are in Settings › Logs.")
	}
}

// noAnswer lists an address that didn't answer (the first ones by name).
func (r *fileCheckRun) noAnswer(a FileAddress, ans fileAnswer) {
	r.mu.Lock()
	r.noWarn++
	n := r.noWarn
	r.mu.Unlock()
	if n <= maxFileCheckWarnings {
		r.o.addWarning(r.scanID, fmt.Sprintf("%s didn't answer (%s).", FileAddressText(a), ans.errText))
	}
}

// emit writes the result row for an address that answered.
func (r *fileCheckRun) emit(ctx context.Context, a FileAddress, scheme string, ans fileAnswer) {
	site := fileURLWith(a, scheme)
	u, err := url.Parse(site)
	if err != nil {
		return
	}
	hostname := ""
	if _, err := netip.ParseAddr(a.Host); err != nil {
		hostname = a.Host
	}
	fp := map[string]interface{}{"source": fileRowSource, "httpStatus": ans.status, "state": ans.state,
		"address": FileAddressText(a)}
	res := &Result{
		ID: newID(), ScanID: r.scanID, Host: a.Host, Hostname: hostname, Port: effectivePort(a, scheme),
		DetectorID: FileSiteDetectorID, Confidence: ConfidenceMedium, Category: CategoryOther,
		SuggestedURL: site, CurateState: CuratePending, RawFingerprint: fp,
	}
	// Only a page is a row (pageProblem is ""), so the answer always has a
	// page and no failure text.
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

// sayOutcome puts what went wrong in the scan's warnings. The counts (the
// addresses skipped, not checked because the check stopped, or found on a
// path but not remembered) are said by the results page from the check's
// saved counts (Task 126: the skipped ones in a note that links to
// Diagnostics); only when those counts couldn't be kept (noted false) are
// they said here, so nothing goes unsaid.
func (r *fileCheckRun) sayOutcome(ctx context.Context, noted bool) {
	s, id, o := r.sum, r.scanID, r.o
	if !noted {
		r.saySkipped(ctx)
		if s.NotChecked > 0 {
			o.addWarning(id, plural(s.NotChecked, "address", "addresses")+" on your home network weren't checked because the check stopped.")
		}
		if s.PathsNotKept > 0 {
			o.addWarning(id, plural(s.PathsNotKept, "site", "sites")+fmt.Sprintf(" found on a path weren't remembered: HOPS remembers at most %d addresses. To start again, click Forget these on Settings › Discovery › Sites from a file.", maxFileSites))
		}
	}
	if r.noWarn > maxFileCheckWarnings {
		o.addWarning(id, plural(r.noWarn-maxFileCheckWarnings, "more address", "more addresses")+" didn't answer.")
	}
}

// saySkipped says in the warnings which addresses weren't checked, and why.
func (r *fileCheckRun) saySkipped(ctx context.Context) {
	s, id, o := r.sum, r.scanID, r.o
	if s.Public > 0 {
		o.addWarning(id, plural(s.Public, "address wasn't", "addresses weren't")+" checked: they aren't on your home network.")
	}
	if s.LookupFailed > 0 {
		o.addWarning(id, plural(s.LookupFailed, "name couldn't be looked up, so its addresses weren't", "names couldn't be looked up, so their addresses weren't")+" checked: HOPS couldn't tell whether they're on your home network.")
	}
	if s.NoAddress > 0 {
		o.addWarning(id, plural(s.NoAddress, "address wasn't", "addresses weren't")+" checked: their names don't lead to any address.")
	}
	if s.NotLookedUp > 0 {
		o.addWarning(id, plural(s.NotLookedUp, "address wasn't", "addresses weren't")+fmt.Sprintf(" checked: their names weren't looked up (HOPS looks up at most %d names in one check, or the check stopped).", maxFileLookupNames))
	}
	if ctx.Err() == nil && s.Kept == 0 {
		o.addWarning(id, "None of the addresses from your file is on your home network, so nothing was checked.")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// saveSummary stores the check's counts, and why it stopped early: as the
// last check's (Sites from a file) and with the check itself (its results
// page). It reports whether the check's own copy was kept.
func (r *fileCheckRun) saveSummary(ctx context.Context) bool {
	if ctx.Err() != nil {
		maxMinutes := 30
		if r.o.settings != nil {
			if m := r.o.settings.GetInt(settings.KeyDiscoveryMaxScanMinutes); m > 0 {
				maxMinutes = m
			}
		}
		_, why := r.o.scanEnd(ctx, maxMinutes)
		if why == "" {
			why = "the check was cancelled"
		}
		r.sum.Stopped = why
	}
	if err := r.o.store.saveFileCheckSummary(r.sum); err != nil {
		slog.Error("discovery: file check couldn't save its summary", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, "HOPS couldn't save this check's summary, so Settings › Discovery › Sites from a file may show an older one. Details are in Settings › Logs.")
	}
	noted := true
	if err := r.o.store.saveFileCheckNotesSummary(r.sum); err != nil {
		slog.Error("discovery: file check couldn't keep its counts with it", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, fileCheckCountsNotKept)
		noted = false
	}
	slog.Info("discovery file check finished", "component", "discovery", "scan_id", r.scanID,
		"kept", r.sum.Kept, "answered", r.sum.Answered, "errors", r.sum.Errors, "no_answer", r.sum.NoAnswer)
	return noted
}

// fileCheckCountsNotKept: the check's counts couldn't be kept with it, so its
// results page can't say how many were checked (what was skipped, and why, is
// then said in the warnings).
const fileCheckCountsNotKept = "HOPS couldn't save this check's counts, so this page can't say how many addresses it checked. Details are in Settings › Logs."

// AddWarning adds a warning to a scan's results page (the API's own
// problems with a scan it started, said where the scan's are).
func (o *Orchestrator) AddWarning(scanID, msg string) { o.addWarning(scanID, msg) }
