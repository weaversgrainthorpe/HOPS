package status

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// tickEvery is how often the loop wakes to look for due entries. Each entry
// carries its own (per-dashboard) interval; a tick only probes those due.
const tickEvery = time.Minute

// early is how much before its time a tile still counts as due. Two rounds are never exactly tickEvery apart, and a tile whose time
// comes a moment after a round would otherwise wait for the next one.
const early = tickEvery / 2

// redirectedKey marks, in a probe's context, that it followed a redirect.
type redirectedKey struct{}

// sentToKey holds, in a probe's context, where the last redirect it followed sent it (*atomic.Value of a string:
// scheme, host and port), so a connection that then fails is said as that place's (Task 5.A8b, W2).
type sentToKey struct{}

// sentToOf is where a redirect sent a check: the target's scheme and host, with its port as the server wrote it.
func sentToOf(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}

// errRedirectPolicy marks a redirect the checker refused (too many hops, a
// non-http(s) target): a GET would meet the same redirects, so no retry.
var errRedirectPolicy = errors.New("status check")

// The two redirects the checker refuses, each an errRedirectPolicy.
var (
	errTooManyRedirects = fmt.Errorf("%w: more than %d redirects", errRedirectPolicy, maxRedirects)
	errRedirectNotWeb   = fmt.Errorf("%w: redirect to non-http(s) address refused", errRedirectPolicy)
)

// maxRedirects bounds the redirect hops a status check follows.
const maxRedirects = 5

// maxFallbackBody caps how much of a GET-fallback response body is read (and
// discarded) — enough to let the connection be reused, never a whole page.
const maxFallbackBody = 4 << 10

// SSRF policy: every outbound dial goes through netguard (link-local, cloud
// metadata, multicast, unspecified and reserved addresses are refused in any
// spelling; RFC 1918 and loopback are allowed because homelab tiles point at
// them). The dialer resolves once and connects to the vetted IP, so DNS
// rebinding can't swap in a refused address, and every redirect hop is
// re-checked (URL host in CheckRedirect, resolved IP at dial).

// Entry is one tile to probe. Whether it is probed at all is decided by
// store.CheckedTiles (entriesToCheck).
type Entry struct {
	ID   string `json:"id"`
	Type string `json:"type"` // "link" (default), "note" or "sshScript" — notes and remote scripts are skipped
	URL  string `json:"url"`

	// Effective settings of the owning dashboard when the pass started.
	DashboardID     string `json:"-"`
	IntervalMinutes int    `json:"-"`
	TimeoutSeconds  int    `json:"-"`

	// Rules are the tile's optional status-check rules (timeout, counts-as-up
	// codes, page-must-contain). Zero value = none.
	Rules configdoc.StatusRules `json:"-"`

	// FrameOrigin, when set, also asks whether the site lets the HOPS page at
	// this origin show it Inside HOPS (frame.go): the probe is one GET (body
	// not read) and its answer's headers decide statusCheckResult.frame. Only
	// Check all links now (tiles set to Inside HOPS) and the tile dialog set
	// it; the regular checker never does.
	FrameOrigin string `json:"-"`
}

// Checker handles HTTP status checks for entries, on the tables (store): which
// tiles, and the interval and wait in effect for each, come from
// store.CheckedTiles; results go to tile_status (store.WriteResults). A tile is
// checked when it is On and every gate above it is Enabled.
type Checker struct {
	db       *sql.DB // the store's database (the tables)
	settings settings.Reader
	stopChan chan struct{}
	running  bool
	mu       sync.Mutex

	// passMu serialises check passes so a pass triggered by toggling
	// status.checks_enabled can't interleave with a ticker pass.
	passMu sync.Mutex

	// HTTP client shared by all probes. It has no Timeout of its own: each
	// request carries its dashboard's timeout through its context.
	client *http.Client

	// now is the clock; tests inject a fake one.
	now func() time.Time

	// lookup resolves hostnames for the SSRF-safe dialer; nil means the
	// system resolver. Tests inject one to simulate DNS rebinding.
	lookup netguard.LookupFunc

	// lastChecked records when each entry was last probed (in memory only; an
	// empty map means everything is due). Guarded by lastMu.
	lastMu      sync.Mutex
	lastChecked map[string]time.Time
	// rawLogged is the raw error last logged per tile (logRawFailures).
	rawMu     sync.Mutex
	rawLogged map[string]string
	// ruleSig is the rule signature each entry was last probed with; a
	// different one makes the entry due at once. Guarded by lastMu.
	ruleSig map[string]string

	// backoff tracks consecutive-failure counts per entry so a
	// repeatedly-down service backs off exponentially instead of
	// hammering its endpoint every interval forever. Cleared on
	// success.
	backoffMu sync.Mutex
	backoff   map[string]*entryBackoff

	// health is what the checker reports about itself (health.go).
	health healthState

	// thisComputerOnly is set only in a dev test build (--status-loopback-only; loopback_only_dev.go): every dial is
	// refused unless it is to this computer. Nil in every release build.
	thisComputerOnly func(addr netip.Addr) error
}

// devLookup is the resolver every new Checker starts with: nil (the system
// resolver) in every release build. Only the test server's dev build sets it
// (loopback_only_dev.go, --status-loopback-only), so a test run never looks
// up or contacts a public site, such as the Sample's.
var devLookup netguard.LookupFunc

// devThisComputerOnly is the dial check every new Checker starts with: nil in every release build. Only the test
// server's dev build sets it (loopback_only_dev.go, --status-loopback-only), so even an address typed as numbers is
// contacted only when it is this computer's.
var devThisComputerOnly func(addr netip.Addr) error

// NewChecker creates a new status checker over the store's database (the
// tables), driven by the settings service.
func NewChecker(db *sql.DB, settingsSvc settings.Reader) *Checker {
	c := &Checker{
		db:          db,
		settings:    settingsSvc,
		stopChan:    make(chan struct{}),
		now:         time.Now,
		lastChecked: make(map[string]time.Time),
		ruleSig:     make(map[string]string),
		backoff:     make(map[string]*entryBackoff),
		lookup:      devLookup,

		thisComputerOnly: devThisComputerOnly,
	}
	c.client = c.buildClient()

	// Global gate over every tile. Run a pass straight away so turning checks
	// off prunes the cached results of every tile (no stale badges) and
	// turning them on doesn't leave every On tile "unknown" for a whole interval.
	settingsSvc.Subscribe(settings.KeyStatusChecksEnabled, func() {
		slog.Info("status checks toggled", "component", "status",
			"enabled", settingsSvc.Bool(settings.KeyStatusChecksEnabled))
		go c.checkAllEntries()
	})

	return c
}

// buildClient constructs the shared HTTP client. Per-request timeouts come
// from context (each entry's dashboard setting), not from the client.
func (c *Checker) buildClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// Go puts the whole address asked before here, a key typed after its ? included: never told to the next site.
			req.Header.Del("Referer")
			// Mark the probe as redirected: a refusal from here on is a
			// failure of a contacted address, not "never contacted".
			if m, ok := req.Context().Value(redirectedKey{}).(*atomic.Bool); ok {
				m.Store(true)
			}
			if v, ok := req.Context().Value(sentToKey{}).(*atomic.Value); ok {
				v.Store(sentToOf(req.URL))
			}
			if len(via) > maxRedirects {
				return errTooManyRedirects
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errRedirectNotWeb
			}
			// The hop's IP literal (any spelling) is refused here; a
			// hostname is judged on its resolved IP at dial time.
			return netguard.CheckHost(req.URL.Hostname())
		},
		Transport: &http.Transport{
			Proxy: nil, // never via an environment proxy: the guard must see the real target
			// No dialer timeout of its own: each request's context (the tile's or
			// dashboard's timeout, up to 120 s) is what bounds the dial.
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return c.dial(ctx, network, addr, 0)
			},
			// A status check asks "is it reachable and answering", not "is
			// its certificate trusted": self-signed HTTPS (Proxmox, UniFi,
			// TrueNAS, OPNsense…) is the homelab norm. Discovery does the same.
			// A password or key in a tile's address is left out before it is asked
			// for (checkEntryCtx).
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, // #nosec G402 -- homelab self-signed certs are the norm; status checks only read, and leave a password or key in the address out
			},
		},
	}
}

// dialer is the SSRF-safe dialer used by HTTP and TCP checks.
func (c *Checker) dialer(timeout time.Duration) *netguard.Dialer {
	return &netguard.Dialer{Timeout: timeout, Lookup: c.lookup}
}

// dial is every probe's connection: the SSRF-safe dialer, after the dev test build's this-computer-only check (an
// address typed as numbers; a name is held to this computer by devLookup).
func (c *Checker) dial(ctx context.Context, network, addr string, timeout time.Duration) (net.Conn, error) {
	if c.thisComputerOnly != nil {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if a, ok := netguard.ParseIP(host); ok {
			if err := c.thisComputerOnly(a); err != nil {
				return nil, err
			}
		}
	}
	return c.dialer(timeout).DialContext(ctx, network, addr)
}

// Start begins the background status checking loop
func (c *Checker) Start() {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return
	}
	c.running = true
	c.stopChan = make(chan struct{})
	c.mu.Unlock()

	go c.runLoop()
	slog.Info("status checker started", "component", "status", "tick", tickEvery)
}

// Stop halts the status checking loop
func (c *Checker) Stop() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.running = false
	close(c.stopChan)
	c.mu.Unlock()
	slog.Info("status checker stopped", "component", "status")
}

func (c *Checker) runLoop() {
	// Run initial check
	c.checkAllEntries()

	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			c.checkAllEntries()
		case <-c.stopChan:
			return
		}
	}
}

// entriesToCheck reads which tiles to probe now (store.CheckedTiles, on the tables): link tiles with an address
// whose own status check is On and whose global, dashboard, tab and folder gates are all Enabled, each with the
// interval and wait in effect for it. It returns an error (a *store.Failure) when the tables can't be read; never an
// empty list in its place.
func (c *Checker) entriesToCheck() ([]Entry, error) {
	tiles, err := store.CheckedTiles(context.Background(), c.db)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, t := range tiles {
		if t.On {
			entries = append(entries, entryOf(t))
		}
	}
	return entries, nil
}

// entryOf is the probe Entry for a tile as store.CheckedTiles read it (its wait in effect already has its own wait
// winning over its dashboard's and the global one).
func entryOf(t store.CheckedTile) Entry {
	interval, timeout := t.IntervalMinutes, t.TimeoutSeconds
	if interval <= 0 {
		interval = 5
	}
	if timeout <= 0 {
		timeout = 10
	}
	return Entry{
		ID: t.ID, Type: "link", URL: t.URL,
		DashboardID: t.DashboardID, IntervalMinutes: interval, TimeoutSeconds: timeout,
		Rules: t.Rules,
	}
}

// statusCheckResult holds the result of a single HTTP check
type statusCheckResult struct {
	entryID      string
	status       string
	responseTime int64
	// detail says why a check failed ("HTTP 404", the dial error, …), for
	// HOPS's log only (rawLog); the screens show words made from the fact (fact.go).
	detail string
	// shown is the badge's words for this probe's cause, said by the Inside
	// HOPS check (frame.go); plain words, never the raw error (see shown.go).
	// Nothing stores it: the badge's words come from the fact.
	shown string
	// rawLog, when set, is a failure with no plain cause: the badge points
	// to Settings › Logs, so the pass logs it (logRawFailures, once per change).
	rawLog string
	// cause classifies a request that failed before any answer; httpCode is
	// the answer's code when there was one. Check all links groups by them.
	cause    failCause
	httpCode int
	// blocked: netguard refused the tile's own address (an IP literal or a
	// name that resolved to a refused address): nothing was contacted. A
	// redirect to a refused address is not "blocked": the tile's address
	// answered, so it is a failure.
	blocked bool
	// frame: whether the site opens Inside HOPS, when Entry.FrameOrigin asked.
	frame FrameVerdict
	// sentTo: the connection failed where a redirect sent the probe (sentToOf); "" otherwise.
	sentTo string
}

// entryBackoff tracks how many consecutive failures an entry has had
// and when it's eligible to be re-probed (backoffWait: exponential, at most
// MaxBackoff), so a service that stays down is checked less often.
type entryBackoff struct {
	consecutiveFailures int
	skipUntil           time.Time
}

func (c *Checker) checkAllEntries() {
	c.passMu.Lock()
	defer c.passMu.Unlock()

	entries, err := c.entriesToCheck()
	if err != nil {
		// The tiles can't be read. Probe nothing, but leave the stored results
		// alone: pruning on an unknown list would wipe results for tiles that
		// may well still exist. The stored rows keep their own checked_at so
		// consumers can see how old they are. The admin is told
		// (Health.LoadError → a notice).
		c.noteLoad(err)
		return
	}
	c.noteLoad(nil)

	slog.Debug("checking status for entries", "component", "status", "count", len(entries))
	c.forget(entries)
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	pruned := c.pruneResults(ids)
	c.notePrune(pruned)
	if len(entries) == 0 {
		c.nothingToCheck(pruned == nil)
		return
	}

	now := c.now()
	var due []Entry
	shortest := 0
	for _, entry := range entries {
		// Not due yet, or inside its backoff window: keep the cached row,
		// make no request.
		if c.rulesChanged(entry) {
			// Changed rules: probe now, not after the interval or backoff.
			c.clearBackoff(entry.ID)
		} else if !c.isDue(entry, now) || c.shouldSkip(entry.ID, now) {
			continue
		}
		due = append(due, entry)
		if shortest == 0 || entry.IntervalMinutes < shortest {
			shortest = entry.IntervalMinutes
		}
	}
	if len(due) == 0 {
		return
	}
	c.beginPass(len(due), shortest)

	// A fixed pool of workers: 16,000 due tiles cost checkWorkers
	// goroutines, not 16,000 (each holding its stack until its turn).
	jobs := make(chan Entry)
	out := make(chan probed, checkWorkers)
	var wg sync.WaitGroup
	for i := 0; i < checkWorkers && i < len(due); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for e := range jobs {
				res := c.checkEntry(e)
				at := c.now() // when this probe's answer came, by HOPS's one clock (tenet 13)
				c.markChecked(e, now)
				c.recordOutcome(e, res.status, now)
				out <- probed{entry: e, res: res, at: at}
			}
		}()
	}
	go func() {
		for _, e := range due {
			jobs <- e
		}
		close(jobs)
		wg.Wait()
		close(out)
	}()

	// Results are saved in batches as they arrive, so a long pass fills the
	// badges in as it goes instead of leaving every one "unknown" until the
	// last (unreachable) tile has timed out.
	batch := make([]probed, 0, saveBatch)
	flush := func() {
		if len(batch) > 0 {
			c.logRawFailures(batch)
			c.noteSave(c.saveBatch(batch))
			c.passProgress(len(batch))
			batch = batch[:0]
		}
	}
	tick := time.NewTicker(saveEvery)
	defer tick.Stop()
	for open := true; open; {
		select {
		case r, ok := <-out:
			if !ok {
				open = false
				break
			}
			batch = append(batch, r)
			if len(batch) >= saveBatch {
				flush()
			}
		case <-tick.C:
			flush()
		}
	}
	flush()
	c.endPass()
}

// isDue reports whether the entry has never been probed or its own interval
// has elapsed since the last probe (early).
func (c *Checker) isDue(e Entry, now time.Time) bool {
	c.lastMu.Lock()
	defer c.lastMu.Unlock()
	last, ok := c.lastChecked[e.ID]
	if !ok {
		return true
	}
	return now.Sub(last) >= time.Duration(e.IntervalMinutes)*time.Minute-early
}

func (c *Checker) markChecked(e Entry, now time.Time) {
	c.lastMu.Lock()
	c.lastChecked[e.ID] = now
	c.ruleSig[e.ID] = ruleSignature(e)
	c.lastMu.Unlock()
}

// ruleSignature is a stable text form of what a probe depends on: the
// address, the effective timeout and the status rules. A change to any of them
// rechecks a failing tile at the next tick.
func ruleSignature(e Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "url=%q;to=%d;m=%q;u=", e.URL, e.TimeoutSeconds, e.Rules.MustContain)
	for _, r := range e.Rules.UpCodes {
		fmt.Fprintf(&b, "%v,", r)
	}
	return b.String()
}

// rulesChanged reports whether the entry was probed before with different
// rules (a never-probed entry is simply due, not "changed").
func (c *Checker) rulesChanged(e Entry) bool {
	c.lastMu.Lock()
	defer c.lastMu.Unlock()
	prev, ok := c.ruleSig[e.ID]
	return ok && prev != ruleSignature(e)
}

func (c *Checker) clearBackoff(id string) {
	c.backoffMu.Lock()
	delete(c.backoff, id)
	c.backoffMu.Unlock()
}

// forget drops per-entry state (last-checked time, backoff) for entries that
// are no longer checked, so the maps don't grow and a re-enabled tile starts
// fresh (due immediately).
func (c *Checker) forget(entries []Entry) {
	live := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		live[e.ID] = struct{}{}
	}
	c.lastMu.Lock()
	for id := range c.lastChecked {
		if _, ok := live[id]; !ok {
			delete(c.lastChecked, id)
			delete(c.ruleSig, id)
		}
	}
	c.lastMu.Unlock()
	c.backoffMu.Lock()
	for id := range c.backoff {
		if _, ok := live[id]; !ok {
			delete(c.backoff, id)
		}
	}
	c.backoffMu.Unlock()
}

// shouldSkip returns true if the entry's backoff window hasn't
// expired (early). Called before each check pass; failures that are still
// within their cooldown are skipped without making an HTTP request.
func (c *Checker) shouldSkip(entryID string, now time.Time) bool {
	c.backoffMu.Lock()
	defer c.backoffMu.Unlock()
	b := c.backoff[entryID]
	if b == nil {
		return false
	}
	return now.Before(b.skipUntil.Add(-early))
}

// MaxBackoff is the longest a failing tile waits between checks because it
// keeps failing (unless its own check interval is longer still): a fixed
// service is seen as up again within an hour at most. Said in the "Check
// every" setting's description.
const MaxBackoff = time.Hour

// backoffWait is how long a tile that has failed n times in a row waits
// before its next check: 1×, 2×, 4×, 8×, 16×, 32× its interval, never more
// than MaxBackoff, and never less than the interval itself.
func backoffWait(failures int, interval time.Duration) time.Duration {
	exp := failures - 1
	if exp < 0 {
		exp = 0
	}
	if exp > 5 {
		exp = 5
	}
	wait := time.Duration(1<<exp) * interval
	if wait > MaxBackoff {
		wait = MaxBackoff
	}
	if wait < interval {
		wait = interval
	}
	return wait
}

// recordOutcome updates the per-entry backoff state after a check.
// Success clears the state. Failure (down / error) extends the cooldown
// (backoffWait: exponential, capped at MaxBackoff).
func (c *Checker) recordOutcome(e Entry, status string, now time.Time) {
	entryID := e.ID
	c.backoffMu.Lock()
	defer c.backoffMu.Unlock()
	if status == "up" {
		// Recovered — drop any cooldown state.
		delete(c.backoff, entryID)
		return
	}
	b := c.backoff[entryID]
	if b == nil {
		b = &entryBackoff{}
		c.backoff[entryID] = b
	}
	b.consecutiveFailures++
	b.skipUntil = now.Add(backoffWait(b.consecutiveFailures, time.Duration(e.IntervalMinutes)*time.Minute))
}

func (c *Checker) checkEntry(entry Entry) statusCheckResult {
	return c.checkEntryCtx(context.Background(), entry)
}

// checkEntryCtx is checkEntry under a parent context (the Dead links "Check
// all links now" scan cancels its probes through it).
func (c *Checker) checkEntryCtx(parent context.Context, entry Entry) statusCheckResult {
	result := statusCheckResult{entryID: entry.ID, status: "up"}

	if isSSH(entry.URL) {
		return c.checkTCP(parent, entry)
	}

	// Only http(s) URLs are checkable. Reject other schemes (file://,
	// gopher://, etc.) outright rather than handing them to the client.
	askFrame := entry.FrameOrigin != ""
	parsed, err := url.Parse(entry.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		result.status = "error"
		result.detail = "Not an http(s) or ssh address"
		result.shown = shownNotChecked
		result.cause = causeNotWeb
		if askFrame {
			result.frame = frameUnknown(frameNotWeb)
		}
		return result
	}
	if err := netguard.CheckHost(parsed.Hostname()); err != nil {
		result.status = "error"
		result.detail = "Refused: " + err.Error()
		result.shown = shownBlocked
		result.cause = causeBlocked
		result.blocked = true
		if askFrame {
			result.frame = frameUnknown(frameBlocked)
		}
		return result
	}

	// The address asked for is the tile's without a password or key typed into it (R17; THE rule, which imports use
	// too). The tile's own address, entry.URL, is what everything else keeps using.
	ask, _ := configdoc.StripURLSecrets(entry.URL)

	start := time.Now()

	timeout := time.Duration(entry.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var redirected atomic.Bool
	ctx = context.WithValue(ctx, redirectedKey{}, &redirected)
	var sentTo atomic.Value
	ctx = context.WithValue(ctx, sentToKey{}, &sentTo)
	timedOut := timedOutText(timeout)
	mustContain := entry.Rules.MustContain != ""

	var resp *http.Response
	if mustContain || askFrame {
		// One GET: the body is needed, so HEAD would only waste a request; or
		// the frame question, whose headers are a GET's (a browser's window
		// asks with GET). Without "page must contain" its body is never read.
		resp, err = c.do(ctx, http.MethodGet, ask)
	} else {
		resp, err = c.do(ctx, http.MethodHead, ask)
		if headNeedsGet(ctx, resp, err, entry.Rules.UpCodes) {
			// Many devices and apps mishandle HEAD (refuse it, drop the
			// connection, answer 400/404) while a browser's GET works: any
			// HEAD that isn't up gets one GET, and the GET decides.
			if err == nil {
				resp.Body.Close() // #nosec G104 -- Close on a HEAD response with no body; nothing was written
			}
			resp, err = c.do(ctx, http.MethodGet, ask)
			if err == nil {
				_, _ = io.CopyN(io.Discard, resp.Body, maxFallbackBody)
			}
		}
	}
	if err != nil {
		var invalid *invalidRequestError
		if errors.As(err, &invalid) {
			result.status = "error"
			result.detail = "Invalid address: " + invalid.err.Error()
			result.shown = shownBadAddress
			result.cause = causeBadAddress
			if askFrame {
				result.frame = frameUnknown(frameBadAddress)
			}
			return result
		}
		result.failRequest(err, redirected.Load(), timeout)
		if to, _ := sentTo.Load().(string); redirected.Load() && to != "" && sentToCause(result.cause) {
			result.sentTo = to
		}
		if askFrame {
			switch {
			case result.blocked:
				result.frame = frameUnknown(frameBlocked)
			case errors.Is(err, netguard.ErrBlocked):
				result.frame = frameUnknown(frameRedirBlock)
			case errors.Is(err, errTooManyRedirects):
				result.frame = frameUnknown(frameTooMany)
			case errors.Is(err, errRedirectNotWeb):
				result.frame = frameUnknown(frameRedirNotWeb)
			case result.sentTo != "": // the place it sends visitors to didn't answer, not the site
				result.frame = frameUnknown(factOf(result).adminCauseWords(store.CheckedTile{TimeoutSeconds: entry.TimeoutSeconds}))
			default:
				result.frame = frameFailed(result.shown)
			}
		}
		return result
	}
	defer resp.Body.Close()

	result.responseTime = time.Since(start).Milliseconds()
	result.status, result.detail = judgeRules(resp.StatusCode, entry.Rules.UpCodes)
	result.httpCode = resp.StatusCode
	result.shown = shownCode(resp.StatusCode, result.status, len(entry.Rules.UpCodes) > 0)
	if askFrame {
		if result.status == "up" {
			result.frame = judgeFrame(resp.Header, resp.Request.URL, entry.FrameOrigin)
			if result.frame.State != FrameRefuses && httpInHTTPS(entry.FrameOrigin, parsed, resp.Request.URL) {
				result.frame = FrameVerdict{State: FrameRefuses, Reason: frameHTTPInHTTPS}
			}
		} else {
			// An error page (a proxy's 502, a 404) isn't the site's own answer.
			result.frame = frameErrorPage(result.shown)
		}
	}
	if mustContain && result.status == "up" {
		// The code passed; now the page text. A failed read is never "text
		// not found": it is its own, named failure.
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, maxMatchBody))
		switch {
		case rerr != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
			result.status, result.detail, result.shown = "down", timedOut, shownTimedOut(timeout)
			result.cause = causeTimeout
		case rerr != nil:
			result.status, result.detail = "down", "couldn't read the page: "+errText(rerr)
			result.shown, result.rawLog = shownReadFailed, result.detail
			result.cause = causeReadFailed
		case !containsFold(body, entry.Rules.MustContain):
			result.status, result.detail, result.shown = "down", "text not found in the first 256 KB", ShownMustContainMiss
			result.cause = causeTextMissing
		}
	}
	return result
}

// headNeedsGet says whether a HEAD's outcome should be retried with one GET:
// whenever it didn't come out up, except when a GET can't do better (a bad
// address, an address HOPS never contacts, or the time is already up).
func headNeedsGet(ctx context.Context, resp *http.Response, err error, upCodes []configdoc.CodeRange) bool {
	if err != nil {
		var invalid *invalidRequestError
		if errors.As(err, &invalid) || errors.Is(err, netguard.ErrBlocked) || errors.Is(err, errRedirectPolicy) || ctx.Err() != nil {
			return false
		}
		return true
	}
	status, _ := judgeRules(resp.StatusCode, upCodes)
	return status != "up"
}

// judgeHTTP maps an HTTP status code to a check outcome. 2xx/3xx is up; 401
// and 403 are up too (the service is answering, it just wants a login first)
// with the code kept as detail; any other 4xx is an error; 5xx is down.
func judgeHTTP(code int) (status, detail string) {
	switch {
	case code >= 200 && code < 400:
		return "up", ""
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return "up", "HTTP " + strconv.Itoa(code) + " (asks for login)"
	case code >= 400 && code < 500:
		return "error", "HTTP " + strconv.Itoa(code)
	default:
		return "down", "HTTP " + strconv.Itoa(code)
	}
}

// invalidRequestError marks a request that couldn't even be built (a bad
// address), as opposed to one that was sent and failed.
type invalidRequestError struct{ err error }

func (e *invalidRequestError) Error() string { return e.err.Error() }

// do sends one status-check request through the guarded client.
func (c *Checker) do(ctx context.Context, method, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, &invalidRequestError{err}
	}
	req.Header.Set("User-Agent", "HOPS-StatusChecker/1.0")
	return c.client.Do(req)
}

// isSSH tells whether a tile's address (in any case) gets a TCP connect check: an HTTP request can't work on ssh://.
// The checker and the Dead links scan both ask it.
func isSSH(address string) bool {
	return strings.HasPrefix(strings.ToLower(address), "ssh://")
}

// sshTarget turns ssh://[user@]host[:port] into the host:port to dial; the
// port defaults to 22 and must be 1-65535.
func sshTarget(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "ssh") {
		return "", fmt.Errorf("status check: not an ssh URL")
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("status check: ssh URL has no host")
	}
	port := u.Port()
	if port == "" {
		if strings.HasSuffix(u.Host, ":") {
			return "", fmt.Errorf("status check: ssh URL has an empty port")
		}
		port = "22"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("status check: ssh port %q out of range", port)
	}
	return net.JoinHostPort(host, port), nil
}

// checkTCP probes an ssh:// tile: up means host:port accepted a TCP
// connection within the dashboard's timeout. The dial goes through the same
// SSRF-safe netguard dialer as the HTTP checks (the deny-list is applied to the
// resolved IP); a refused or blocked dial is "down", a malformed URL "error".
func (c *Checker) checkTCP(parent context.Context, entry Entry) statusCheckResult {
	result := statusCheckResult{entryID: entry.ID, status: "error"}
	addr, err := sshTarget(entry.URL)
	if err != nil {
		result.detail = err.Error()
		result.shown = shownBadAddress
		result.cause = causeBadAddress
		return result
	}
	if host, _, _ := net.SplitHostPort(addr); netguard.CheckHost(host) != nil {
		result.detail = "Refused: " + netguard.CheckHost(host).Error()
		result.shown = shownBlocked
		result.cause = causeBlocked
		result.blocked = true
		return result
	}
	timeout := time.Duration(entry.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	start := time.Now()
	conn, err := c.dial(ctx, "tcp", addr, timeout)
	if err != nil {
		result.failRequest(err, false, timeout)
		return result
	}
	conn.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
	result.status = "up"
	result.responseTime = time.Since(start).Milliseconds()
	return result
}

// failRequest records a request (or an SSH connection) that failed before any
// answer: down, its cause (requestCause), the badge's words and the log's.
// redirected: the tile's own address answered and sent the probe on, so a
// refused address is that redirect's failure, not "never contacted".
func (result *statusCheckResult) failRequest(err error, redirected bool, timeout time.Duration) {
	result.status = "down"
	result.detail = failText(err, timeout)
	result.cause = requestCause(err, redirected)
	if shown, known := shownFail(err, timeout); known {
		result.shown = shown
	} else {
		result.shown, result.rawLog = shown, result.detail
	}
	if errors.Is(err, netguard.ErrBlocked) {
		if redirected {
			// The tile's own address answered and sent us to one HOPS
			// never contacts: a failure, as the regular check says.
			result.shown = shownRedirectBlock
		} else {
			result.blocked = true
		}
	}
}

// timedOutText is the failure reason for a check that ran out of time.
func timedOutText(timeout time.Duration) string {
	return "timed out after " + strconv.Itoa(int(timeout/time.Second)) + " s"
}

// failText is a failed request's reason: the timeout text when the error is a
// deadline (context or network timeout), otherwise the error itself.
func failText(err error, timeout time.Duration) string {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return timedOutText(timeout)
	}
	return errText(err)
}

// errText is a failed request's error, kept short for the report.
func errText(err error) string {
	s := err.Error()
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// logRawFailures logs each failure the badge can only call "couldn't connect"
// (its text points to Settings › Logs), once per change of the error so a
// tile that stays down doesn't fill the log every pass.
func (c *Checker) logRawFailures(results []probed) {
	c.rawMu.Lock()
	defer c.rawMu.Unlock()
	if c.rawLogged == nil {
		c.rawLogged = map[string]string{}
	}
	for _, p := range results {
		r := p.res
		if r.rawLog == "" {
			delete(c.rawLogged, r.entryID)
			continue
		}
		if c.rawLogged[r.entryID] == r.rawLog {
			continue
		}
		c.rawLogged[r.entryID] = r.rawLog
		slog.Warn("status check failed", "component", "status", "tile", r.entryID, "error", r.rawLog)
	}
}

// probed is one probe of a pass: the entry as the pass read it (its address and rules, so its result is kept only
// while they are still the tile's), its result, and when the answer came.
type probed struct {
	entry Entry
	res   statusCheckResult
	at    time.Time
}

// pruneResults drops the stored results of tiles that are no longer checked
// (check switched off, tile deleted) so their last result can't resurface as
// current. Tiles still checked (due or not) keep theirs.
func (c *Checker) pruneResults(ids []string) error {
	// The in-memory per-tile log memory goes with the rows (a deleted tile, or
	// one whose checks are off, never stays in it).
	keep := make(map[string]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	c.rawMu.Lock()
	for id := range c.rawLogged {
		if !keep[id] {
			delete(c.rawLogged, id)
		}
	}
	c.rawMu.Unlock()
	n, err := store.PruneUnchecked(context.Background(), c.db, ids)
	if err == nil && n > 0 {
		slog.Debug("status checks: removed the results of tiles no longer checked", "component", "status", "count", n)
	}
	return err
}

// saveBatch writes probed results in one transaction (store.WriteResults), each as its fact (factOf); the
// failing-since clock is kept by the same write. A result for a tile deleted or changed since its probe is skipped:
// that is no failure (the next pass checks the tile as it is now), so it is only logged, at debug.
func (c *Checker) saveBatch(results []probed) error {
	if len(results) == 0 {
		return nil
	}
	rows := make([]store.Result, 0, len(results))
	for _, p := range results {
		f := factOf(p.res)
		r := store.Result{ItemID: p.entry.ID, URL: p.entry.URL, Rules: p.entry.Rules, CheckedAt: p.at,
			Outcome: f.Outcome, HTTPCode: f.HTTPCode, SentTo: f.SentTo}
		if p.res.status == "up" || p.res.httpCode != 0 {
			ms := p.res.responseTime
			r.ResponseMS = &ms
		}
		rows = append(rows, r)
	}
	w, err := store.WriteResults(context.Background(), c.db, rows)
	if err != nil {
		var f *store.Failure
		if errors.As(err, &f) {
			slog.Error("status checks: couldn't save results", "component", "status", "detail", f.Detail())
		}
		return err
	}
	if w.Skipped > 0 {
		slog.Debug("status checks: results skipped, as their tiles were deleted or changed during the check",
			"component", "status", "skipped", w.Skipped, "saved", w.Written)
	}
	return nil
}
