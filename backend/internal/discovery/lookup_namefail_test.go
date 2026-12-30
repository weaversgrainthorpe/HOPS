package discovery

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Task 9.12, A12-4 (R2: "couldn't check" is never "didn't answer"): with the home's name server down, or answering with a
// fault, a name with a home ending is said as one HOPS couldn't look up: never as a site that didn't answer (it was never
// asked), nor as a name that couldn't be found (nobody said so).
func TestFileCheckHomeNameNotLookedUpIsNotNoAnswer(t *testing.T) {
	// The entry a name with any other ending has for the same (LookupFailedText).
	notLookedUp := scanfacts.FileEntry{Group: FileGroupLookup, Reason: scanfacts.FileLookupFailed}
	noSuchName := scanfacts.FileEntry{Group: FileGroupNoAnswer, NoAnswer: scanfacts.NoAnswerNameNotFound}
	cases := map[string]struct {
		ask  [2]answerKind
		want scanfacts.FileEntry
	}{
		"slow.lan":          {[2]answerKind{askTimedOut, askTimedOut}, notLookedUp},
		"broken.lan":        {[2]answerKind{srvFailed, srvFailed}, notLookedUp},
		"slow-or-empty.lan": {[2]answerKind{askTimedOut, empty}, notLookedUp},
		"gone.lan":          {[2]answerKind{notFound, notFound}, noSuchName},
		"gone-or-slow.lan":  {[2]answerKind{askTimedOut, notFound}, noSuchName},
	}
	answers := map[string][2]answerKind{}
	var addrs []FileAddress
	for name, c := range cases {
		answers[name] = c.ask
		addrs = append(addrs, FileAddress{Scheme: "http", Host: name})
	}
	withQuestions(t, answers)
	o, _, _, rows := runFileCheckFor(t, addrs, nil)
	if len(rows) != 0 {
		t.Fatalf("rows %+v", rows)
	}
	for name, c := range cases {
		c.want.Address = "http://" + name
		if e, _ := reasonIn(t, o, c.want.Group, c.want.Address); e != c.want {
			t.Errorf("%s: %+v, want %+v; the check's entries: %+v", name, e, c.want, notesOf(t, o).Groups)
		}
	}
	addsUp(t, notesOf(t, o).Summary)
}

// The same in Look up, also when its time ran out while the name was still being asked for: the site was never asked.
func TestLookUpSaysANameItCouldntLookUp(t *testing.T) {
	const want = plainerr.NetNameNotLookedUp + "; " + plainerr.LookupNext
	for name, ask := range map[string]func(context.Context, string) ([]netip.Addr, error){
		"a fault": func(_ context.Context, host string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
		},
		"no answer": func(_ context.Context, host string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
		},
		"no answer before Look up's time ran out": func(ctx context.Context, host string) ([]netip.Addr, error) {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			return nil, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
		},
	} {
		r := lookupOf(t, "http://nas.lan:8080", LookupDeps{Lookup: ask, Timeout: 200 * time.Millisecond})
		if r.Reached || r.Answered || r.Error != want {
			t.Errorf("%s: %+v, want %q", name, r, want)
		}
	}
}

// A site whose name was looked up and that then doesn't answer in time is still said as that.
func TestLookUpSaysASiteThatDoesntAnswerInTime(t *testing.T) {
	release := make(chan struct{})
	port := loopSite(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer close(release)
	r := lookupOf(t, "http://nas.lan:"+strconv.Itoa(port), LookupDeps{Timeout: 200 * time.Millisecond,
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}})
	words, _ := NoAnswerWords(scanfacts.NoAnswerTimeout)
	if want := words + "; " + NoAnswerNext(scanfacts.NoAnswerTimeout); r.Reached || r.Error != want {
		t.Errorf("%+v, want %q", r, want)
	}
}
