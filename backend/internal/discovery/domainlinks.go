package discovery

// Your domain (Task 138, design/specs/2026-11-23-your-domain-links-design.md).
//
// When Your domain (Settings › Global settings › Discovery) is set, a network scan tries, for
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
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strings"
	"sync"
)

// The outcomes of a row's domain check (DomainCheck.Outcome). Stored, and
// read by the results page, so the values are part of the contract.
const (
	DomainSame      = "same"        // the same app answered there: the row uses it
	DomainNoAnswer  = "no-answer"   // the name didn't lead anywhere, or nothing answered
	DomainDifferent = "different"   // something else answered (App says what)
	DomainOutside   = "outside"     // the name leads outside the home network
	DomainOutOfTime = "out-of-time" // the scan's time ran out before it was checked
	DomainStopped   = "stopped"     // the scan was stopped before it was checked
	DomainShared    = "shared"      // another address has the same name: never used for either
	// DomainNotTried: no detector named the app on the address (the generic
	// fallback found it), so "the same app" can't be told: not fetched.
	DomainNotTried = "not-tried"
	// DomainUnreadable: a stored check HOPS couldn't read back (said, never dropped).
	DomainUnreadable = "unreadable"
)

// DomainCheck is what a scan found when it tried a row's link on Your domain.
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

// domainCheckWorkers: names checked at once (Pi Zero friendly, as the file
// check's workers).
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
	counts map[string]int
}

// domainPage is one name's answer.
type domainPage struct {
	done    chan struct{}
	outcome string // "" answered (ans), else DomainNoAnswer or DomainOutside
	why     string
	cut     bool // the scan ended before it had an answer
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
		pages: map[string]*domainPage{}, owner: map[string]string{}, shared: map[string]bool{}, counts: map[string]int{},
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

// check tries the domain link for one row: host is the row's address,
// hostname its name, detID the detector that matched on the address and
// addressURL the row's link by address. ctx is the whole scan's. It is nil
// when there is nothing to try (no name). A row with no app to compare (the
// generic fallback found it) is not tried, and says so (DomainNotTried).
func (c *domainChecker) check(ctx context.Context, host, hostname, detID, addressURL string) *DomainCheck {
	name, ok := domainCandidate(hostname, c.domain)
	if !ok {
		return nil
	}
	dc := &DomainCheck{Name: name, URL: domainLinkURL(name), AddressURL: addressURL}
	defer c.count(dc)
	d, ok := c.dets[detID]
	if !ok {
		dc.Outcome = DomainNotTried
		return dc
	}

	c.mu.Lock()
	if o, seen := c.owner[name]; seen && o != host {
		c.shared[name] = true
	}
	c.owner[name] = host
	shared := c.shared[name]
	c.mu.Unlock()
	if shared {
		dc.Outcome = DomainShared
		return dc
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
			dc.Outcome = DomainSame
		case cut:
			dc.Outcome = endedOutcome(ctx)
		default:
			dc.Outcome, dc.App = DomainDifferent, c.whatAnswered(page.ans)
		}
	}
	return dc
}

func (c *domainChecker) count(dc *DomainCheck) {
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
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		p.cut = true
		return p
	}
	defer func() { <-c.sem }()
	if ctx.Err() != nil {
		p.cut = true
		return p
	}
	// The name must lead to a home address before anything is sent to it.
	home, err := c.fr.isHome(ctx, name)
	if err != nil {
		if ctx.Err() != nil {
			p.cut = true
			return p
		}
		p.outcome, p.why = DomainNoAnswer, lookupErrorText(err)
		return p
	}
	if !home {
		p.outcome = DomainOutside
		return p
	}
	ans := c.clients.fetch(ctx, link)
	switch {
	case ans.cut:
		p.cut = true
	case ans.state == FileCheckNoAnswer:
		p.outcome, p.why = DomainNoAnswer, ans.errText
	case ans.state == FileCheckOutside:
		p.outcome = DomainOutside
	default:
		p.ans = ans
	}
	return p
}

// sameApp: the row's detector recognises the page at the link by its
// content (never by a certificate name alone: the proxy's certificate names
// the very name HOPS tried), on its main page or on the detector's own extra
// paths, fetched by the same rules. cut: the scan ended while it was asking.
func (c *domainChecker) sameApp(ctx context.Context, d httpFingerprintDetector, link string, ans fileAnswer) (same, cut bool) {
	if content, _ := d.matchKinds(ans.snap); content {
		return true, false
	}
	base := strings.TrimSuffix(link, "/")
	for _, path := range d.paths {
		if ctx.Err() != nil {
			return false, true
		}
		pa := c.clients.fetch(ctx, base+path)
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
// app another detector recognises, else the page's title, else what kind of
// answer it was.
func (c *domainChecker) whatAnswered(ans fileAnswer) string {
	for _, d := range c.order {
		if content, _ := d.matchKinds(ans.snap); content {
			return d.name
		}
	}
	if ans.snap != nil {
		if t := TidyTitle(extractHTMLTitle(ans.snap.Body)); t != "" {
			return capText(t, maxTargetLen)
		}
	}
	if ans.status >= 400 {
		return fmt.Sprintf("an error page, code %d", ans.status)
	}
	return "a page HOPS doesn't recognise"
}

// apply tries the domain link for a row about to be saved, and uses it as
// the row's link when the same app answered there. Only a row whose link is
// by its address is tried (the gateway's may already be by its name); a row
// the fallback found is marked not tried (no app to compare).
func (c *domainChecker) apply(ctx context.Context, det Detector, hostname string, r *Result) {
	u, err := url.Parse(r.SuggestedURL)
	if err != nil || u.Hostname() != r.Host {
		return
	}
	dc := c.check(ctx, r.Host, hostname, det.ID(), r.SuggestedURL)
	if dc == nil {
		return
	}
	r.DomainCheck = dc
	if dc.Outcome == DomainSame {
		r.SuggestedURL = dc.URL
	}
}

// logSummary writes the scan's counts to the log (the results page says
// them from the rows).
func (c *domainChecker) logSummary(scanID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.counts) == 0 {
		return
	}
	args := []any{"component", "discovery", "scan_id", scanID}
	for _, k := range []string{DomainSame, DomainNoAnswer, DomainDifferent, DomainOutside, DomainOutOfTime, DomainStopped, DomainShared, DomainNotTried} {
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
