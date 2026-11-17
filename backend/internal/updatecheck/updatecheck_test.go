package updatecheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	_ "modernc.org/sqlite"
)

// fakeGitHub answers in place of GitHub: no test ever sends a real request.
type fakeGitHub struct {
	mu     sync.Mutex
	calls  int32
	reqs   []*http.Request
	answer func(req *http.Request) (*http.Response, error)
}

func (f *fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	atomic.AddInt32(&f.calls, 1)
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return f.answer(req)
}

func (f *fakeGitHub) n() int { return int(atomic.LoadInt32(&f.calls)) }

func tagAnswer(status int, body string) func(*http.Request) (*http.Response, error) {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}
}

func release(tag string) func(*http.Request) (*http.Response, error) {
	return tagAnswer(200, fmt.Sprintf(`{"tag_name":%q,"html_url":"https://evil.invalid/x","prerelease":false}`, tag))
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newTestChecker(t *testing.T, current string, on *atomic.Bool, db *sql.DB, gh *fakeGitHub, clk *clock) *Checker {
	t.Helper()
	c := newChecker(current, on.Load, db, clk.now)
	c.timeout = 200 * time.Millisecond
	c.SetClient(&http.Client{Transport: gh})
	return c
}

func memDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func onSetting(v bool) *atomic.Bool {
	b := &atomic.Bool{}
	b.Store(v)
	return b
}

func startClock() *clock { return &clock{t: time.Date(2026, 11, 17, 10, 42, 0, 0, time.UTC)} }

// settle asks for the status and waits until the check it started has ended.
func settle(t *testing.T, c *Checker) Result {
	t.Helper()
	c.StatusRefresh()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		running := c.running
		c.mu.Unlock()
		if running == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check never ended")
		}
		<-running
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.resultLocked()
}

func TestStates(t *testing.T) {
	cases := []struct {
		name, current, tag, state, latest string
	}{
		{"newer", "3.2.0", "v3.2.1", StateNewer, "3.2.1"},
		{"current", "3.2.0", "v3.2.0", StateCurrent, "3.2.0"},
		{"older on GitHub is ahead", "3.3.0", "v3.2.1", StateAhead, "3.2.1"},
		{"dev build of the same release is current", "3.2.0-dev.57.c4fcfa41", "v3.2.0", StateCurrent, "3.2.0"},
		{"dev build ahead of GitHub", "3.2.0-dev.57.c4fcfa41", "v3.1.0", StateAhead, "3.1.0"},
		{"dev build, a newer release", "3.2.0-dev.57.c4fcfa41", "v3.2.1", StateNewer, "3.2.1"},
		{"rc of the release is behind it", "3.2.0-rc1", "v3.2.0", StateNewer, "3.2.0"},
		{"no v prefix", "3.2.0", "3.10.0", StateNewer, "3.10.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gh := &fakeGitHub{answer: release(tc.tag)}
			c := newTestChecker(t, tc.current, onSetting(true), nil, gh, startClock())
			if r := c.StatusRefresh(); r.State != StateChecking {
				t.Fatalf("first answer = %q, want checking", r.State)
			}
			r := settle(t, c)
			if r.State != tc.state || r.Latest != tc.latest || r.Stale || r.Error != "" {
				t.Fatalf("got %+v, want state %s latest %s", r, tc.state, tc.latest)
			}
			if r.URL != "https://github.com/weaversgrainthorpe/HOPS/releases/tag/"+tc.tag {
				t.Fatalf("url %q: built by HOPS, never taken from the answer", r.URL)
			}
			if r.CheckedAt == nil || r.Current != tc.current {
				t.Fatalf("checkedAt/current missing: %+v", r)
			}
		})
	}
}

func TestRequestIsGeneric(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.0")}
	c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, startClock())
	settle(t, c)
	if gh.n() != 1 {
		t.Fatalf("%d requests, want 1", gh.n())
	}
	req := gh.reqs[0]
	if req.URL.String() != LatestReleaseURL || req.Method != http.MethodGet {
		t.Fatalf("asked %s %s", req.Method, req.URL)
	}
	if ua := req.Header.Get("User-Agent"); ua != "HOPS/3.2.0" {
		t.Fatalf("User-Agent %q", ua)
	}
	for k := range req.Header {
		if k != "User-Agent" && k != "Accept" {
			t.Fatalf("unexpected header %s sent to GitHub", k)
		}
	}
}

func TestOffSendsNothing(t *testing.T) {
	gh := &fakeGitHub{answer: release("v9.9.9")}
	on := onSetting(false)
	c := newTestChecker(t, "3.2.0", on, nil, gh, startClock())
	for i := 0; i < 3; i++ {
		if r := c.StatusRefresh(); r.State != StateOff || r.Latest != "" {
			t.Fatalf("got %+v, want off", r)
		}
		r, _, err := c.CheckNow(context.Background())
		if err != nil || r.State != StateOff {
			t.Fatalf("CheckNow while off: %+v %v", r, err)
		}
	}
	if gh.n() != 0 {
		t.Fatalf("%d requests sent while off", gh.n())
	}
}

func TestCacheTwelveHours(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, clk)
	settle(t, c)
	clk.add(11*time.Hour + 59*time.Minute)
	if r := settle(t, c); r.State != StateNewer {
		t.Fatalf("got %+v", r)
	}
	if gh.n() != 1 {
		t.Fatalf("asked %d times within 12 hours, want 1", gh.n())
	}
	clk.add(time.Minute)
	gh.answer = release("v3.2.2")
	if r := c.StatusRefresh(); r.State != StateChecking {
		t.Fatalf("after 12 hours: %+v, want checking", r)
	}
	if r := settle(t, c); r.Latest != "3.2.2" || gh.n() != 2 {
		t.Fatalf("after 12 hours: %+v, %d requests", r, gh.n())
	}
}

func TestPersistsAcrossRestart(t *testing.T) {
	db := memDB(t)
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", onSetting(true), db, gh, clk)
	settle(t, c)

	// A restart an hour later: the kept answer, no new request.
	clk.add(time.Hour)
	gh2 := &fakeGitHub{answer: release("v9.9.9")}
	c2 := newTestChecker(t, "3.2.0", onSetting(true), db, gh2, clk)
	r := c2.StatusRefresh()
	if r.State != StateNewer || r.Latest != "3.2.1" || gh2.n() != 0 {
		t.Fatalf("after restart: %+v, %d requests", r, gh2.n())
	}
	// A failure is kept too.
	clk.add(12 * time.Hour)
	gh2.answer = tagAnswer(500, "")
	settle(t, c2)
	c3 := newTestChecker(t, "3.2.0", onSetting(true), db, &fakeGitHub{answer: release("v9.9.9")}, clk)
	r = c3.StatusRefresh()
	if r.State != StateFailed || r.Error != "GitHub answered 500" || !r.Stale || r.Latest != "3.2.1" {
		t.Fatalf("after restart with a failure kept: %+v", r)
	}
}

func TestFailures(t *testing.T) {
	cases := []struct {
		name   string
		answer func(*http.Request) (*http.Response, error)
		want   string
	}{
		{"unknown transport failure", func(*http.Request) (*http.Response, error) {
			return nil, errors.New("something broke")
		}, "couldn't reach GitHub"},
		{"DNS", func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "api.github.com", IsNotFound: true}}
		}, "couldn't reach GitHub (couldn't look up api.github.com)"},
		{"refused", func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
		}, "couldn't reach GitHub (the connection was refused)"},
		{"no route", func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}
		}, ErrTextNoRoute},
		{"host unreachable", func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}
		}, ErrTextNoRoute},
		{"certificate", func(*http.Request) (*http.Response, error) {
			return nil, &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}
		}, ErrTextCert},
		{"certificate expired (wrong clock)", func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("tls: %w", x509.CertificateInvalidError{Reason: x509.Expired})
		}, ErrTextCert},
		{"timeout", func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}, "GitHub didn't answer within 10 seconds"},
		{"refused by netguard", func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("dial: %w", netguard.ErrBlocked)
		}, ErrTextBlocked},
		{"403 rate limit", tagAnswer(403, `{"message":"API rate limit exceeded"}`), "GitHub answered 403 (rate limit)"},
		{"429 rate limit", tagAnswer(429, ``), "GitHub answered 429 (rate limit)"},
		{"404", tagAnswer(404, `{"message":"Not Found"}`), "GitHub answered 404"},
		{"not JSON", tagAnswer(200, `<html>proxy</html>`), "GitHub's answer couldn't be read"},
		{"no tag", tagAnswer(200, `{"name":"x"}`), "GitHub's answer couldn't be read"},
		{"bad tag", release("latest-and-greatest"), "GitHub's latest release has a version HOPS can't read (latest-and-greatest)"},
		{"two-part tag", release("v3.2"), "GitHub's latest release has a version HOPS can't read (v3.2)"},
		{"over-long but valid tag", release("v3.2.1-" + strings.Repeat("a", 70)),
			"GitHub's latest release has a version HOPS can't read (v3.2.1-" + strings.Repeat("a", 33) + "…)"},
		{"long tag cut on a character boundary", release(strings.Repeat("é", 50)),
			"GitHub's latest release has a version HOPS can't read (" + strings.Repeat("é", 40) + "…)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gh := &fakeGitHub{answer: tc.answer}
			c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, startClock())
			r := settle(t, c)
			if r.State != StateFailed || r.Error != tc.want || r.FailedAt == nil {
				t.Fatalf("got %+v, want failed %q", r, tc.want)
			}
			if r.Stale || r.Latest != "" {
				t.Fatalf("no older answer, so nothing stale: %+v", r)
			}
		})
	}
}

func TestFailureAfterGoodAnswerIsStale(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, clk)
	settle(t, c)
	clk.add(Interval)
	gh.answer = tagAnswer(403, "")
	r := settle(t, c)
	if r.State != StateFailed || !r.Stale || r.Latest != "3.2.1" || r.CheckedAt == nil || r.Error != "GitHub answered 403 (rate limit)" {
		t.Fatalf("got %+v: the older answer must be marked stale, never shown as fresh", r)
	}
	// A good answer afterwards clears it.
	clk.add(Interval)
	gh.answer = release("v3.2.1")
	if r := settle(t, c); r.State != StateNewer || r.Stale || r.Error != "" {
		t.Fatalf("after a good answer: %+v", r)
	}
}

func TestNoClientFailsVisibly(t *testing.T) {
	c := newChecker("3.2.0", onSetting(true).Load, nil, startClock().now)
	if r := settle(t, c); r.State != StateFailed || r.Error != ErrTextNoClient {
		t.Fatalf("got %+v", r)
	}
}

func TestCheckNowLimit(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, clk)
	r, _, err := c.CheckNow(context.Background())
	if err != nil || r.State != StateNewer || gh.n() != 1 {
		t.Fatalf("first Check now: %+v %v (%d requests)", r, err, gh.n())
	}
	clk.add(30 * time.Second)
	_, left, err := c.CheckNow(context.Background())
	if !errors.Is(err, ErrTooSoon) || left != 30*time.Second || gh.n() != 1 {
		t.Fatalf("second Check now within a minute: %v, %v left, %d requests", err, left, gh.n())
	}
	clk.add(30 * time.Second)
	gh.answer = release("v3.2.0")
	r, _, err = c.CheckNow(context.Background())
	if err != nil || r.State != StateCurrent || gh.n() != 2 {
		t.Fatalf("after a minute: %+v %v (%d requests)", r, err, gh.n())
	}
	// Check now ignores the 12-hour cache (that is what it is for).
}

func TestSemver(t *testing.T) {
	for _, bad := range []string{"", "v", "3", "3.2", "3.2.0.1", "03.2.0", "3.2.x", "3.2.0-", "3.2.0-a..b", "3.2.0+", " v3.2.0 x", "-3.2.0"} {
		if _, ok := parseSemver(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	order := []string{"3.1.9", "3.2.0-dev.1", "3.2.0-rc1", "3.2.0-rc2", "3.2.0", "3.2.1", "3.10.0", "4.0.0"}
	for i := 0; i+1 < len(order); i++ {
		a, _ := parseSemver(order[i])
		b, _ := parseSemver(order[i+1])
		if compare(a, b) != -1 || compare(b, a) != 1 {
			t.Errorf("%s should be before %s", order[i], order[i+1])
		}
	}
	a, _ := parseSemver("v3.2.0+build.5")
	b, _ := parseSemver("3.2.0")
	if compare(a, b) != 0 {
		t.Error("build metadata must not count")
	}
}

// Only StatusRefresh (a signed-in admin's page) asks GitHub; Status reads what HOPS knows.
func TestStatusNeverAsks(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, clk)
	for i := 0; i < 3; i++ {
		r := c.Status()
		if r.State != StateFailed || r.Error != "HOPS hasn't asked GitHub yet" || r.Latest != "" {
			t.Fatalf("before any check: %+v", r)
		}
	}
	if gh.n() != 0 {
		t.Fatalf("Status sent %d requests", gh.n())
	}
	settle(t, c)
	clk.add(13 * time.Hour)
	if r := c.Status(); r.State != StateNewer || gh.n() != 1 {
		t.Fatalf("Status after 13 hours: %+v (%d requests): it must not ask", r, gh.n())
	}
}

// A failed try is retried after about an hour; a good answer lasts 12 hours.
func TestRetryAfterFailure(t *testing.T) {
	gh := &fakeGitHub{answer: tagAnswer(500, "")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", onSetting(true), nil, gh, clk)
	settle(t, c)
	clk.add(RetryAfterFailure - time.Minute)
	settle(t, c)
	if gh.n() != 1 {
		t.Fatalf("retried within the hour: %d requests", gh.n())
	}
	clk.add(time.Minute)
	gh.answer = release("v3.2.0")
	if r := settle(t, c); r.State != StateCurrent || gh.n() != 2 {
		t.Fatalf("after an hour: %+v (%d requests)", r, gh.n())
	}
	clk.add(Interval - time.Minute)
	settle(t, c)
	if gh.n() != 2 {
		t.Fatalf("a good answer was re-asked within 12 hours: %d requests", gh.n())
	}
}

// Stop ends a check under way without keeping anything, and no check starts afterwards.
func TestStopEndsCheck(t *testing.T) {
	db := memDB(t)
	started := make(chan struct{})
	gh := &fakeGitHub{answer: func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	}}
	c := newTestChecker(t, "3.2.0", onSetting(true), db, gh, startClock())
	c.timeout = time.Minute
	c.StatusRefresh()
	<-started
	stopped := make(chan struct{})
	go func() { c.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop didn't end the check")
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM version_check`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("kept %d rows (err %v) from a stopped check", n, err)
	}
	if r := c.StatusRefresh(); r.State == StateChecking || gh.n() != 1 {
		t.Fatalf("after Stop: %+v (%d requests)", r, gh.n())
	}
}
