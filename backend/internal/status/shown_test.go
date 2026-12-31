package status

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 30: a tile's badge never shows a Go error; the plain cause leads.
func TestShownFail_PlainCauses(t *testing.T) {
	for _, tc := range []struct {
		err   error
		want  string
		known bool
	}{
		{fmt.Errorf(`Head "http://192.0.2.5:8080": dial tcp 192.0.2.5:8080: %w`, syscall.ECONNREFUSED), "the site didn't answer, as nothing is listening at that address", true},
		{&net.DNSError{Err: "no such host", Name: "nas.example.lan", IsNotFound: true}, "the name couldn't be found", true},
		{context.DeadlineExceeded, "no answer within 10 seconds", true},
		{errors.New("tls: something odd"), "couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts", false},
	} {
		got, known := shownFail(tc.err, 10*time.Second)
		if got != tc.want || known != tc.known {
			t.Errorf("%v: got %q %v, want %q %v", tc.err, got, known, tc.want, tc.known)
		}
		if strings.Contains(got, "192.0.2") || strings.Contains(got, "dial") {
			t.Errorf("raw error leaked: %q", got)
		}
	}
}

func TestShownCode_WordsFirstNumberInBrackets(t *testing.T) {
	for _, tc := range []struct {
		code   int
		status string
		custom bool
		want   string
	}{
		{401, "up", false, "asks for a sign-in (401)"},
		{200, "up", false, ""},
		{404, "error", false, "page not found (404)"},
		{503, "down", false, "the service says it's unavailable (503)"},
		{418, "error", true, `it answered 418, which isn't in this tile's "Only these answer codes" list`},
		{599, "down", true, `it answered 599, which isn't in this tile's "Only these answer codes" list`},
		// A code over 599 can't be put in the list (its codes run to 599), so the words never point there (DDL
		// review 2, #5): the plain words, as for a tile with no list of its own.
		{600, "down", true, "it answered with error code 600"},
		{999, "down", true, "it answered with error code 999"},
	} {
		if got := shownCode(tc.code, tc.status, tc.custom); got != tc.want {
			t.Errorf("%d: got %q, want %q", tc.code, got, tc.want)
		}
		// A signed-out viewer's words are made from the fact (Fact.ViewerWords): the same words, except that the tile's
		// own list is never mentioned (Task 7.27): then they are what the code means on a tile with no list.
		viewer := tc.want
		if tc.custom {
			viewer = "it answered with error code " + strconv.Itoa(tc.code)
		}
		f := Fact{Outcome: store.OutcomeCode, HTTPCode: tc.code}
		if tc.status == "up" {
			f.Outcome = store.OutcomeOK
		}
		tile := store.CheckedTile{}
		if tc.custom {
			tile.Rules.UpCodes = []configdoc.CodeRange{{Lo: 200, Hi: 299}}
		}
		if got := f.ViewerWords(tile); got != viewer {
			t.Errorf("%d: a signed-out viewer gets %q, want %q", tc.code, got, viewer)
		}
	}
}

// The "couldn't connect" badge points to Settings › Logs, so the raw error is
// logged there, once per change.
func TestLogRawFailures_OncePerChange(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	c := &Checker{}
	r := statusCheckResult{entryID: "t1", status: "down", rawLog: "tls: odd failure"}
	c.logRawFailures([]probed{{res: r}})
	c.logRawFailures([]probed{{res: r}})
	if n := strings.Count(buf.String(), "tls: odd failure"); n != 1 {
		t.Fatalf("logged %d times: %s", n, buf.String())
	}
	if !strings.Contains(buf.String(), "level=WARN") {
		t.Fatalf("not a warning: %s", buf.String())
	}
}

// M2 (fix round 1): a tile no longer checked leaves the raw-failure memory.
func TestPruneForgetsRawLogMemory(t *testing.T) {
	c, _, _ := newTestCheckerRaw(t, `{}`)
	c.logRawFailures([]probed{{res: statusCheckResult{entryID: "gone", status: "down", rawLog: "x"}},
		{res: statusCheckResult{entryID: "kept", status: "down", rawLog: "y"}}})
	if err := c.pruneResults([]string{"kept"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.rawLogged["gone"]; ok || c.rawLogged["kept"] != "y" {
		t.Fatalf("raw-log memory not pruned: %v", c.rawLogged)
	}
}

// A real pass (checkAllEntries) logs the raw error of a failure whose badge
// points at Settings › Logs (Task 117: the batched save never did, so
// the badge pointed at a log line that wasn't there).
func TestCheckAllEntries_LogsRawFailureTheBadgePointsTo(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			// Not HTTP: a failure with no plain cause.
			_, _ = conn.Write([]byte("not an answer\r\n\r\n"))
			conn.Close()
		}
	}()
	logs := captureLogs(t)
	c, db, _ := newTestChecker(t, configWith("http://"+ln.Addr().String()))

	c.checkAllEntries()

	if o, _ := outcomeOf(t, db, "on"); o != store.OutcomeUnknown {
		t.Fatalf("stored outcome %q, want %q (the badge then points to Settings › Logs)", o, store.OutcomeUnknown)
	}
	if !strings.Contains(logs.String(), "status check failed") || !strings.Contains(logs.String(), "tile=on") {
		t.Fatalf("the badge points to Settings › Logs but nothing was logged:\n%s", logs.String())
	}
}

// Review R26-5 (R4, owner: "failure technical details should go", tenet 12): a connection that failed in a known way
// has one plain wording, with no network term, on the tile's badge (signed-out viewers see it as it is) and as the
// Inside HOPS check's reason alike.
func TestAFailedConnectionHasOneWordingOnTheBadgeAndInTheCheck(t *testing.T) {
	technical := regexp.MustCompile(`(?i)refused|reset|unreachable|dial|tcp|errno`)
	for _, errno := range []syscall.Errno{syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EHOSTUNREACH, syscall.ENETUNREACH} {
		shown, known := shownFail(fmt.Errorf("dial tcp 192.0.2.5:8080: %w", errno), 10*time.Second)
		if !known || technical.MatchString(shown) {
			t.Errorf("%v: the badge says %q", errno, shown)
		}
		if got := factOf(statusCheckResult{status: "down", cause: failCauseOf(errno)}).ViewerWords(store.CheckedTile{}); got != shown {
			t.Errorf("%v: a signed-out viewer gets %q, want %q", errno, got, shown)
		}
		if got := frameFailed(shown).Reason; got != shown {
			t.Errorf("%v: the Inside HOPS check says %q, the badge %q", errno, got, shown)
		}
	}
}
