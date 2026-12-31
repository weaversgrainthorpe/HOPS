package discovery

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c c2, E4 (a) (owner 2026-12-12, Pi Zero): HOPS checks at most 1,000 addresses from one file
// (owner 2026-12-13: counted in addresses, as every address is its own result); the rest are listed under Not
// checked with that reason and counted, never dropped.

func TestFileAddressLimitIsOneThousand(t *testing.T) {
	if fileAddressLimit != 1000 {
		t.Errorf("fileAddressLimit = %d, want 1,000 (owner 2026-12-12)", fileAddressLimit)
	}
}

// withAddressLimit lowers the limit for one test.
func withAddressLimit(t *testing.T, n int) {
	t.Helper()
	old := fileAddressLimit
	fileAddressLimit = n
	t.Cleanup(func() { fileAddressLimit = old })
}

// More addresses than the limit: the first ones (in the file's order) are checked, the rest are listed as not
// checked with the limit's reason and get no request; the counts add up.
func TestFileCheckOpensAtMostTheAddressLimit(t *testing.T) {
	withAddressLimit(t, 3)
	var hits [4]atomic.Int32
	var addrs []FileAddress
	for i := range hits {
		p := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits[i].Add(1)
			fmt.Fprintf(w, "<title>Site %d</title>", i)
		}))
		addrs = append(addrs, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p})
	}
	last := addrs[3]
	lastPath := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: last.Port, Path: "/admin"}
	addrs = append(addrs, lastPath)
	o, _, _, rows := runFileCheckFor(t, addrs, nil)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, a := range []FileAddress{last, lastPath} {
		if why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(a)); !ok || why.Reason != scanfacts.FileAddressLimit {
			t.Errorf("%s: %+v (%v)", FileAddressText(a), why, ok)
		}
	}
	if n := hits[3].Load(); n != 0 {
		t.Errorf("the address past the limit got %d requests", n)
	}
	s := notesOf(t, o).Summary
	if s.Rows != 3 || s.NotChecked != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// The limit is for the whole file: the second pass (addresses that their names don't open) opens only what the
// first left.
func TestFileCheckAddressLimitCoversBothPasses(t *testing.T) {
	withAddressLimit(t, 1)
	var behindHits atomic.Int32
	first := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>First</title>") }))
	behind := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		behindHits.Add(1)
		fmt.Fprint(w, "<title>Behind</title>")
	}))
	// app.example.com can't be looked up, so the address it forwards to is checked in the second pass.
	withFakeFileDNS(t, map[string][]string{}, "app.example.com")
	one := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: first}
	name := FileAddress{Scheme: "http", Host: "app.example.com"}
	addr := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: behind}
	o, _ := newLimitsOrchestrator(t)
	o, _, _, rows := submitPlanAndWait(t, o, &FilePlan{Addresses: []FileAddress{one, name, addr},
		Proxies: []ProxyPair{{Name: "app.example.com", Upstream: addr}}})
	if len(rows) != 1 || rows[0].Name != "First" {
		t.Fatalf("rows = %+v", rows)
	}
	if why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(addr)); !ok || why.Reason != scanfacts.FileAddressLimit {
		t.Errorf("the second pass's address: %+v (%v)", why, ok)
	}
	if n := behindHits.Load(); n != 0 {
		t.Errorf("the second pass opened a site past the limit (%d requests)", n)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// The check's phase says how many addresses it checks when the file has more than the limit.
func TestFileCheckPhaseSaysTheLimit(t *testing.T) {
	withAddressLimit(t, 1000)
	if got, want := checkingPhase(12, 5, 5), "Checking 12 addresses from your file…"; got != want {
		t.Errorf("under the limit: %q, want %q", got, want)
	}
	want := "Checking 1,000 addresses from your file: the first 1,000 of its 1,400. HOPS checks at most 1,000 addresses from one file…"
	if got := checkingPhase(1000, 1000, 1400); got != want {
		t.Errorf("over the limit: %q, want %q", got, want)
	}
}

// Controller decision 2026-12-12 (c2b): the name of an address past the limit is never looked up; the address is
// listed under Not checked with the limit's reason. The limit counts the file's addresses in its order, before any
// lookup.
func TestFileCheckAddressLimitNamesNeverLookedUp(t *testing.T) {
	withAddressLimit(t, 2)
	p := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>One</title>") }))
	dns := withFakeFileDNS(t, map[string][]string{"two.example.com": {"127.0.0.1"}, "three.example.com": {"127.0.0.1"},
		"four.example.com": {"127.0.0.1"}})
	one := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p}
	two := FileAddress{Scheme: "http", Host: "two.example.com", Port: p}
	three := FileAddress{Scheme: "http", Host: "three.example.com", Port: p}
	threePath := FileAddress{Scheme: "http", Host: "three.example.com", Port: p, Path: "/admin"}
	four := FileAddress{Scheme: "https", Host: "four.example.com"}
	o, _, _, _ := runFileCheckFor(t, []FileAddress{one, two, three, threePath, four}, nil)
	dns.mu.Lock()
	asked := append([]string(nil), dns.asked...)
	dns.mu.Unlock()
	for _, n := range asked {
		if n == "three.example.com" || n == "four.example.com" {
			t.Errorf("%s is past the limit but was looked up (asked: %v)", n, asked)
		}
	}
	for _, a := range []FileAddress{three, threePath, four} {
		if why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(a)); !ok || why.Reason != scanfacts.FileAddressLimit {
			t.Errorf("%s: %+v (%v)", FileAddressText(a), why, ok)
		}
	}
	s := notesOf(t, o).Summary
	if s.NotChecked != 3 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// The limit counts addresses, not sites: two addresses of one site are 2 of it.
func TestFileCheckAddressLimitCountsAddresses(t *testing.T) {
	withAddressLimit(t, 2)
	var other atomic.Int32
	p := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Page "+r.URL.Path+"</title>") }))
	q := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Add(1)
		fmt.Fprint(w, "<title>Other</title>")
	}))
	one := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p}
	onePath := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p, Path: "/admin"}
	two := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: q}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{one, onePath, two}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(two)); !ok || why.Reason != scanfacts.FileAddressLimit {
		t.Errorf("the third address: %+v (%v)", why, ok)
	}
	if n := other.Load(); n != 0 {
		t.Errorf("the address past the limit got %d requests", n)
	}
	addsUp(t, notesOf(t, o).Summary)
}
