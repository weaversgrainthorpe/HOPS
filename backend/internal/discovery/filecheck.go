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
	"sync"
	"sync/atomic"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// fileResolve resolves a host name for the file check: KeepHome's lookups,
// redirect checks and every dial. A var so tests use fake DNS.
var fileResolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Fixed internal limits of the file check (not settings).
const (
	fileCheckWorkers     = 8  // addresses checked at once (Pi Zero friendly)
	maxFilePathTries     = 10 // path words tried on one address whose main page is no use
	maxFileCheckWarnings = 20 // "didn't answer" lines listed one by one
)

// errOutsideHome: a connection the file check refused because the address
// is not on the home network.
var errOutsideHome = errors.New("not on your home network")

// SubmitFileCheck runs a file check (a scan created with IntensityFile, after
// Reserve) with the path-like words of the uploaded file, kept in memory for
// this scan only.
func (o *Orchestrator) SubmitFileCheck(scanID string, paths []string) {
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

func (o *Orchestrator) takeFilePaths(scanID string) []string {
	o.filePathsMu.Lock()
	defer o.filePathsMu.Unlock()
	p := o.filePaths[scanID]
	delete(o.filePaths, scanID)
	return p
}

// homeDial dials only home addresses: an IP literal must be one, and a name
// is resolved here and dialled only at its home IPs (pinned, so a second
// answer can't send the connection elsewhere). A name with no home IP is
// refused with errOutsideHome.
func homeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if a, ok := netguard.ParseIP(host); ok {
		ips = []netip.Addr{a}
	} else if ips, err = fileResolve(ctx, host); err != nil {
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

// fileClients: the lookup's clients over homeDial.
type fileClients struct {
	follow, noRedirect *http.Client
}

func newFileClients() fileClients {
	return fileClients{follow: lookupClientDial(homeDial), noRedirect: lookupClientNoRedirectDial(homeDial)}
}

// fileAnswer is one address's answer.
type fileAnswer struct {
	state   string // FileCheck*
	status  int
	snap    *HTTPSnapshot
	final   *url.URL
	errText string // why, in words (no-answer, outside, a refused redirect)
}

// isHomeHost: an IP on the home network, or a name with at least one home IP.
func isHomeHost(ctx context.Context, host string) (bool, error) {
	if a, ok := netguard.ParseIP(host); ok {
		return homeAddrIP(a), nil
	}
	ips, err := fileResolve(ctx, host)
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

// fetch GETs raw within LookupTimeout, following at most LookupMaxRedirects
// redirects by hand, each only to a home address.
func (fc fileClients) fetch(ctx context.Context, raw string) fileAnswer {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	cur := raw
	for hop := 0; ; hop++ {
		snap, final, err := lookupFetch(ctx, fc.noRedirect, cur, LookupMaxBody)
		if err != nil {
			if errors.Is(err, errOutsideHome) {
				return fileAnswer{state: FileCheckNoAnswer, errText: "its name now leads outside your home network, so HOPS didn't open it"}
			}
			return fileAnswer{state: FileCheckNoAnswer, errText: lookupErrorText(err)}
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
		if hop >= LookupMaxRedirects {
			ans.state, ans.errText = FileCheckError, fmt.Sprintf("Sends visitors round in circles (more than %d redirects)", LookupMaxRedirects)
			return ans
		}
		home, herr := isHomeHost(ctx, next.Hostname())
		if herr != nil {
			ans.state, ans.errText = FileCheckError, "Sends visitors to "+next.Hostname()+", which couldn't be looked up"
			return ans
		}
		if !home {
			ans.state, ans.errText = FileCheckOutside, OutsideHomeText
			return ans
		}
		next.User, next.Fragment = nil, ""
		cur = next.String()
	}
}

// usefulPage: answered properly (not "not found", not sent elsewhere).
func usefulPage(a fileAnswer) bool {
	return a.state == FileCheckAnswered || a.state == FileCheckError && (a.status == 401 || a.status == 403)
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
	clients fileClients
	dets    []Detector
	paths   []string
	// keptSet: every kept address (a path word already kept is not tried again).
	keptSet map[FileAddress]bool
	// pathOrigins: origins that have a kept address with a path (a main page
	// that is no use there gives no row of its own).
	pathOrigins map[string]bool

	mu      sync.Mutex
	sum     FileCheckSummary
	noWarn  int
	saveErr bool
	done    atomic.Int64
	total   int
}

// runFileCheck is the body of a file check (runScan branches here before
// expandTargets). The caller sets the terminal state from ctx.
func (o *Orchestrator) runFileCheck(ctx context.Context, scan *Scan) {
	scanID := scan.ID
	paths := o.takeFilePaths(scanID)
	if err := o.store.SetScanState(scanID, StateRunning, ""); err != nil {
		slog.Error("discovery: failed to mark scan running", "component", "discovery", "scan_id", scanID, "error", err)
	}
	o.setPhase(scanID, "Reading the remembered addresses…")
	sites, err := o.store.FileSites()
	if err != nil {
		slog.Error("discovery: file check couldn't read the remembered addresses", "component", "discovery", "scan_id", scanID, "error", err)
		o.addWarning(scanID, "HOPS couldn't read the remembered addresses, so nothing was checked. Details are in Settings › Logs.")
		_ = o.store.UpdateScanProgress(scanID, 0, 0)
		return
	}
	run := &fileCheckRun{o: o, scanID: scanID, clients: newFileClients(), paths: paths,
		keptSet: map[FileAddress]bool{}, pathOrigins: map[string]bool{}}
	run.sum.ScanID = scanID
	if len(sites) == 0 {
		o.addWarning(scanID, "There are no remembered addresses to check. Upload a file first.")
		_ = o.store.UpdateScanProgress(scanID, 0, 0)
		run.saveSummary(ctx)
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
	} else {
		run.sum.NotChecked = len(kept)
	}
	run.sayOutcome(ctx)
	run.saveSummary(ctx)
}

// classify sorts every remembered address with KeepHome and stores why each
// one is kept or ignored. Progress counts the names looked up.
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
	_ = r.o.store.UpdateScanProgress(r.scanID, 0, r.total)
	if len(names) > 0 {
		r.o.setPhase(r.scanID, fmt.Sprintf("Looking up %d names to see which are on your home network…", r.total))
	}

	var mu sync.Mutex
	outcome := map[string]fileNameOutcome{}
	lookup := func(lctx context.Context, name string) ([]net.IP, error) {
		addrs, err := fileResolve(lctx, name)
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
	}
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
		switch st {
		case FileStateLookupFail:
			r.sum.LookupFailed++
		case FileStateNoAddress:
			r.sum.NoAddress++
		case FileStateNotLookedUp:
			r.sum.NotLookedUp++
		default:
			r.sum.Public++
		}
	}
	r.sum.Kept = len(res.Kept)
	if err := r.o.store.setFileStates(states); err != nil {
		slog.Error("discovery: file check couldn't save which addresses are kept", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, "HOPS couldn't save which addresses are on your home network; the list in Settings › Discovery may be out of date. Details are in Settings › Logs.")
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
	r.total += len(kept)
	_ = r.o.store.UpdateScanProgress(r.scanID, int(r.done.Load()), r.total)
	if len(kept) == 0 {
		return
	}
	r.o.setPhase(r.scanID, fmt.Sprintf("Checking %d addresses from your file…", len(kept)))
	jobs := make(chan FileAddress)
	var wg sync.WaitGroup
	var checked atomic.Int64
	for range min(fileCheckWorkers, len(kept)) {
		wg.Go(func() {
			for a := range jobs {
				r.checkOne(ctx, a)
				checked.Add(1)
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
	r.mu.Lock()
	r.sum.NotChecked = len(kept) - int(checked.Load())
	r.mu.Unlock()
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
	if ctx.Err() != nil && ans.state == FileCheckNoAnswer {
		return // the check stopped: not "didn't answer"
	}
	r.record(a, ans)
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
			if !usefulPage(pans) {
				continue
			}
			if _, err := r.o.store.addFoundPath(pa); err != nil {
				r.saveFailed(err)
			}
			r.record(pa, pans)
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
	r.emit(ctx, a, scheme, ans)
}

// record stores an address's answer and counts it.
func (r *fileCheckRun) record(a FileAddress, ans fileAnswer) {
	answered := ""
	if ans.final != nil {
		answered = ans.final.String()
	}
	if err := r.o.store.recordFileCheck(a, ans.state, ans.status, answered, ans.errText); err != nil {
		r.saveFailed(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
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
	fp := map[string]interface{}{"source": fileRowSource, "httpStatus": ans.status, "state": ans.state}
	res := &Result{
		ID: newID(), ScanID: r.scanID, Host: a.Host, Hostname: hostname, Port: effectivePort(a, scheme),
		DetectorID: FileSiteDetectorID, Confidence: ConfidenceMedium, Category: CategoryOther,
		SuggestedURL: site, CurateState: CuratePending, RawFingerprint: fp,
	}
	if ans.errText != "" {
		fp["error"] = ans.errText
		res.SuggestedDesc = ans.errText
	}
	if ans.state == FileCheckOutside || ans.snap == nil {
		res.SuggestedName, _, _ = TileName(NameInputs{Host: a.Host})
	} else {
		ictx, cancel := context.WithTimeout(ctx, LookupTimeout)
		lr := LookupResult{Host: a.Host}
		favicon, hp := identifyPage(ictx, &lr, u, ans.snap, ans.final, r.clients.follow, r.clients.noRedirect, LookupDeps{Detectors: r.dets})
		cancel()
		res.SuggestedName = lr.Name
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
		} else if lr.IconProblem != "" {
			fp["favicon_failed"] = true
		}
	}
	if err := r.o.store.InsertResult(res); err != nil {
		slog.Error("discovery: failed to persist result", "component", "discovery", "scan_id", r.scanID, "error", err)
		r.o.addWarning(r.scanID, "HOPS couldn't save some of the sites it found. Details are in Settings › Logs.")
	}
}

// sayOutcome puts what was not checked, and why, in the scan's warnings.
func (r *fileCheckRun) sayOutcome(ctx context.Context) {
	s, id, o := r.sum, r.scanID, r.o
	if s.LookupFailed > 0 {
		o.addWarning(id, plural(s.LookupFailed, "address wasn't", "addresses weren't")+" checked: HOPS couldn't look up their names, so it couldn't tell whether they're on your home network.")
	}
	if s.NoAddress > 0 {
		o.addWarning(id, plural(s.NoAddress, "address wasn't", "addresses weren't")+" checked: their names have no address in DNS.")
	}
	if s.NotLookedUp > 0 {
		o.addWarning(id, plural(s.NotLookedUp, "address wasn't", "addresses weren't")+fmt.Sprintf(" checked: their names weren't looked up (HOPS looks up at most %d names in one check, or the check stopped).", maxFileLookupNames))
	}
	if ctx.Err() == nil && s.Kept == 0 {
		o.addWarning(id, "None of the remembered addresses is on your home network, so nothing was checked.")
	}
	if s.NotChecked > 0 {
		o.addWarning(id, plural(s.NotChecked, "address", "addresses")+" on your home network weren't checked because the check stopped.")
	}
	if r.noWarn > maxFileCheckWarnings {
		o.addWarning(id, plural(r.noWarn-maxFileCheckWarnings, "more address", "more addresses")+" didn't answer.")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// saveSummary stores the check's counts, and why it stopped early.
func (r *fileCheckRun) saveSummary(ctx context.Context) {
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
		r.o.addWarning(r.scanID, "HOPS couldn't save this check's summary, so Settings › Discovery may show an older one. Details are in Settings › Logs.")
	}
	slog.Info("discovery file check finished", "component", "discovery", "scan_id", r.scanID,
		"kept", r.sum.Kept, "answered", r.sum.Answered, "errors", r.sum.Errors, "no_answer", r.sum.NoAnswer)
}
