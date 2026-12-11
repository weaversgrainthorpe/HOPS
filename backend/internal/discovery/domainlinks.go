package discovery

// Your domain (Task 138, design/specs/2026-11-23-your-domain-links-design.md).
//
// When a network scan is started with Your domain (typed on Settings › Discovery › New scan,
// Task 140; the scan keeps it in scans.domain_links), it tries, for
// each row whose address has a name (its reverse-DNS name), the link
// https://<the name's first part>.<your domain>/. HOPS uses that link only
// when it answers AND the same detector (the same app) matches there as on
// the address and port; otherwise the address link stays. Every row with a
// link to try says what happened (DomainCheck), so nothing is silent.
//
// Per address, never across addresses: an address can only get its OWN
// name, and a name that two addresses share is never used for either, so
// two machines running the same app are never merged (why the old
// home-domain guessing was removed in Task 110).
//
// The link is checked by the file check's rules (filecheck.go): the name is
// looked up paced on the home DNS server, must lead to a home address, every
// connection is pinned to the home address found, and a redirect is followed
// once and only on the same name. The checks run inside the scan's own time
// limit; a row whose check the scan's end cut short says so, never "no
// answer".

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The outcomes of a row's domain check (DomainCheck.Outcome). Stored, and
// read by the results page, so the values are part of the contract.
const (
	DomainSame      = "same"        // the same app answered there: the row uses it
	DomainNoAnswer  = "no-answer"   // the name didn't lead anywhere, or nothing answered (Why says which)
	DomainDifferent = "different"   // something else answered (App says what)
	DomainRedirect  = "redirect"    // it sends visitors elsewhere (Target), which HOPS doesn't follow
	DomainOutside   = "outside"     // the name leads outside the home network
	DomainOutOfTime = "out-of-time" // the scan's time ran out before it was checked
	DomainStopped   = "stopped"     // the scan was stopped before it was checked
	DomainShared    = "shared"      // another address has the same name: never used for either
	// DomainUsedByPort: another row of the same machine (Port) already uses
	// the name's link, so this one keeps its address.
	DomainUsedByPort = "used-by-port"
	// DomainSharedLate: the row was already added as a tile with the name's
	// link when the name turned out to be shared: its tile needs a look.
	DomainSharedLate = "shared-after-added"
	// DomainNotTried: no detector named the app on the address (the generic
	// fallback, or a device that only announced itself), so "the same app"
	// can't be told: not fetched.
	DomainNotTried = "not-tried"
	// DomainUnreadable: a stored check HOPS couldn't read back (said, never dropped).
	DomainUnreadable = "unreadable"
)

// DomainCheck is what an old scan (from before phase 3.7a) found when it tried a row's link on Your domain, as the
// old store kept it: read for the old routes until they move to the tables (phase 3.7b). A scan now writes
// scanfacts.DomainCheck.
type DomainCheck struct {
	Outcome string `json:"outcome"`
	// Name is the name tried (proxmox.example.com), URL its link.
	Name string `json:"name"`
	URL  string `json:"url"`
	// AddressURL is the row's link by its address, kept so the row can
	// switch back to it when the name's link is used.
	AddressURL string `json:"addressUrl"`
	// App is what answered instead (DomainDifferent).
	App string `json:"app,omitempty"`
	// Why the name gave no answer (DomainNoAnswer), in words.
	Why string `json:"why,omitempty"`
	// Target is where the name sends visitors (DomainRedirect).
	Target string `json:"target,omitempty"`
	// Port is the row of the same machine that uses the link (DomainUsedByPort).
	Port int `json:"port,omitempty"`
}

// domainLinkURL is the link tried for a name: https on its usual port. A var
// so the tests can point it at a local test server's port.
var domainLinkURL = func(name string) string { return "https://" + name + "/" }

// domainCandidate is the name tried for an address's name on domain: the
// first part of the name, lower-cased, then the domain ("Proxmox.internal"
// and "example.com" give "proxmox.example.com"). ok is false with no domain,
// no name, or a name that isn't a host name (an address, a label with
// spaces such as a device's display name).
func domainCandidate(hostname, domain string) (name string, ok bool) {
	hostname = strings.TrimSuffix(strings.TrimSpace(hostname), ".")
	if domain == "" || hostname == "" {
		return "", false
	}
	if _, err := netip.ParseAddr(strings.Trim(hostname, "[]")); err == nil {
		return "", false
	}
	label, _, _ := strings.Cut(hostname, ".")
	label = strings.ToLower(label)
	if !hostLabel(label) {
		return "", false
	}
	return label + "." + domain, true
}

// hostLabel: one part of a host name (letters, digits and hyphens, not at
// either end, at most 63).
func hostLabel(s string) bool {
	if s == "" || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// domainCheckWorkers: names (and their detector's extra paths) checked at
// once (Pi Zero friendly, as the file check's workers).
const domainCheckWorkers = fileCheckWorkers

// domainChecker is one scan's checks of Your domain.
type domainChecker struct {
	domain  string
	fr      *fileResolver
	clients fileClients
	dets    map[string]httpFingerprintDetector
	order   []httpFingerprintDetector // the scan's detectors in order, to name what answered
	sem     chan struct{}

	mu sync.Mutex
	// pages: each name's page, fetched once however many rows ask.
	pages map[string]*domainPage
	// owner: the one address each name was tried for; shared: names more
	// than one address has (known before the check, or met during it).
	owner  map[string]string
	shared map[string]bool
	// usedBy: the port of the row on a machine that took a name's link, by
	// name (one row per machine gets it).
	usedBy map[string]int
	// rows: the owner's saved rows of each name, so a name found shared
	// only after they were saved is corrected at the scan's end (revise).
	rows   map[string][]domainRow
	counts map[string]int
}

// domainRow is a saved row whose link was tried on a name: its id in the tables, what the check found, and
// the name its tile would have.
type domainRow struct {
	id   int64
	dc   scanfacts.DomainCheck
	tile string
}

// domainPage is one name's answer.
type domainPage struct {
	done    chan struct{}
	outcome string // "" answered (ans), else DomainNoAnswer or DomainOutside
	why     string // no answer: one of scanfacts.DomainWhys
	cut     bool   // the scan ended before it had an answer
	ans     fileAnswer
}

// newDomainChecker is a scan's checker for domain, with the scan's
// detectors and the names already known for its addresses (address → name),
// so a name two addresses share is refused for both whichever comes first.
func newDomainChecker(domain string, dets []Detector, names map[string]string) *domainChecker {
	fr := newFileResolver()
	c := &domainChecker{
		domain: domain, fr: fr, clients: newFileClients(fr),
		dets: map[string]httpFingerprintDetector{}, sem: make(chan struct{}, domainCheckWorkers),
		pages: map[string]*domainPage{}, owner: map[string]string{}, shared: map[string]bool{},
		usedBy: map[string]int{}, rows: map[string][]domainRow{}, counts: map[string]int{},
	}
	for _, d := range dets {
		if hp, ok := d.(httpFingerprintDetector); ok {
			c.dets[hp.id] = hp
			c.order = append(c.order, hp)
		}
	}
	first := map[string]string{}
	for addr, hostname := range names {
		name, ok := domainCandidate(hostname, domain)
		if !ok {
			continue
		}
		if a, seen := first[name]; seen && a != addr {
			c.shared[name] = true
		}
		first[name] = addr
	}
	return c
}

// byAddress: the row's link is by its own address (not already by a name).
func byAddress(r *scanfacts.NewResult) bool {
	u, err := url.Parse(r.URL)
	return err == nil && u.Hostname() == r.Host
}

// check tries the domain link for one row (r.Host its address, r.Port its
// port, r.URL its link by address); hostname is the address's name
// and detID the detector that matched there. ctx is the whole scan's. It is
// nil when there is nothing to try (no name); name is the name tried. A row
// with no app to compare (the generic fallback found it) is not tried, and
// says so.
func (c *domainChecker) check(ctx context.Context, r *scanfacts.NewResult, hostname, detID string) (dc *scanfacts.DomainCheck, name string) {
	name, ok := domainCandidate(hostname, c.domain)
	if !ok {
		return nil, ""
	}
	dc = &scanfacts.DomainCheck{URL: domainLinkURL(name), AddressURL: r.URL}
	defer c.count(dc)
	d, ok := c.dets[detID]
	if !ok {
		dc.Outcome = DomainNotTried
		return dc, name
	}

	c.mu.Lock()
	if o, seen := c.owner[name]; seen && o != r.Host {
		c.shared[name] = true
	}
	if _, seen := c.owner[name]; !seen {
		c.owner[name] = r.Host
	}
	shared := c.shared[name]
	usedPort, used := c.usedBy[name]
	c.mu.Unlock()
	switch {
	case shared:
		dc.Outcome = DomainShared
		return dc, name
	case used:
		dc.Outcome, dc.Port = DomainUsedByPort, usedPort
		return dc, name
	}

	page := c.page(ctx, name, dc.URL)
	switch {
	case page.cut:
		dc.Outcome = endedOutcome(ctx)
	case page.outcome != "":
		dc.Outcome, dc.Why = page.outcome, page.why
	default:
		same, cut := c.sameApp(ctx, d, dc.URL, page.ans)
		switch {
		case same:
			c.mu.Lock()
			if p, taken := c.usedBy[name]; taken {
				dc.Outcome, dc.Port = DomainUsedByPort, p
			} else {
				c.usedBy[name] = r.Port
				dc.Outcome = DomainSame
			}
			c.mu.Unlock()
		case cut:
			dc.Outcome = endedOutcome(ctx)
		case page.ans.status >= 300 && page.ans.status < 400:
			// A redirect HOPS didn't follow (to another machine, a sign-in
			// service): HOPS never saw the app, so it can't say it differs.
			dc.Outcome, dc.Target = DomainRedirect, domainRedirectTarget(page.ans)
		default:
			dc.Outcome = DomainDifferent
			dc.App, dc.ErrorCode = c.whatAnswered(page.ans)
		}
	}
	return dc, name
}

// domainRedirectTarget is the host a redirect answer sends visitors to ("" when it doesn't name one: worded
// as another page when shown).
func domainRedirectTarget(ans fileAnswer) string {
	if ans.snap != nil && ans.final != nil {
		if next, err := ans.final.Parse(ans.snap.Headers["location"]); err == nil && next.Host != "" {
			return capText(next.Host, maxTargetLen)
		}
	}
	return ""
}

func (c *domainChecker) count(dc *scanfacts.DomainCheck) {
	c.mu.Lock()
	c.counts[dc.Outcome]++
	c.mu.Unlock()
}

// endedOutcome: why a check the scan's end cut short wasn't done.
func endedOutcome(ctx context.Context) string {
	if errors.Is(context.Cause(ctx), errScanTimeLimit) {
		return DomainOutOfTime
	}
	return DomainStopped
}

// acquire takes one of the checker's turns, or reports false when the scan
// ended while it waited.
func (c *domainChecker) acquire(ctx context.Context) bool {
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	if ctx.Err() != nil {
		c.release()
		return false
	}
	return true
}

// release gives back a turn taken by acquire.
func (c *domainChecker) release() { <-c.sem }

// page is name's page, fetched at most once in the scan.
func (c *domainChecker) page(ctx context.Context, name, link string) *domainPage {
	c.mu.Lock()
	p, ok := c.pages[name]
	if !ok {
		p = &domainPage{done: make(chan struct{})}
		c.pages[name] = p
	}
	c.mu.Unlock()
	if ok {
		select {
		case <-p.done:
			return p
		case <-ctx.Done():
			return &domainPage{cut: true}
		}
	}
	defer close(p.done)
	if !c.acquire(ctx) {
		p.cut = true
		return p
	}
	defer c.release()
	// The name must lead to a home address before anything is sent to it.
	ips, err := c.fr.resolve(ctx, name)
	if err != nil {
		if ctx.Err() != nil {
			p.cut = true
			return p
		}
		p.outcome, p.why = DomainNoAnswer, domainLookupWhy(err)
		return p
	}
	if len(ips) == 0 {
		p.outcome, p.why = DomainNoAnswer, scanfacts.DomainWhyNoAddress
		return p
	}
	if !slices.ContainsFunc(ips, homeAddrIP) {
		p.outcome = DomainOutside
		return p
	}
	ans := c.clients.fetch(ctx, link)
	switch {
	case ans.cut:
		p.cut = true
	case ans.state == FileCheckNoAnswer:
		p.outcome, p.why = DomainNoAnswer, ans.cause
	case ans.state == FileCheckOutside:
		p.outcome = DomainOutside
	default:
		p.ans = ans
	}
	return p
}

// domainLookupWhy is why a name's lookup gave no address, as its kind (scanfacts.DomainWhys): a name that
// doesn't exist is not the same as a DNS server that couldn't be asked.
func domainLookupWhy(err error) string {
	var de *net.DNSError
	switch {
	case errors.As(err, &de) && de.IsNotFound:
		return scanfacts.DomainWhyNotFound
	case errors.As(err, &de) && de.IsTimeout, errors.Is(err, context.DeadlineExceeded):
		return scanfacts.DomainWhyTimeout
	case errors.As(err, &de):
		return scanfacts.DomainWhyError
	}
	return noAnswerCause(err)
}

// sameApp: the row's detector recognises the page at the link by its
// content (never by a certificate name alone: the proxy's certificate names
// the very name HOPS tried), on its main page or on the detector's own extra
// paths, fetched by the same rules and within the checker's turns. cut: the
// scan ended while it was asking.
func (c *domainChecker) sameApp(ctx context.Context, d httpFingerprintDetector, link string, ans fileAnswer) (same, cut bool) {
	if content, _ := d.matchKinds(ans.snap); content {
		return true, false
	}
	base := strings.TrimSuffix(link, "/")
	for _, path := range d.paths {
		if !c.acquire(ctx) {
			return false, true
		}
		pa := c.clients.fetch(ctx, base+path)
		c.release()
		if pa.cut {
			return false, true
		}
		if pa.snap == nil || pa.state == FileCheckOutside || rejectedPathStatus(pa.snap.Status) {
			continue
		}
		if content, _ := d.matchKinds(pa.snap); content {
			return true, false
		}
	}
	return false, false
}

// whatAnswered names what answered at a link that isn't the row's app: the
// app another detector recognises, else the page's title, else an error
// page's code, else "" and 0 (not recognised). Both are worded when shown.
func (c *domainChecker) whatAnswered(ans fileAnswer) (app string, errorCode int) {
	for _, d := range c.order {
		if content, _ := d.matchKinds(ans.snap); content {
			return d.name, 0
		}
	}
	if ans.snap != nil {
		if t := TidyTitle(extractHTMLTitle(ans.snap.Body)); t != "" {
			return capText(t, maxTargetLen), 0
		}
	}
	if ans.status >= 400 && ans.status <= 999 {
		return "", ans.status
	}
	return "", 0
}

// apply tries the domain link for a row about to be saved, and uses it as
// the row's link when the same app answered there. Only a row whose link is
// by its address is tried (the gateway's may already be by its name); a row
// the fallback found is marked not tried (no app to compare). It answers the
// name to give saved once the row is in the tables ("" when the row needn't
// be corrected later).
func (c *domainChecker) apply(ctx context.Context, det Detector, hostname string, r *scanfacts.NewResult) string {
	if !byAddress(r) {
		return ""
	}
	dc, name := c.check(ctx, r, hostname, det.ID())
	if dc == nil {
		return ""
	}
	r.Domain = dc
	if dc.Outcome == DomainSame {
		r.URL = dc.URL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owner[name] == r.Host && dc.Outcome != DomainShared && dc.Outcome != DomainNotTried {
		return name
	}
	return ""
}

// saved keeps a row apply tried on name, once it is in the tables as id, so revise can correct it.
func (c *domainChecker) saved(name string, id int64, r scanfacts.NewResult) {
	if name == "" || r.Domain == nil {
		return
	}
	c.mu.Lock()
	c.rows[name] = append(c.rows[name], domainRow{id: id, dc: *r.Domain, tile: tileNameOf(r)})
	c.mu.Unlock()
}

// notTried marks a row no detector named (a device that only announced
// itself) as not tried, when its address has a name: never silent.
func (c *domainChecker) notTried(hostname string, r *scanfacts.NewResult) {
	if !byAddress(r) {
		return
	}
	name, ok := domainCandidate(hostname, c.domain)
	if !ok {
		return
	}
	r.Domain = &scanfacts.DomainCheck{Outcome: DomainNotTried, URL: domainLinkURL(name), AddressURL: r.URL}
	c.count(r.Domain)
}

// revise corrects, at the scan's end (while it still runs), the saved rows of
// a name that turned out to be shared with another address after they were
// saved: they go back to their address and say the name is shared (used for
// neither). A row whose link a tile already has keeps its link (the tile has
// it) and is marked so its line says so. It answers how many rows couldn't be
// corrected, how many were already tiles, and the tile names of those that
// couldn't be marked (the scan's warning names each). err is
// scanfacts.ErrScanReplaced when the scan was replaced or cleared: nothing
// more is written for it.
func (c *domainChecker) revise(ctx context.Context, sink scanfacts.Sink, run scanfacts.Run) (failed, added int, unmarked []string, err error) {
	c.mu.Lock()
	var fix []domainRow
	for name, rows := range c.rows {
		if c.shared[name] {
			fix = append(fix, rows...)
		}
	}
	c.mu.Unlock()
	for _, r := range fix {
		dc := scanfacts.DomainCheck{Outcome: DomainShared, URL: r.dc.URL, AddressURL: r.dc.AddressURL}
		changed, err := sink.SetResultDomain(ctx, run, r.id, dc.AddressURL, dc)
		if errors.Is(err, scanfacts.ErrScanReplaced) {
			return failed, added, unmarked, err
		}
		if err != nil {
			slog.Error("discovery: couldn't correct a row whose name is shared", "component", "discovery", "error", err)
			failed++
			continue
		}
		if !changed {
			// Already a tile: its link stays (the tile has it), its line
			// says the name turned out shared, and the count is kept.
			dc.Outcome = DomainSharedLate
			if _, err := sink.SetResultDomain(ctx, run, r.id, "", dc); err != nil {
				if errors.Is(err, scanfacts.ErrScanReplaced) {
					return failed, added, unmarked, err
				}
				slog.Error("discovery: couldn't mark a tile's row whose name is shared", "component", "discovery", "error", err)
				// Named in the scan's warning (Task 161, M7): its own line can't say it.
				unmarked = append(unmarked, r.tile)
			}
			added++
			continue
		}
		c.mu.Lock()
		c.counts[r.dc.Outcome]--
		c.counts[DomainShared]++
		c.mu.Unlock()
	}
	return failed, added, unmarked, nil
}

// tileNameOf is the name a row's tile has: HOPS's suggestion, else its
// address.
func tileNameOf(r scanfacts.NewResult) string {
	if r.Name != "" {
		return r.Name
	}
	return r.Host
}

// logSummary writes the scan's counts to the log (the results page says
// them from the rows).
func (c *domainChecker) logSummary(scanID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	args := []any{"component", "discovery", "scan_id", scanID, "domain", c.domain}
	for _, k := range []string{DomainSame, DomainNoAnswer, DomainDifferent, DomainRedirect, DomainOutside, DomainOutOfTime, DomainStopped, DomainShared, DomainSharedLate, DomainUsedByPort, DomainNotTried} {
		if n := c.counts[k]; n > 0 {
			args = append(args, k, n)
		}
	}
	slog.Info("discovery: links on your domain checked", args...)
}

// domainCheckerFor is the running scan's checker, or nil (no domain set).
func (o *Orchestrator) domainCheckerFor(scanID string) *domainChecker {
	o.domainMu.Lock()
	defer o.domainMu.Unlock()
	return o.domainCheckers[scanID]
}

func (o *Orchestrator) setDomainChecker(scanID string, c *domainChecker) {
	o.domainMu.Lock()
	defer o.domainMu.Unlock()
	if c == nil {
		delete(o.domainCheckers, scanID)
		return
	}
	if o.domainCheckers == nil {
		o.domainCheckers = map[string]*domainChecker{}
	}
	o.domainCheckers[scanID] = c
}
