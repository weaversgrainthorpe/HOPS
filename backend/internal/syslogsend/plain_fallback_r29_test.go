package syslogsend

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// Round 29 (r28 leftover): a failure HOPS has no plain phrase for is said in a plain fallback, never in the network
// library's own words; those go to HOPS's log, where the sender's failure line carries them.
func TestSyslogReasonR29_UnknownCauseIsPlainAndTheRawWordsAreLogged(t *testing.T) {
	raw := errors.New("write tcp 192.168.1.9:40000->192.168.1.5:514: sendmsg: some odd kernel words")
	// Fix round 30 (R29-9): from the reader's side, never about HOPS's own vocabulary, and with a step.
	want := "an unexpected network fault"
	if got := Reason(raw); got != want {
		t.Errorf("Reason of an unknown cause: %q, want the plain fallback %q", got, want)
	}
	c := Config{Host: "192.168.1.5", Port: 514, Protocol: ProtoTCP}
	wantSentence := "Couldn't connect to 192.168.1.5:514. Check that Server and Port are your syslog server's, then click Send a " +
		"test line on Settings › Global settings. Settings › Logs has the technical reason, until HOPS next restarts."
	if got := Describe(c, raw); got != wantSentence {
		t.Errorf("Describe of an unknown cause: %q, want %q", got, wantSentence)
	}
	he := &handshakeError{err: errors.New("remote error: tls: odd alert 99")}
	if got := Describe(c, he); strings.Contains(got, "alert") {
		t.Errorf("Describe of a failed handshake shows the raw words: %q", got)
	}

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	s := &Sender{now: time.Now}
	s.fail(s.gen, c, raw)
	if !strings.Contains(buf.String(), "some odd kernel words") {
		t.Errorf("the raw words aren't in HOPS's log: %s", buf.String())
	}
}
