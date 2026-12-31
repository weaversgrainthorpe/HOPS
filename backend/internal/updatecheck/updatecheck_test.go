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
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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

func newTestChecker(t *testing.T, current string, db *sql.DB, gh *fakeGitHub, clk *clock) *Checker {
	t.Helper()
	c := newChecker(current, db, clk.now)
	c.timeout = 200 * time.Millisecond
	c.SetClient(&http.Client{Transport: gh})
	return c
}

// memDB is HOPS's database as the store makes it (hops.db's tables, its version_check row among them).
func memDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if err := store.Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func startClock() *clock { return &clock{t: time.Date(2026, 11, 17, 10, 42, 0, 0, time.UTC)} }

// settle presses Check now (past its once-a-minute limit) and returns the result.
func settle(t *testing.T, c *Checker) Result {
	t.Helper()
	c.mu.Lock()
	c.lastManual = time.Time{}
	c.mu.Unlock()
	r, _, err := c.CheckNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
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
			c := newTestChecker(t, tc.current, nil, gh, startClock())
			if r := c.Status(); r.State != StateNever {
				t.Fatalf("before any check = %q, want never", r.State)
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
	c := newTestChecker(t, "3.2.0", nil, gh, startClock())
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

// Time passing never makes HOPS ask again: only CheckNow does.
func TestNoAutomaticRecheck(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", nil, gh, clk)
	settle(t, c)
	clk.add(48 * time.Hour)
	if r := c.Status(); r.State != StateNewer || r.CheckedAt == nil || gh.n() != 1 {
		t.Fatalf("after 48 hours: %+v, %d requests", r, gh.n())
	}
}

func TestPersistsAcrossRestart(t *testing.T) {
	db := memDB(t)
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", db, gh, clk)
	settle(t, c)

	// A restart an hour later: the kept answer, no new request.
	clk.add(time.Hour)
	gh2 := &fakeGitHub{answer: release("v9.9.9")}
	c2 := newTestChecker(t, "3.2.0", db, gh2, clk)
	r := c2.Status()
	if r.State != StateNewer || r.Latest != "3.2.1" || gh2.n() != 0 {
		t.Fatalf("after restart: %+v, %d requests", r, gh2.n())
	}
	// A failure is kept too.
	clk.add(12 * time.Hour)
	gh2.answer = tagAnswer(500, "")
	settle(t, c2)
	c3 := newTestChecker(t, "3.2.0", db, &fakeGitHub{answer: release("v9.9.9")}, clk)
	r = c3.Status()
	if r.State != StateFailed || r.Error != "GitHub had a problem (error 500). Try again later" || !r.Stale || r.Latest != "3.2.1" {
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
		{"DNS, the name server doesn't answer", func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "i/o timeout", Name: "api.github.com", IsTimeout: true}}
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
		{"403 rate limit", tagAnswer(403, `{"message":"API rate limit exceeded"}`), ErrTextRateLimited},
		{"429 rate limit", tagAnswer(429, ``), ErrTextRateLimited},
		{"404", tagAnswer(404, `{"message":"Not Found"}`), "GitHub had a problem (error 404). Try again later"},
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
			c := newTestChecker(t, "3.2.0", nil, gh, startClock())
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
	c := newTestChecker(t, "3.2.0", nil, gh, clk)
	settle(t, c)
	clk.add(12 * time.Hour)
	gh.answer = tagAnswer(403, "")
	r := settle(t, c)
	if r.State != StateFailed || !r.Stale || r.Latest != "3.2.1" || r.CheckedAt == nil || r.Error != ErrTextRateLimited {
		t.Fatalf("got %+v: the older answer must be marked stale, never shown as fresh", r)
	}
	// A good answer afterwards clears it.
	clk.add(12 * time.Hour)
	gh.answer = release("v3.2.1")
	if r := settle(t, c); r.State != StateNewer || r.Stale || r.Error != "" {
		t.Fatalf("after a good answer: %+v", r)
	}
}

func TestNoClientFailsVisibly(t *testing.T) {
	c := newChecker("3.2.0", nil, startClock().now)
	if r := settle(t, c); r.State != StateFailed || r.Error != ErrTextNoClient {
		t.Fatalf("got %+v", r)
	}
}

func TestCheckNowLimit(t *testing.T) {
	gh := &fakeGitHub{answer: release("v3.2.1")}
	clk := startClock()
	c := newTestChecker(t, "3.2.0", nil, gh, clk)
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

// "On demand only": Status never uses the HTTP client, whatever has happened
// before (never checked, a good answer, a failure). The transport fails the test
// if it is touched. scripts/check-tenets.sh (tenet 10) points at this test.
func TestStatusNeverCallsClient(t *testing.T) {
	c := newChecker("3.2.0", memDB(t), startClock().now)
	c.SetClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("Status used the HTTP client: HOPS must only ask GitHub when an admin presses Check now")
		return nil, errors.New("must not be called")
	})})
	for i := 0; i < 3; i++ {
		if r := c.Status(); r.State != StateNever || r.Latest != "" || r.CheckedAt != nil || r.Error != "" {
			t.Fatalf("before any check: %+v", r)
		}
	}
	c.mu.Lock()
	c.rec = record{Latest: "3.2.1", CheckedAt: c.now().Add(-100 * time.Hour)}
	c.mu.Unlock()
	if r := c.Status(); r.State != StateNewer {
		t.Fatalf("old answer: %+v", r)
	}
	c.mu.Lock()
	c.rec.Error, c.rec.FailedAt, c.rec.Failed = "x", c.now().Add(-time.Hour), true
	c.mu.Unlock()
	if r := c.Status(); r.State != StateFailed || !r.Stale {
		t.Fatalf("old failure: %+v", r)
	}
	time.Sleep(50 * time.Millisecond) // a stray goroutine would hit the transport
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Stop ends a check under way without keeping anything, and no check starts afterwards.
func TestStopEndsCheck(t *testing.T) {
	db := memDB(t)
	started := make(chan struct{})
	gh := &fakeGitHub{answer: func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	}}
	c := newTestChecker(t, "3.2.0", db, gh, startClock())
	c.timeout = time.Minute
	go c.CheckNow(context.Background())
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
	if r, _, _ := c.CheckNow(context.Background()); r.State == StateChecking || gh.n() != 1 {
		t.Fatalf("after Stop: %+v (%d requests)", r, gh.n())
	}
}

// The answer is kept in the store's version_check row (store.ReadVersionCheck reads what the
// checker wrote): a check that worked, then a failure that keeps the last answer that worked, with its time.
func TestKeptInTheStoresVersionCheckRow(t *testing.T) {
	db := memDB(t)
	clk := startClock()
	gh := &fakeGitHub{answer: release("v3.2.1")}
	c := newTestChecker(t, "3.2.0", db, gh, clk)
	settle(t, c)
	okAt := clk.now()
	v, err := store.ReadVersionCheck(context.Background(), db)
	if err != nil || v.LastTry != "ok" || v.LatestVersion != "3.2.1" || v.LatestURL != releasePagePrefix+"v3.2.1" ||
		v.LastTryAt != okAt.UnixMilli() || v.LatestKnownAt != okAt.UnixMilli() {
		t.Fatalf("after a check that worked: %+v %v", v, err)
	}
	clk.add(2 * time.Hour)
	gh.answer = tagAnswer(500, "")
	settle(t, c)
	v, err = store.ReadVersionCheck(context.Background(), db)
	if err != nil || v.LastTry != "failed" || v.FailureDetail != "GitHub had a problem (error 500). Try again later" ||
		v.LastTryAt != clk.now().UnixMilli() || v.LatestVersion != "3.2.1" || v.LatestKnownAt != okAt.UnixMilli() {
		t.Fatalf("after a failure: %+v %v", v, err)
	}
	// What a restart reads back says the same as the checker said (failed, the older answer stale).
	want := c.Status()
	got := newTestChecker(t, "3.2.0", db, &fakeGitHub{answer: release("v9.9.9")}, clk).Status()
	if got.State != want.State || got.Error != want.Error || got.Latest != want.Latest || got.URL != want.URL ||
		!got.CheckedAt.Equal(*want.CheckedAt) || !got.FailedAt.Equal(*want.FailedAt) || got.Stale != want.Stale {
		t.Fatalf("after a restart: %+v, want %+v", got, want)
	}
}

// R3: a last check HOPS can't read at start is never shown as "never checked": it is the failed
// state, marked Unread (About HOPS says HOPS couldn't read its last check, and to click Check now). A check whose
// answer couldn't be kept says so (NotKept), beside the answer, not only in the log; a check whose answer is kept
// clears both.
func TestAnUnreadOrUnkeptCheckIsSaid(t *testing.T) {
	db := memDB(t)
	clk := startClock()
	if _, err := db.Exec(`ALTER TABLE version_check RENAME TO version_check_aside`); err != nil {
		t.Fatal(err)
	}
	gh := &fakeGitHub{answer: release("v3.2.1")}
	c := newTestChecker(t, "3.2.0", db, gh, clk)
	r := c.Status()
	if r.State != StateFailed || !r.Unread || r.Error != ErrTextUnread || r.FailedAt != nil || r.NotKept {
		t.Fatalf("a last check that can't be read: %+v", r)
	}
	r = settle(t, c)
	if r.State != StateNewer || r.Latest != "3.2.1" || r.Unread || !r.NotKept {
		t.Fatalf("a check whose answer couldn't be kept: %+v", r)
	}
	if _, err := db.Exec(`ALTER TABLE version_check_aside RENAME TO version_check`); err != nil {
		t.Fatal(err)
	}
	r = settle(t, c)
	if r.State != StateNewer || r.Unread || r.NotKept {
		t.Fatalf("a check whose answer was kept: %+v", r)
	}
	if got := newTestChecker(t, "3.2.0", db, gh, clk).Status(); got.State != StateNewer || got.Unread || got.NotKept {
		t.Fatalf("after a restart: %+v", got)
	}
}

// A kept check whose time is later than now (the computer's clock went back since) is still shown, with its own time,
// never dropped as "never checked" (R3: what HOPS knows is said, with when it was found).
func TestAKeptCheckFromTheFutureIsShownWithItsTime(t *testing.T) {
	db := memDB(t)
	clk := startClock()
	later := clk.now().Add(30 * 24 * time.Hour)
	if err := store.RecordVersionOK(context.Background(), db, later.UnixMilli(), "3.2.1", "https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1"); err != nil {
		t.Fatal(err)
	}
	r := newTestChecker(t, "3.2.0", db, &fakeGitHub{answer: release("v3.2.1")}, clk).Status()
	if r.State != StateNewer || r.Latest != "3.2.1" || r.CheckedAt == nil || !r.CheckedAt.Equal(later) {
		t.Fatalf("a kept check from later than now: %+v", r)
	}
	if err := store.RecordVersionFailed(context.Background(), db, later.Add(time.Hour).UnixMilli(), ErrTextTimeout); err != nil {
		t.Fatal(err)
	}
	r = newTestChecker(t, "3.2.0", db, &fakeGitHub{answer: release("v3.2.1")}, clk).Status()
	if r.State != StateFailed || r.Error != ErrTextTimeout || r.FailedAt == nil || !r.FailedAt.Equal(later.Add(time.Hour)) || !r.Stale {
		t.Fatalf("a kept failed check from later than now: %+v", r)
	}
	// A try made now goes over it, whichever time is later: one that works is the answer, one that fails is said.
	gh := &fakeGitHub{answer: release("v3.2.2")}
	c := newTestChecker(t, "3.2.0", db, gh, clk)
	if r = settle(t, c); r.State != StateNewer || r.Latest != "3.2.2" || r.Error != "" || r.FailedAt != nil || r.Stale {
		t.Fatalf("a check that worked, after a failed one from later than now: %+v", r)
	}
	if err := store.RecordVersionOK(context.Background(), db, later.UnixMilli(), "3.2.1", ""); err != nil {
		t.Fatal(err)
	}
	gh = &fakeGitHub{answer: func(*http.Request) (*http.Response, error) {
		return nil, &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}}
	c = newTestChecker(t, "3.2.0", db, gh, clk)
	if r = settle(t, c); r.State != StateFailed || r.FailedAt == nil || !r.FailedAt.Equal(clk.now()) || !r.Stale {
		t.Fatalf("a check that failed, after one that worked from later than now: %+v", r)
	}
}
