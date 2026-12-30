// Package updatecheck asks GitHub for the latest full release of HOPS, so
// About HOPS can say whether a newer one exists (and the ⓘ button can show a
// dot to a signed-in admin).
//
// What is sent: one GET to the GitHub API's "latest release" address, with
// the User-Agent "HOPS/<version>" and nothing else about the user or this
// server. GitHub sees this server's IP address.
//
// On demand only (tenet 10, "never phones home"): HOPS never asks GitHub by
// itself. No timer, no check at start-up, nothing from Status(), nothing for a
// visitor. The one outbound call is CheckNow, an admin pressing Check now in
// About HOPS. TestStatusNeverCallsClient guards that. The last result (good or
// failed) is kept in memory and in the database, with its time, so About HOPS
// can say what was found and when.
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
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The address asked, and where a release's page is.
const (
	LatestReleaseURL  = "https://api.github.com/repos/weaversgrainthorpe/HOPS/releases/latest"
	releasePagePrefix = "https://github.com/weaversgrainthorpe/HOPS/releases/tag/"
)

// Timings.
const (
	maxTagLen     = 64               // a longer tag_name is refused as unreadable
	Timeout       = 10 * time.Second // one check gives up after this
	CheckNowEvery = time.Minute      // Check now: at most once this often
	maxBody       = 1 << 20          // GitHub's answer is read up to this many bytes
)

// The states of an answer.
const (
	StateNewer    = "newer"
	StateCurrent  = "current"
	StateAhead    = "ahead" // this HOPS is newer than GitHub's latest full release
	StateNever    = "never" // HOPS has never been asked to check: nothing known yet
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
	ErrTextTimeout     = "GitHub didn't answer within 10 seconds"
	ErrTextBlocked     = "HOPS didn't contact GitHub, because the name server this computer uses gave GitHub's name an address HOPS never connects to. Check that name server, then click Check now again"
	ErrTextRateLimited = "GitHub is limiting how often it can be asked. Try again in an hour"
	ErrTextUnreadable  = "GitHub's answer couldn't be read"
	ErrTextNoClient    = "this HOPS has no way to reach GitHub (a fault in HOPS)"
	// ErrTextUnread is a failed state's detail when HOPS couldn't read, at start, what its last check found (Unread).
	ErrTextUnread = "HOPS couldn't read what its last check found"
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
	// Unread: HOPS couldn't read, at start, what its last check found, and no check has been made since (State is
	// then "failed", never "never": R3).
	Unread bool `json:"unread,omitempty"`
	// NotKept: the latest check's answer couldn't be saved, so after a restart About HOPS shows the one before it.
	NotKept bool `json:"notKept,omitempty"`
}

// record is what is kept between checks (in memory; the database keeps it as the store's version_check row).
type record struct {
	Latest    string
	URL       string
	CheckedAt time.Time
	Error     string
	FailedAt  time.Time
	// Failed: the last try failed (Error, FailedAt). Said by the record, never worked out by comparing the two times:
	// a time kept before the computer's clock went back is later than a try made since.
	Failed bool
}

// Checker asks GitHub, remembers the answer and says what it means.
type Checker struct {
	current string
	db      *sql.DB
	now     func() time.Time
	url     string
	timeout time.Duration

	mu         sync.Mutex
	client     *http.Client
	rec        record
	unread     bool          // the last check couldn't be read at start, and none has been made since
	notKept    bool          // the latest check's answer couldn't be saved
	running    chan struct{} // closed when the check under way ends; nil when none is
	lastManual time.Time
	base       context.Context // cancelled by Stop: a check under way gives up
	cancel     context.CancelFunc
	stopped    bool
}

// New makes a Checker for this HOPS's version. db, HOPS's database (hops.db; nil keeps nothing, in tests), keeps
// the answer across restarts. The HTTP client
// is set with SetClient: until then every check fails visibly, so a test can
// never reach GitHub by accident.
func New(current string, db *sql.DB) *Checker {
	return newChecker(current, db, time.Now)
}

func newChecker(current string, db *sql.DB, now func() time.Time) *Checker {
	c := &Checker{current: current, db: db, now: now, url: LatestReleaseURL, timeout: Timeout}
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
			req.Header.Del("Referer") // no request HOPS makes by itself says where it came from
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

// Status is the answer HOPS already has, from memory. It never asks GitHub
// (never anything but CheckNow does). With no check yet it says "never".
func (c *Checker) Status() Result {
	c.mu.Lock()
	defer c.mu.Unlock()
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

// CheckNow (an admin's Check now) is the only thing that asks GitHub. It asks
// at once, at most once every CheckNowEvery, and waits for the answer (or
// ctx). It returns ErrTooSoon with the time left when asked again too soon.
func (c *Checker) CheckNow(ctx context.Context) (Result, time.Duration, error) {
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
			c.rec.Error, c.rec.FailedAt, c.rec.Failed = "", time.Time{}, false
		} else {
			c.rec.Error, c.rec.FailedAt, c.rec.Failed = errText, at, true
			slog.Warn("couldn't check GitHub for a newer HOPS", "component", "updatecheck", "error", errText)
		}
		c.unread = false
		c.mu.Unlock()
		kept := c.save(at, latest, page, errText) // before the waiters wake, so a restart right after keeps it
		c.mu.Lock()
		c.notKept = !kept
		c.running = nil
		close(done)
		c.mu.Unlock()
	}()
	return done
}

// resultLocked says what the record means. c.mu is held.
func (c *Checker) resultLocked() Result {
	r := Result{State: StateChecking, Current: c.current, NotKept: c.notKept}
	if !c.rec.CheckedAt.IsZero() {
		at := c.rec.CheckedAt
		r.Latest, r.URL, r.CheckedAt = c.rec.Latest, c.rec.URL, &at
	}
	if c.running != nil {
		return r
	}
	if c.rec.Failed {
		at := c.rec.FailedAt
		r.State, r.Error, r.FailedAt = StateFailed, c.rec.Error, &at
		r.Stale = r.CheckedAt != nil
		return r
	}
	if c.unread {
		r.State, r.Error, r.Unread = StateFailed, ErrTextUnread, true // never "never checked" (R3)
		return r
	}
	if r.CheckedAt == nil {
		r.State = StateNever // never asked: said as such, never an invented answer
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
		return "", "", ErrTextRateLimited
	case resp.StatusCode != http.StatusOK:
		return "", "", fmt.Sprintf("GitHub had a problem (error %d). Try again later", resp.StatusCode)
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
	// The plain words go to the page; the raw error (the refused address, the network error) to Settings › Logs.
	slog.Warn("update check: the request to GitHub failed", "component", "updatecheck", "error", err)
	if errors.Is(err, netguard.ErrBlocked) {
		return ErrTextBlocked
	}
	// Before the timeouts: a name server that doesn't answer is a timeout too, and GitHub was never asked.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return ErrTextDNS
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTextTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return ErrTextTimeout
	}
	if plainerr.ConnRefused(err) {
		return ErrTextRefused
	}
	if plainerr.NetUnreachable(err) || plainerr.HostUnreachable(err) {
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

// load reads the last answer from the store's version_check row (store.ReadVersionCheck): the last try (ok or
// failed, with its words) and the last answer that worked, with when it was known.
func (c *Checker) load() {
	if c.db == nil {
		return
	}
	v, err := store.ReadVersionCheck(context.Background(), c.db)
	if err != nil {
		// About HOPS says so (Unread), never "never checked".
		slog.Error("couldn't read the last GitHub version check", "component", "updatecheck", "error", err)
		c.unread = true
		return
	}
	var rec record
	if v.LatestVersion != "" {
		rec.Latest, rec.URL, rec.CheckedAt = v.LatestVersion, v.LatestURL, time.UnixMilli(v.LatestKnownAt).UTC()
	}
	if v.LastTry == "failed" {
		rec.Error, rec.FailedAt, rec.Failed = v.FailureDetail, time.UnixMilli(v.LastTryAt).UTC(), true
	}
	// A record later than now (the clock went back since) is kept with its own time, never dropped as "never
	// checked" (R3); nothing waits on it: Check now's limit is this run's own (lastManual).
	c.rec = rec
}

// save keeps one try's outcome in the store's version_check row: a check that worked with the latest release it
// found, or a failure with its words (the last answer that worked is kept beside it). It says whether it was kept
// (About HOPS says when it wasn't: NotKept).
func (c *Checker) save(at time.Time, latest, page, errText string) bool {
	if c.db == nil {
		return true
	}
	ctx := context.Background()
	var err error
	if errText == "" {
		err = store.RecordVersionOK(ctx, c.db, at.UnixMilli(), latest, page)
	} else {
		err = store.RecordVersionFailed(ctx, c.db, at.UnixMilli(), errText)
	}
	if err != nil {
		slog.Error("couldn't keep the GitHub version check", "component", "updatecheck", "error", err)
		return false
	}
	return true
}
