// Package updatecheck asks GitHub for the latest full release of HOPS, so
// About HOPS can say whether a newer one exists (and the ⓘ button can show a
// dot to a signed-in admin).
//
// What is sent: one GET to the GitHub API's "latest release" address, with
// the User-Agent "HOPS/<version>" and nothing else about the user or this
// server. GitHub sees this server's IP address. When the "Check GitHub for a
// newer HOPS" setting is off, nothing is ever sent.
//
// Pi Zero tenet: there is no timer and no background loop. A check runs (in
// one short-lived goroutine) only when a signed-in admin's page asks for the
// answer and the last good answer is at least Interval old (a failed try:
// RetryAfterFailure), or an admin presses Check now. Anyone else only reads
// what HOPS already knows. The last
// good answer and the last failure are kept in memory and in the database,
// so a restart doesn't ask again at once.
//
// No silent failures: every outcome is a distinct State. A failed try never
// hides behind an older good answer: the answer says "failed", with the
// older answer marked Stale.
package updatecheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// The address asked, and where a release's page is.
const (
	LatestReleaseURL  = "https://api.github.com/repos/weaversgrainthorpe/HOPS/releases/latest"
	releasePagePrefix = "https://github.com/weaversgrainthorpe/HOPS/releases/tag/"
)

// Timings.
const (
	Interval          = 12 * time.Hour   // at most one automatic check this often after a good answer
	RetryAfterFailure = time.Hour        // after a failed try, the next automatic one waits this long
	maxTagLen         = 64               // a longer tag_name is refused as unreadable
	Timeout       = 10 * time.Second // one check gives up after this
	CheckNowEvery = time.Minute      // Check now: at most once this often
	maxBody       = 1 << 20          // GitHub's answer is read up to this many bytes
)

// The states of an answer.
const (
	StateNewer    = "newer"
	StateCurrent  = "current"
	StateAhead    = "ahead" // this HOPS is newer than GitHub's latest full release
	StateOff      = "off"
	StateFailed   = "failed"
	StateChecking = "checking"
)

// The plain-words errors.
const (
	ErrTextUnreachable = "couldn't reach GitHub"
	ErrTextDNS         = "couldn't reach GitHub (couldn't look up api.github.com)"
	ErrTextRefused     = "couldn't reach GitHub (the connection was refused)"
	ErrTextNoRoute     = "couldn't reach GitHub (no network route to it; is this server online?)"
	ErrTextCert        = "couldn't reach GitHub (GitHub's certificate couldn't be checked; is the server's clock right, or is a proxy in the way?)"
	ErrTextTimeout    = "GitHub didn't answer within 10 seconds"
	ErrTextBlocked    = "HOPS's network rules refused the connection to GitHub"
	ErrTextUnreadable = "GitHub's answer couldn't be read"
	ErrTextNoClient   = "this HOPS has no way to reach GitHub (a fault in HOPS)"
)

// ErrTooSoon is returned by CheckNow within CheckNowEvery of the last one.
var ErrTooSoon = errors.New("checked less than a minute ago")

// Result is the answer GET /api/version/latest gives.
type Result struct {
	State string `json:"state"`
	// Current is this HOPS's own version.
	Current string `json:"current"`
	// Latest, URL and CheckedAt are the last good answer (if any): the
	// version, its release page, and when GitHub gave it.
	Latest    string     `json:"latest,omitempty"`
	URL       string     `json:"url,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	// Error and FailedAt are the most recent failed try, when it is newer
	// than the last good answer (State is then "failed").
	Error    string     `json:"error,omitempty"`
	FailedAt *time.Time `json:"failedAt,omitempty"`
	// Stale is true when the last good answer is older than the most recent
	// failed try: Latest is then only the last known version.
	Stale bool `json:"stale"`
}

// record is what is kept between checks (and in the database).
type record struct {
	Latest    string    `json:"latest,omitempty"`
	URL       string    `json:"url,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
	Error     string    `json:"error,omitempty"`
	FailedAt  time.Time `json:"failedAt"`
}

func (r record) lastTry() time.Time {
	if r.FailedAt.After(r.CheckedAt) {
		return r.FailedAt
	}
	return r.CheckedAt
}

// nextDue is when the next automatic check may run: Interval after a good
// answer, RetryAfterFailure after a failed try (a server that started before
// its network was up recovers within the hour).
func (r record) nextDue() time.Time {
	if r.FailedAt.After(r.CheckedAt) {
		return r.FailedAt.Add(RetryAfterFailure)
	}
	return r.CheckedAt.Add(Interval)
}

// Checker asks GitHub, remembers the answer and says what it means.
type Checker struct {
	current string
	enabled func() bool
	db      *sql.DB
	now     func() time.Time
	url     string
	timeout time.Duration

	mu         sync.Mutex
	client     *http.Client
	rec        record
	running    chan struct{} // closed when the check under way ends; nil when none is
	lastManual time.Time
	base       context.Context // cancelled by Stop: a check under way gives up
	cancel     context.CancelFunc
	stopped    bool
}

// New makes a Checker for this HOPS's version. enabled reads the setting;
// db (may be nil in tests) keeps the answer across restarts. The HTTP client
// is set with SetClient: until then every check fails visibly, so a test can
// never reach GitHub by accident.
func New(current string, enabled func() bool, db *sql.DB) *Checker {
	return newChecker(current, enabled, db, time.Now)
}

func newChecker(current string, enabled func() bool, db *sql.DB, now func() time.Time) *Checker {
	c := &Checker{current: current, enabled: enabled, db: db, now: now, url: LatestReleaseURL, timeout: Timeout}
	c.base, c.cancel = context.WithCancel(context.Background())
	c.load()
	return c
}

// SetClient sets the HTTP client checks use (DefaultClient in main.go; a
// fake in tests).
func (c *Checker) SetClient(client *http.Client) {
	c.mu.Lock()
	c.client = client
	c.mu.Unlock()
}

// DefaultClient is the client HOPS uses: it dials through netguard (HOPS's
// outbound policy), times out after Timeout, keeps no idle connection and
// follows at most three https redirects.
func DefaultClient() *http.Client {
	return &http.Client{
		Timeout: Timeout,
		Transport: &http.Transport{
			DialContext:           (&netguard.Dialer{Timeout: Timeout}).DialContext,
			TLSHandshakeTimeout:   Timeout,
			ResponseHeaderTimeout: Timeout,
			DisableKeepAlives:     true,
			ForceAttemptHTTP2:     true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("redirect away from https")
			}
			return nil
		},
	}
}

// Status is the answer HOPS already has; it never asks GitHub. With no
// answer yet it says so (failed, "HOPS hasn't asked GitHub yet").
func (c *Checker) Status() Result { return c.status(false) }

// StatusRefresh is Status for a signed-in admin's page: when checking is on
// and the next check is due (or there has been none), it starts one and
// says "checking".
func (c *Checker) StatusRefresh() Result { return c.status(true) }

func (c *Checker) status(refresh bool) Result {
	if !c.enabled() {
		return Result{State: StateOff, Current: c.current}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if refresh && c.running == nil && !c.stopped && !c.now().Before(c.rec.nextDue()) {
		c.startLocked()
	}
	return c.resultLocked()
}

// Stop makes a check under way give up and waits for it to end (before the
// database closes); no check starts afterwards.
func (c *Checker) Stop() {
	c.mu.Lock()
	c.stopped = true
	done := c.running
	c.mu.Unlock()
	c.cancel()
	if done != nil {
		<-done
	}
}

// CheckNow (an admin's Check now) asks GitHub at once, at most once every
// CheckNowEvery, and waits for the answer (or ctx). It returns ErrTooSoon
// with the time left when asked again too soon. When checking is off it
// sends nothing and answers "off".
func (c *Checker) CheckNow(ctx context.Context) (Result, time.Duration, error) {
	if !c.enabled() {
		return Result{State: StateOff, Current: c.current}, 0, nil
	}
	c.mu.Lock()
	now := c.now()
	if !c.lastManual.IsZero() {
		if left := c.lastManual.Add(CheckNowEvery).Sub(now); left > 0 {
			c.mu.Unlock()
			return Result{}, left, ErrTooSoon
		}
	}
	if c.stopped {
		c.mu.Unlock()
		return c.Status(), 0, nil
	}
	c.lastManual = now
	done := c.running
	if done == nil {
		done = c.startLocked()
	}
	c.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.resultLocked(), 0, nil
}

// startLocked starts one check in the background. c.mu is held.
func (c *Checker) startLocked() chan struct{} {
	done := make(chan struct{})
	c.running = done
	client := c.client
	go func() {
		latest, page, errText := c.fetch(client)
		if c.base.Err() != nil { // stopping: nothing learnt, nothing kept
			c.mu.Lock()
			c.running = nil
			close(done)
			c.mu.Unlock()
			return
		}
		c.mu.Lock()
		at := c.now()
		if errText == "" {
			c.rec.Latest, c.rec.URL, c.rec.CheckedAt = latest, page, at
		} else {
			c.rec.Error, c.rec.FailedAt = errText, at
			slog.Warn("couldn't check GitHub for a newer HOPS", "component", "updatecheck", "error", errText)
		}
		rec := c.rec
		c.mu.Unlock()
		c.save(rec) // before the waiters wake, so a restart right after keeps it
		c.mu.Lock()
		c.running = nil
		close(done)
		c.mu.Unlock()
	}()
	return done
}

// resultLocked says what the record means. c.mu is held.
func (c *Checker) resultLocked() Result {
	r := Result{State: StateChecking, Current: c.current}
	if !c.rec.CheckedAt.IsZero() {
		at := c.rec.CheckedAt
		r.Latest, r.URL, r.CheckedAt = c.rec.Latest, c.rec.URL, &at
	}
	if c.running != nil {
		return r
	}
	if !c.rec.FailedAt.IsZero() && c.rec.FailedAt.After(c.rec.CheckedAt) {
		at := c.rec.FailedAt
		r.State, r.Error, r.FailedAt = StateFailed, c.rec.Error, &at
		r.Stale = r.CheckedAt != nil
		return r
	}
	if r.CheckedAt == nil {
		// Never asked and nothing under way (a signed-out read before an admin's page has
		// asked). Said, never an invented answer.
		r.State, r.Error = StateFailed, "HOPS hasn't asked GitHub yet"
		return r
	}
	latest, ok := parseSemver(c.rec.Latest)
	if !ok { // a stored answer that no longer parses: never shown as an answer
		r.State, r.Error = StateFailed, fmt.Sprintf("GitHub's latest release has a version HOPS can't read (%s)", c.rec.Latest)
		return r
	}
	running, ok := parseSemver(c.current)
	if !ok {
		r.State, r.Error = StateFailed, fmt.Sprintf("this HOPS's own version can't be read (%s)", c.current)
		return r
	}
	switch c := compare(latest, running.asRunning()); {
	case c > 0:
		r.State = StateNewer
	case c < 0:
		r.State = StateAhead
	default:
		r.State = StateCurrent
	}
	return r
}

// fetch asks GitHub once. It returns the latest version and its page, or a
// plain-words error.
func (c *Checker) fetch(client *http.Client) (latest, page, errText string) {
	if client == nil {
		return "", "", ErrTextNoClient
	}
	ctx, cancel := context.WithTimeout(c.base, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return "", "", ErrTextUnreadable
	}
	// Generic: the version only, nothing about the user.
	req.Header.Set("User-Agent", "HOPS/"+c.current)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", transportError(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return "", "", fmt.Sprintf("GitHub answered %d (rate limit)", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return "", "", fmt.Sprintf("GitHub answered %d", resp.StatusCode)
	}
	var body struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&body); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", "", ErrTextTimeout
		}
		return "", "", ErrTextUnreadable
	}
	if body.TagName == "" {
		return "", "", ErrTextUnreadable
	}
	v, ok := parseSemver(body.TagName)
	if !ok || len(body.TagName) > maxTagLen {
		return "", "", fmt.Sprintf("GitHub's latest release has a version HOPS can't read (%s)", shortTag(body.TagName))
	}
	// The page is built here, never taken from the answer.
	return v.String(), releasePagePrefix + url.PathEscape(body.TagName), ""
}

// shortTag is a tag as an error shows it: at most 40 characters, cut on a
// character boundary.
func shortTag(tag string) string {
	if utf8.RuneCountInString(tag) <= 40 {
		return tag
	}
	return string([]rune(tag)[:40]) + "…"
}

// transportError puts a failure to get an answer in plain words. It never
// claims more than it knows: a DNS failure or a refused connection isn't
// "no internet".
func transportError(err error) string {
	if errors.Is(err, netguard.ErrBlocked) {
		return ErrTextBlocked
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTextTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return ErrTextTimeout
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return ErrTextDNS
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return ErrTextRefused
	}
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) {
		return ErrTextNoRoute
	}
	var (
		unknownCA x509.UnknownAuthorityError
		invalid   x509.CertificateInvalidError
		hostname  x509.HostnameError
		verify    *tls.CertificateVerificationError
		record    tls.RecordHeaderError
	)
	if errors.As(err, &unknownCA) || errors.As(err, &invalid) || errors.As(err, &hostname) ||
		errors.As(err, &verify) || errors.As(err, &record) {
		return ErrTextCert
	}
	return ErrTextUnreachable
}

// The database row: one, holding the record as JSON.
const schema = `CREATE TABLE IF NOT EXISTS version_check (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	data       TEXT NOT NULL,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
)`

func (c *Checker) load() {
	if c.db == nil {
		return
	}
	if _, err := c.db.Exec(schema); err != nil {
		slog.Error("couldn't make the table that keeps the GitHub version check; HOPS will ask GitHub again after each restart",
			"component", "updatecheck", "error", err)
		return
	}
	var data string
	err := c.db.QueryRow(`SELECT data FROM version_check WHERE id = 1`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		slog.Error("couldn't read the last GitHub version check; HOPS will ask again", "component", "updatecheck", "error", err)
		return
	}
	var rec record
	if err := json.Unmarshal([]byte(data), &rec); err != nil {
		slog.Error("the last GitHub version check is unreadable; HOPS will ask again", "component", "updatecheck", "error", err)
		return
	}
	// A record from the future (a clock that went back) would block checks: ask again.
	if rec.lastTry().After(c.now().Add(time.Minute)) {
		return
	}
	c.rec = rec
}

func (c *Checker) save(rec record) {
	if c.db == nil {
		return
	}
	data, err := json.Marshal(rec)
	if err == nil {
		_, err = c.db.Exec(`INSERT INTO version_check (id, data, updated_at) VALUES (1, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, string(data))
	}
	if err != nil {
		slog.Error("couldn't keep the GitHub version check; HOPS will ask again after a restart", "component", "updatecheck", "error", err)
	}
}
