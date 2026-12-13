package discovery

import (
	"context"
	"net"
	"net/netip"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c d2 (no silent failures: can't reach ≠ empty): a name the name server says doesn't exist is not the same
// as a name HOPS asked for and got no answer about. Each name is asked 2 questions (IPv4, then IPv6); what each
// question gives is set here, per name, so both orders are tried.

// answerKind is what one fake question gives.
type answerKind int

const (
	askGives    answerKind = iota // an address of the kind asked
	empty                         // answered, with no address of that kind
	notFound                      // "no such name"
	askTimedOut                   // no answer in time
	srvFailed                     // the server answered with a failure (SERVFAIL, refused)
)

func fakeQuestion(k answerKind, network, host string) ([]netip.Addr, error) {
	switch k {
	case askGives:
		if network == "ip4" {
			return []netip.Addr{netip.MustParseAddr("192.0.2.80")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("2001:db8::80")}, nil
	case empty:
		return nil, nil
	case notFound:
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	case askTimedOut:
		return nil, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
	}
	return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
}

// withQuestions makes each name's IPv4 and IPv6 questions give what answers says.
func withQuestions(t *testing.T, answers map[string][2]answerKind) {
	t.Helper()
	old := fileQuery
	fileQuery = func(_ context.Context, network, host string) ([]netip.Addr, error) {
		a, ok := answers[host]
		if !ok {
			t.Errorf("a question about %q, which the test doesn't know", host)
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		if network == "ip4" {
			return fakeQuestion(a[0], network, host)
		}
		return fakeQuestion(a[1], network, host)
	}
	t.Cleanup(func() { fileQuery = old })
	withFastFilePacer(t)
}

// The rule, both orders of the two questions: "no such name" only when a question said so; a question that failed
// with no address and no "no such name" is "no answer"; both answered with nothing is "no address".
func TestFileCheckNameNotFoundIsNotNoAnswer(t *testing.T) {
	cases := []struct {
		name string
		ask  [2]answerKind
		why  string
	}{
		{"gone.example.com", [2]answerKind{notFound, notFound}, scanfacts.FileNameNotFound},
		{"nf-then-timeout.example.com", [2]answerKind{notFound, askTimedOut}, scanfacts.FileNameNotFound},
		{"timeout-then-nf.example.com", [2]answerKind{askTimedOut, notFound}, scanfacts.FileNameNotFound},
		{"nf-then-fail.example.com", [2]answerKind{notFound, srvFailed}, scanfacts.FileNameNotFound},
		{"fail-then-nf.example.com", [2]answerKind{srvFailed, notFound}, scanfacts.FileNameNotFound},
		{"slow.example.com", [2]answerKind{askTimedOut, askTimedOut}, scanfacts.FileLookupFailed},
		{"broken.example.com", [2]answerKind{srvFailed, srvFailed}, scanfacts.FileLookupFailed},
		{"timeout-then-empty.example.com", [2]answerKind{askTimedOut, empty}, scanfacts.FileLookupFailed},
		{"empty-then-fail.example.com", [2]answerKind{empty, srvFailed}, scanfacts.FileLookupFailed},
		{"nothing.example.com", [2]answerKind{empty, empty}, scanfacts.FileNoAddress},
	}
	answers := map[string][2]answerKind{}
	var addrs []FileAddress
	for _, c := range cases {
		answers[c.name] = c.ask
		addrs = append(addrs, FileAddress{Scheme: "https", Host: c.name})
	}
	withQuestions(t, answers)
	o, _, d, rows := runFileCheckFor(t, addrs, nil)
	if d.state != StateComplete || len(rows) != 0 {
		t.Fatalf("check %s, rows %+v", d.state, rows)
	}
	for _, c := range cases {
		e, ok := reasonIn(t, o, FileGroupLookup, "https://"+c.name)
		if !ok || e.Reason != c.why {
			t.Errorf("%s (IPv4 %d, IPv6 %d): %+v, want reason %q", c.name, c.ask[0], c.ask[1], e, c.why)
		}
	}
	addsUp(t, notesOf(t, o).Summary)
}

// The lookup itself: an address from either question is kept whatever the other gave (an IPv4-only or IPv6-only
// name is a name with addresses, not a failure).
func TestPacedLookupAnAddressFromEitherQuestionWins(t *testing.T) {
	withQuestions(t, map[string][2]answerKind{
		"v4.example.com": {askGives, askTimedOut}, "v6.example.com": {notFound, askGives}, "both.example.com": {askGives, askGives},
	})
	for name, want := range map[string]int{"v4.example.com": 1, "v6.example.com": 1, "both.example.com": 2} {
		got, err := pacedLookup(context.Background(), name)
		if err != nil || len(got) != want {
			t.Errorf("%s: %v, %v; want %d addresses and no error", name, got, err, want)
		}
	}
}

// Each reason says what it means and what to do, in the reader's words: no "DNS", "NXDOMAIN" or "lookup".
func TestFileLookupReasonsSayWhatToDo(t *testing.T) {
	for _, w := range []string{NameNotFoundText, LookupFailedText, NoAddressText, NotLookedUpText, NameBlockedText} {
		for _, jargon := range []string{"DNS", "NXDOMAIN", "lookup", "resolve"} {
			if containsFold(w, jargon) {
				t.Errorf("%q says %q", w, jargon)
			}
		}
		if !containsFold(w, ". ") {
			t.Errorf("%q: no second sentence saying what to do", w)
		}
	}
	if NameNotFoundText == LookupFailedText {
		t.Error("no such name and no answer say the same")
	}
}

func containsFold(s, sub string) bool { return indexFold(s, sub) >= 0 }
