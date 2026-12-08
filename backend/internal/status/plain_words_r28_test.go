package status

import (
	"fmt"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Review R27-1: Settings › Dashboards › Dead links showed a refused tile's raw Go error as its "Last error" ("Head
// "http://…": dial tcp …: connect: connection refused"). It shows the badge's words, as Check all links does; a
// failure with no plain cause is in HOPS's log, once.
func TestDeadLinksLastError_IsTheBadgesWords(t *testing.T) {
	closed := closedPort(t)
	c, db, _ := newTestChecker(t, oneTileConfig("http://"+closed))
	c.now = func() time.Time { return time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC) }
	c.checkAllEntries()
	_, last, ok := failingRow(t, db, "on")
	if !ok {
		t.Fatal("a refused tile has no failing row")
	}
	if want := "Offline: the site didn't answer, as " + "nothing is listening at that address"; last != want {
		t.Errorf("last error = %q, want %q", last, want)
	}
	if regexp.MustCompile(`(?i)dial|tcp|connect:|refused|Head "`).MatchString(last) {
		t.Errorf("a raw error in the Dead links report: %q", last)
	}
}

// An answer with an error code reads as the badge and Check all links say it.
func TestDeadLinksLastError_AnAnswerReadsAsTheBadge(t *testing.T) {
	srv, _ := flakyServer(t)
	c, db, _ := newTestChecker(t, oneTileConfig(srv.URL))
	c.now = func() time.Time { return time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC) }
	c.checkAllEntries()
	if _, last, _ := failingRow(t, db, "on"); last != "Offline: the service hit a problem (500)" {
		t.Errorf("last error = %q", last)
	}
}

// Review R27-2: one plain phrase per network cause, shared with Discovery and syslog (plainerr's Net… words), none a network term.
func TestBadgeWords_AreTheSharedPhrases(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("dial: %w", syscall.ECONNREFUSED), "the site didn't answer, as " + "nothing is listening at that address"},
		{fmt.Errorf("read: %w", syscall.ECONNRESET), "the site " + "cut the connection off before it answered"},
		{fmt.Errorf("dial: %w", syscall.EHOSTUNREACH), "HOPS can't reach that address from the computer it runs on"},
		{fmt.Errorf("dial: %w", syscall.ENETUNREACH), "HOPS can't reach that address from the computer it runs on"},
	} {
		got, known := shownFail(c.err, 10*time.Second)
		if !known || got != c.want {
			t.Errorf("%v: %q (known %v), want %q", c.err, got, known, c.want)
		}
		if !strings.Contains(PublicDetail(got), got) {
			t.Errorf("%q isn't shown to a signed-out viewer as it is", got)
		}
	}
}
