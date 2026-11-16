package status

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Task 30: a tile's badge never shows a Go error; the plain cause leads.
func TestShownFail_PlainCauses(t *testing.T) {
	for _, tc := range []struct {
		err   error
		want  string
		known bool
	}{
		{fmt.Errorf(`Head "http://192.0.2.5:8080": dial tcp 192.0.2.5:8080: %w`, syscall.ECONNREFUSED), "nothing answered at this address (connection refused)", true},
		{&net.DNSError{Err: "no such host", Name: "nas.example.lan", IsNotFound: true}, "the name couldn't be found", true},
		{context.DeadlineExceeded, "no answer in 10 s", true},
		{errors.New("tls: something odd"), "couldn't connect. Details in Settings › Logs", false},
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
	} {
		if got := shownCode(tc.code, tc.status, tc.custom); got != tc.want {
			t.Errorf("%d: got %q, want %q", tc.code, got, tc.want)
		}
		if got := PublicDetail(shownCode(tc.code, tc.status, tc.custom)); tc.want != "" && got != tc.want {
			t.Errorf("%d: a signed-out viewer gets %q", tc.code, got)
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
	c.logRawFailures([]statusCheckResult{r})
	c.logRawFailures([]statusCheckResult{r})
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
	c.logRawFailures([]statusCheckResult{{entryID: "gone", status: "down", rawLog: "x"}, {entryID: "kept", status: "down", rawLog: "y"}})
	if err := c.pruneResults([]string{"kept"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.rawLogged["gone"]; ok || c.rawLogged["kept"] != "y" {
		t.Fatalf("raw-log memory not pruned: %v", c.rawLogged)
	}
}
