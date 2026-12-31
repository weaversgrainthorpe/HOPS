package discovery

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c d6 (controller 2026-12-13): what a file check never opens, and how it lists a copy.
//
// The only servers these tests open are their own, on ports they picked on this computer.

// An address that means the computer the file was written on (127.x, ::1, localhost, a name under
// .localhost, host.docker.internal) is never opened, in HOPS as in every build without the test build's switch: it
// is listed once under Not checked, saying why. A name is never looked up for it.
func TestFileCheckNeverOpensTheComputerTheFileWasWrittenOn(t *testing.T) {
	withHOPSRuleForThisComputer(t)
	var hits atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "<title>Something on this computer</title>")
	}))
	dns := withFakeFileDNS(t, map[string][]string{"localhost": {"127.0.0.1"}, "app.localhost": {"127.0.0.1"},
		"host.docker.internal": {"127.0.0.1"}})
	here := []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}, {Host: "127.0.0.1", Port: port},
		{Scheme: "http", Host: "127.1.2.3", Port: port}, {Scheme: "http", Host: "::1", Port: port},
		{Scheme: "http", Host: "localhost", Port: port}, {Host: "app.localhost", Port: port},
		{Scheme: "http", Host: "host.docker.internal", Port: port}}
	o, _, _, rows := runFileCheckFor(t, here, nil)
	if len(rows) != 0 || hits.Load() != 0 {
		t.Fatalf("%d rows, %d requests to this computer: want none", len(rows), hits.Load())
	}
	n := notesOf(t, o)
	for _, a := range here {
		why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(a))
		if !ok || why.Reason != scanfacts.FileThisComputer {
			t.Errorf("%s: %+v (listed %v), want it under Not checked as this computer", FileAddressText(a), why, ok)
		}
	}
	if got := len(n.Groups[FileGroupNotChecked]); got != len(here) {
		t.Errorf("%d listed under Not checked, want each of the %d once: %+v", got, len(here), n.Groups)
	}
	if dns.questions != 0 {
		t.Errorf("%d DNS questions asked (%v): none of them is a name to look up", dns.questions, dns.asked)
	}
	addsUp(t, n.Summary)
}

// A name that leads to this computer, and a redirect there, aren't opened either (the dial refuses this computer's
// addresses outright).
func TestFileCheckNeverDialsThisComputer(t *testing.T) {
	withHOPSRuleForThisComputer(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	withFakeFileDNS(t, map[string][]string{"nas.lan": {"127.0.0.1"}})
	fr := newFileResolver()
	fr.fileCheck = true
	for _, addr := range []string{"127.0.0.1:" + port, "[::1]:" + port, "nas.lan:" + port, "localhost:" + port,
		"host.docker.internal:" + port} {
		if c, err := fr.dialIn(FileZoneHome)(t.Context(), "tcp", addr); err == nil {
			c.Close()
			t.Errorf("%s was opened", addr)
		}
	}
	if z := fr.zoneOfIP(netip.MustParseAddr("127.0.0.1")); z != FileZoneNever {
		t.Errorf("127.0.0.1's zone %d, want never", z)
	}
	// Your domain's links (not a file check) keep their own rule: HOPS's own computer is home there.
	if z := newFileResolver().zoneOfIP(netip.MustParseAddr("127.0.0.1")); z != FileZoneHome {
		t.Errorf("Your domain: 127.0.0.1's zone %d, want home", z)
	}
}

// A site the proxy's settings turn off is listed once under Not checked, by its names, and counted.
func TestFileCheckListsTurnedOffSites(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	submitPlanAndWait(t, o, &FilePlan{TurnedOff: []string{"ha.example.com, ha.lan"}})
	n := notesOf(t, o)
	why, ok := reasonIn(t, o, FileGroupNotChecked, "ha.example.com, ha.lan")
	if !ok || why.Reason != scanfacts.FileTurnedOff {
		t.Errorf("turned off: %+v (listed %v)", why, ok)
	}
	if n.Summary.Found != 1 || n.Summary.NotChecked != 1 {
		t.Errorf("summary %+v: want 1 found, 1 not checked", n.Summary)
	}
	addsUp(t, n.Summary)
}

// An exact copy of an address in the file (before anything is opened) is listed in the group its first time
// ended in, saying the file has it more than once, never as "the same page as another address"; when the first is a
// result, the copy is with the result's same-page addresses. Each is checked once.
func TestFileCheckCopiesGoWhereTheirFirstWent(t *testing.T) {
	var pageHits, goneHits atomic.Int32
	page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			http.NotFound(w, r)
			return
		}
		pageHits.Add(1)
		fmt.Fprint(w, "<title>Wiki</title>")
	}))
	gone := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goneHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	shut := closedPort(t)
	result := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: page}
	notPage := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: gone}
	noAnswer := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: shut}
	// The same addresses again: written the same (counted copies), and written another way that is the same before
	// anything is opened (HTTP://127.0.0.1:port/).
	again := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: page, Path: "/"}
	o, _ := newLimitsOrchestrator(t)
	_, _, d, rows := submitPlanAndWait(t, o, &FilePlan{Addresses: []FileAddress{result, notPage, noAnswer, again},
		Copies: []int{1, 1, 1, 0}})
	if len(rows) != 1 || pageHits.Load() != 1 || goneHits.Load() != 1 {
		t.Fatalf("rows %d, page opened %d times, the other %d: want one result, each opened once (entries %+v)",
			len(rows), pageHits.Load(), goneHits.Load(), d.entries)
	}
	n := notesOf(t, o)
	count := func(group, address string) (copies, others int) {
		for _, e := range n.Groups[group] {
			if e.Address != address {
				continue
			}
			if e.Reason == scanfacts.FileCopy {
				copies++
			} else {
				others++
			}
		}
		return
	}
	for _, c := range []struct {
		group string
		a     FileAddress
		want  [2]int // copies, others in the group
	}{
		{FileGroupSamePage, result, [2]int{1, 0}},
		{FileGroupSamePage, again, [2]int{1, 0}},
		{FileGroupNotPage, notPage, [2]int{1, 1}},
		{FileGroupNoAnswer, noAnswer, [2]int{1, 1}},
	} {
		if cp, ot := count(c.group, FileAddressText(c.a)); cp != c.want[0] || ot != c.want[1] {
			t.Errorf("%s in %s: %d copies, %d others, want %v", FileAddressText(c.a), c.group, cp, ot, c.want)
		}
	}
	for _, e := range n.Groups[FileGroupSamePage] {
		if e.Reason == scanfacts.FileSamePage {
			t.Errorf("a copy said as the same page as another address: %+v", e)
		}
	}
	for _, e := range n.Groups[FileGroupNoAnswer] {
		if e.NoAnswer == "" {
			t.Errorf("an address that didn't answer without its cause: %+v", e)
		}
	}
	if s := n.Summary; s.Found != 7 || s.Rows != 1 || s.SamePage != 2 || s.NotPage != 2 || s.NoAnswer != 2 {
		t.Errorf("summary %+v", s)
	}
	addsUp(t, n.Summary)
}

// Task 9.12, A12-6: a file with an address once and another spelling of it twice: all 3 are one address, so the second
// time of the other spelling is listed with the result too, never as not checked.
func TestFileCheckCopyOfAnotherSpellingGoesWithTheFirst(t *testing.T) {
	page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Wiki</title>") }))
	first := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: page, Path: "/app"}
	again := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: page, Path: "/app/"}
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, &FilePlan{Addresses: []FileAddress{first, again}, Copies: []int{0, 1}})
	n := notesOf(t, o)
	if len(rows) != 1 || n.Summary.SamePage != 2 || n.Summary.NotChecked != 0 {
		t.Errorf("%d results, summary %+v, want 1 result and 2 copies of it; not checked: %+v", len(rows), n.Summary, n.Groups[FileGroupNotChecked])
	}
	for _, e := range n.Groups[FileGroupSamePage] {
		if e.Address != FileAddressText(again) || e.Reason != scanfacts.FileCopy {
			t.Errorf("listed %+v, want the other spelling as a copy", e)
		}
	}
	addsUp(t, n.Summary)
}
