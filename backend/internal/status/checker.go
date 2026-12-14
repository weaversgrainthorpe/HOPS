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
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// tickEvery is how often the loop wakes to look for due entries. Each entry
// carries its own (per-dashboard) interval; a tick only probes those due.
const tickEvery = time.Minute

// redirectedKey marks, in a probe's context, that it followed a redirect.
type redirectedKey struct{}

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
// configdoc.EffectiveStatusChecks in getEntriesFromConfig.
type Entry struct {
	ID   string `json:"id"`
	Type string `json:"type"` // "link" (default), "note" or "sshScript" — notes and SSH scripts are skipped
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

// StatusResult holds the result of a status check
type StatusResult struct {
	EntryID      string `json:"entryId"`
	Status       string `json:"status"`
	ResponseTime int64  `json:"responseTime,omitempty"`
	LastChecked  string `json:"lastChecked"`
}

// Checker handles HTTP status checks for entries. Interval and timeout are
// resolved per dashboard (configdoc.Resolve): a dashboard's own override
// wins, otherwise the global status.* setting applies. A tile is checked when
// it is On and every gate above it is Enabled (configdoc.EffectiveStatusChecks).
type Checker struct {
	db       *sql.DB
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

	// skipAll and skipFrame are set only by LookOnly (dev builds: the look-only preview): the words for every probe
	// this Checker then doesn't make, on the badge and as the Inside HOPS check's reason. "" checks as usual.
	skipAll, skipFrame string
}

// devLookup is the resolver every new Checker starts with: nil (the system
// resolver) in every release build. Only the test server's dev build sets it
// (loopback_only_dev.go, --status-loopback-only), so a test run never looks
// up or contacts a public site, such as the Sample's.
var devLookup netguard.LookupFunc

// NewChecker creates a new status checker driven by the settings service.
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
			// Mark the probe as redirected: a refusal from here on is a
			// failure of a contacted address, not "never contacted".
			if m, ok := req.Context().Value(redirectedKey{}).(*atomic.Bool); ok {
				m.Store(true)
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
			DialContext: c.dialer(0).DialContext,
			// A status check asks "is it reachable and answering", not "is
			// its certificate trusted": self-signed HTTPS (Proxmox, UniFi,
			// TrueNAS, OPNsense…) is the homelab norm. Discovery does the same.
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, // #nosec G402 -- homelab self-signed certs are the norm; status checks only read and send no credentials
			},
		},
	}
}

// dialer is the SSRF-safe dialer used by HTTP and TCP checks.
func (c *Checker) dialer(timeout time.Duration) *netguard.Dialer {
	return &netguard.Dialer{Timeout: timeout, Lookup: c.lookup}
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

// getEntriesFromConfig extracts the entries that should be status-checked:
// link tiles (at any folder depth, never note or SSH script tiles) with a URL whose
// own status check is On and whose global, dashboard, tab and folder gates are
// all Enabled (configdoc.EffectiveStatusChecks), the same rule GET /api/status
// uses for the badge. Interval and timeout are the owning dashboard's
// effective settings. It returns an error
// if the stored config cannot be loaded as a v3 document.
func (c *Checker) getEntriesFromConfig() ([]Entry, error) {
	doc, err := configdoc.Load(c.db)
	if err != nil {
		return nil, err
	}

	var entries []Entry
	eff := map[string]configdoc.Effective{}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if node["kind"] != "tile" {
			return true
		}
		// Note and SSH script tiles, and tiles with no URL, have nothing to check.
		if !configdoc.IsCheckableTile(node) {
			return true
		}
		if id, _ := node["id"].(string); id == "" {
			return true
		}
		if on, _, _ := configdoc.EffectiveStatusChecks(c.settings, dash, tab, path, node); !on {
			return true
		}
		entries = append(entries, c.entryFor(eff, dash, node))
		return true
	})
	return entries, nil
}

// entryFor is the probe Entry for a link tile: its address, its dashboard's
// effective interval and timeout (eff caches Resolve per dashboard), and its
// own rules (a rule timeout wins over the dashboard's).
func (c *Checker) entryFor(eff map[string]configdoc.Effective, dash, node configdoc.Obj) Entry {
	id, _ := node["id"].(string)
	u, _ := node["url"].(string)
	dashID, _ := dash["id"].(string)
	e, ok := eff[dashID]
	if !ok {
		e = configdoc.Resolve(c.settings, dash)
		eff[dashID] = e
	}
	interval := e.StatusCheckIntervalMinutes
	if interval <= 0 {
		interval = 5
	}
	timeout := e.StatusCheckTimeoutSeconds
	if timeout <= 0 {
		timeout = 10
	}
	rules := configdoc.TileRules(node)
	if rules.TimeoutSeconds > 0 {
		timeout = rules.TimeoutSeconds
	}
	return Entry{
		ID: id, Type: "link", URL: u,
		DashboardID: dashID, IntervalMinutes: interval, TimeoutSeconds: timeout,
		Rules: rules,
	}
}

// statusCheckResult holds the result of a single HTTP check
type statusCheckResult struct {
	entryID      string
	status       string
	responseTime int64
	// detail says why a check failed ("HTTP 404", the dial error, …), for
	// HOPS's log only (rawLog); the screens show shown's words (reportWords).
	detail string
	// shown is what the tile's badge says (status_cache.detail): plain
	// words, never the raw error (see shown.go).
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
}

// isFailure: down and error start (or continue) the failing clock; "up"
// clears it; anything else (unknown, checking) leaves it alone.
func isFailure(status string) bool { return status == "down" || status == "error" }

// entryBackoff tracks how many consecutive failures an entry has had
// and when it's eligible to be re-probed (backoffWait: exponential, at most
// MaxBackoff), so a service that stays down is checked less often.
type entryBackoff struct {
	consecutiveFailures int
	skipUntil           time.Time
}

func (c *Checker) checkAllEntries() {
	if c.skipAll != "" {
		return // the look-only preview: no site is asked, and the stored results stay as they are
	}
	c.passMu.Lock()
	defer c.passMu.Unlock()

	entries, err := c.getEntriesFromConfig()
	if err != nil {
		// The config can't be read (migration failed, unreadable, not v3).
		// Probe nothing, but leave the cache alone: pruning on an unknown
		// config would wipe results for tiles that may well still exist.
		// The stored rows keep their own last_checked so consumers can see
		// how old they are. The admin is told (Health.LoadError → a notice).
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
	c.noteSave(c.pruneResults(ids))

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
	out := make(chan statusCheckResult, checkWorkers)
	var wg sync.WaitGroup
	for i := 0; i < checkWorkers && i < len(due); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for e := range jobs {
				res := c.checkEntry(e)
				c.markChecked(e, now)
				c.recordOutcome(e, res.status, now)
				out <- res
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
	batch := make([]statusCheckResult, 0, saveBatch)
	flush := func() {
		if len(batch) > 0 {
			c.logRawFailures(batch)
			c.noteSave(c.saveBatch(batch, now))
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
// has elapsed since the last probe.
func (c *Checker) isDue(e Entry, now time.Time) bool {
	c.lastMu.Lock()
	defer c.lastMu.Unlock()
	last, ok := c.lastChecked[e.ID]
	if !ok {
		return true
	}
	return now.Sub(last) >= time.Duration(e.IntervalMinutes)*time.Minute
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
// expired. Called before each check pass; failures that are still
// within their cooldown are skipped without making an HTTP request.
func (c *Checker) shouldSkip(entryID string, now time.Time) bool {
	c.backoffMu.Lock()
	defer c.backoffMu.Unlock()
	b := c.backoff[entryID]
	if b == nil {
		return false
	}
	return now.Before(b.skipUntil)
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
	if c.skipAll != "" {
		// The look-only preview: every probe, whoever asks (the passes, Check all links now, the Inside HOPS check).
		return statusCheckResult{entryID: entry.ID, status: "unknown", shown: c.skipAll, frame: frameUnknown(c.skipFrame)}
	}
	result := statusCheckResult{entryID: entry.ID, status: "up"}

	// ssh:// tiles get a TCP connect check (an HTTP request can't work on them).
	if strings.HasPrefix(strings.ToLower(entry.URL), "ssh://") {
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

	start := time.Now()

	timeout := time.Duration(entry.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var redirected atomic.Bool
	ctx = context.WithValue(ctx, redirectedKey{}, &redirected)
	timedOut := timedOutText(timeout)
	mustContain := entry.Rules.MustContain != ""

	var resp *http.Response
	if mustContain || askFrame {
		// One GET: the body is needed, so HEAD would only waste a request; or
		// the frame question, whose headers are a GET's (a browser's window
		// asks with GET). Without "page must contain" its body is never read.
		resp, err = c.do(ctx, http.MethodGet, entry.URL)
	} else {
		resp, err = c.do(ctx, http.MethodHead, entry.URL)
		if headNeedsGet(ctx, resp, err, entry.Rules.UpCodes) {
			// Many devices and apps mishandle HEAD (refuse it, drop the
			// connection, answer 400/404) while a browser's GET works: any
			// HEAD that isn't up gets one GET, and the GET decides.
			if err == nil {
				resp.Body.Close() // #nosec G104 -- Close on a HEAD response with no body; nothing was written
			}
			resp, err = c.do(ctx, http.MethodGet, entry.URL)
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
	conn, err := c.dialer(timeout).DialContext(ctx, "tcp", addr)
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
func (c *Checker) logRawFailures(results []statusCheckResult) {
	c.rawMu.Lock()
	defer c.rawMu.Unlock()
	if c.rawLogged == nil {
		c.rawLogged = map[string]string{}
	}
	for _, r := range results {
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

// pruneResults drops cached rows, and failing-since rows, for tiles that are
// no longer checked (check switched off, tile deleted) so their last result
// can't resurface as current. Tiles still checked (due or not) keep theirs.
func (c *Checker) pruneResults(ids []string) error {
	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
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
	prune := "DELETE FROM status_cache"
	if len(args) > 0 {
		prune += " WHERE entry_id NOT IN (?" + strings.Repeat(",?", len(args)-1) + ")" // #nosec G202 -- only ? placeholder lists or a fixed/quote-escaped table name, never user input
	}
	if _, err := tx.Exec(prune, args...); err != nil {
		tx.Rollback() // #nosec G104 -- Rollback on an error path; the original error is returned
		return fmt.Errorf("prune status cache: %w", err)
	}
	if _, err := tx.Exec(strings.Replace(prune, "status_cache", "status_failing", 1), args...); err != nil {
		tx.Rollback() // #nosec G104 -- Rollback on an error path; the original error is returned
		return fmt.Errorf("prune failing-since rows: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit prune: %w", err)
	}
	return nil
}

// saveBatch writes probed results in one transaction, and keeps the
// failing-since clock (status_failing) in the same transaction.
func (c *Checker) saveBatch(results []statusCheckResult, now time.Time) error {
	if len(results) == 0 {
		return nil
	}
	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	at := hopstime.Stamp(now)
	for _, r := range results {
		var err error
		switch {
		case r.status == "up":
			_, err = tx.Exec("DELETE FROM status_failing WHERE entry_id = ?", r.entryID)
		case isFailure(r.status):
			_, err = tx.Exec(`INSERT INTO status_failing (entry_id, since, last_error, last_checked) VALUES (?, ?, ?, ?)
				ON CONFLICT(entry_id) DO UPDATE SET last_error = excluded.last_error, last_checked = excluded.last_checked`,
				r.entryID, at, reportWords(r), at)
		}
		if err != nil {
			tx.Rollback() // #nosec G104 -- Rollback on an error path; the original error is returned
			return fmt.Errorf("update failing-since row for %s: %w", r.entryID, err)
		}
	}
	stmt, err := tx.Prepare(`
		INSERT OR REPLACE INTO status_cache (entry_id, status, response_time, last_checked, detail)
		VALUES (?, ?, ?, ` + hopstime.SQLNow + `, ?)
	`)
	if err != nil {
		tx.Rollback() // #nosec G104 -- Rollback on an error path; the original error is returned
		return fmt.Errorf("prepare: %w", err)
	}
	defer stmt.Close()
	for _, r := range results {
		if _, err := stmt.Exec(r.entryID, r.status, r.responseTime, r.shown); err != nil {
			tx.Rollback() // #nosec G104 -- Rollback on an error path; the original error is returned
			return fmt.Errorf("save result for %s: %w", r.entryID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
