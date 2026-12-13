package discovery

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Owner 2026-12-13: every address in a file gets its own result. Two addresses share one result only when HOPS
// sees they end at the same page (after redirects, the same address by the one rule, linkkey.Key); the result
// then uses the file's address that is that page, else the first of them in the file. An address HOPS can't
// follow to its end (no answer, a certificate that isn't valid) is never merged. Every site here is on this
// computer.

// Two addresses on one site that answer with different pages are two results.
func TestFileCheckTwoAddressesOnOneSiteAreTwoResults(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, "<title>Home Wiki</title>")
		case "/grafana":
			fmt.Fprint(w, "<title>Grafana</title>")
		default:
			http.NotFound(w, r)
		}
	}))
	at := func(p string) FileAddress { return FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port, Path: p} }
	o, _, d, rows := runFileCheckFor(t, []FileAddress{at(""), at("/grafana")}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, entries = %+v: want a result for each address", rows, d.entries)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	got := map[string]string{}
	for _, r := range rows {
		got[r.URL] = r.Name
		if len(r.Paths) != 0 {
			t.Errorf("%s offers other addresses from the file: %+v", r.URL, r.Paths)
		}
	}
	if got[base+"/"] != "Home Wiki" || got[base+"/grafana"] != "Grafana" {
		t.Errorf("results = %v", got)
	}
	s := notesOf(t, o).Summary
	if s.Rows != 2 || s.SamePage != 0 || s.Found != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// An address that sends visitors to another address of the file shares its result: the result is the page's own
// address (even when the file names it second), and the other is listed with why.
func TestFileCheckARedirectToAnotherAddressOfTheFileSharesItsResult(t *testing.T) {
	var pages atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/page", http.StatusFound)
		case "/page":
			pages.Add(1)
			fmt.Fprint(w, "<title>Photos</title>")
		default:
			http.NotFound(w, r)
		}
	}))
	root := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
	page := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port, Path: "/page"}
	o, _, d, rows := runFileCheckFor(t, []FileAddress{root, page}, nil)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if len(rows) != 1 || rows[0].URL != base+"/page" || rows[0].Name != "Photos" {
		t.Fatalf("rows = %+v, entries = %+v: want one result, at the page's own address", rows, d.entries)
	}
	why, ok := reasonIn(t, o, FileGroupSamePage, FileAddressText(root))
	if !ok || why.Reason != scanfacts.FileSamePage || why.Link != base+"/page" {
		t.Errorf("the address that sends visitors there: %+v (listed %v), want it in the same-page group with the result's address", why, ok)
	}
	s := notesOf(t, o).Summary
	if s.Rows != 1 || s.SamePage != 1 || s.Found != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// Two addresses that both send visitors to a page the file doesn't name share one result: the first of them in
// the file.
func TestFileCheckTwoRedirectsToOnePageShareTheFirstsResult(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a", "/b":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			fmt.Fprint(w, "<title>Final</title>")
		default:
			http.NotFound(w, r)
		}
	}))
	at := func(p string) FileAddress { return FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port, Path: p} }
	o, _, d, rows := runFileCheckFor(t, []FileAddress{at("/b"), at("/a")}, nil)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if len(rows) != 1 || rows[0].URL != base+"/b" {
		t.Fatalf("rows = %+v, entries = %+v: want one result, the file's first of the two", rows, d.entries)
	}
	if why, ok := reasonIn(t, o, FileGroupSamePage, base+"/a"); !ok || why.Link != base+"/b" {
		t.Errorf("the second: %+v (listed %v)", why, ok)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// Neither address answers: HOPS can't tell where they end, so both keep their own entry.
func TestFileCheckAddressesThatDontAnswerAreNeverMerged(t *testing.T) {
	dead := closedPort(t)
	root := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: dead}
	page := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: dead, Path: "/page"}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{root, page}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, a := range []FileAddress{root, page} {
		if _, ok := reasonIn(t, o, FileGroupNoAnswer, FileAddressText(a)); !ok {
			t.Errorf("%s isn't listed as didn't answer", FileAddressText(a))
		}
	}
	s := notesOf(t, o).Summary
	if s.NoAnswer != 2 || s.SamePage != 0 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// An internet site whose certificate isn't valid: HOPS doesn't read its pages, so it can't tell where its
// addresses end, and each is its own result.
func TestFileCheckAddressesOfASiteWhoseCertificateIsntValidAreNeverMerged(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	var hits atomic.Int32
	port := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "bank.example.com"), appPage("Your Bank", &hits))
	withFakeFileDNS(t, map[string][]string{"bank.example.com": {"127.0.0.2"}})
	at := func(p string) FileAddress {
		return FileAddress{Scheme: "https", Host: "bank.example.com", Port: port, Path: p}
	}
	o, _, d, rows := runFileCheckFor(t, []FileAddress{at(""), at("/login")}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, entries = %+v: want a result for each address", rows, d.entries)
	}
	for _, r := range rows {
		if !r.CertNotValid {
			t.Errorf("row = %+v", r)
		}
	}
	s := notesOf(t, o).Summary
	if s.Rows != 2 || s.SamePage != 0 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
}

// A line the file has twice is checked once; the copy is listed with why: with the result's same-page addresses,
// saying the file has it more than once (phase 3.7c d6, D11).
func TestFileCheckAnAddressTwiceInTheFileIsCheckedOnce(t *testing.T) {
	var hits atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			hits.Add(1)
			fmt.Fprint(w, "<title>Home Wiki</title>")
			return
		}
		http.NotFound(w, r)
	}))
	line := fmt.Sprintf("http://127.0.0.1:%d/\n", port)
	ex := ExtractAddresses(line + line)
	plan := PlanFromExtracted(ex)
	plan.Upload.Found, plan.Upload.NotRead = FileAddressCount(ex), ex.NotRead // as the upload counts them
	o, _ := newLimitsOrchestrator(t)
	_, _, d, rows := submitPlanAndWait(t, o, plan)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("the page was asked for %d times, want once", n)
	}
	n := notesOf(t, o)
	if g := n.Groups[FileGroupSamePage]; len(g) != 1 || g[0].Reason != scanfacts.FileCopy || g[0].Address != rows[0].FileAddress {
		t.Errorf("same-page group = %+v, want the copy of %q", g, rows[0].FileAddress)
	}
	if s := n.Summary; s.Found != 2 || s.Rows != 1 || s.SamePage != 1 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
}

// The same address written two ways (by the one rule, before anything is opened) is checked once.
func TestFileCheckTheSameAddressWrittenTwoWaysIsCheckedOnce(t *testing.T) {
	var hits atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app" || r.URL.Path == "/app/" {
			hits.Add(1)
			fmt.Fprint(w, "<title>App</title>")
			return
		}
		http.NotFound(w, r)
	}))
	first := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port, Path: "/app"}
	second := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port, Path: "/app/"}
	o, _, d, rows := runFileCheckFor(t, []FileAddress{first, second}, nil)
	if len(rows) != 1 || rows[0].FileAddress != FileAddressText(first) {
		t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("asked %d times, want once", n)
	}
	if why, ok := reasonIn(t, o, FileGroupSamePage, FileAddressText(second)); !ok || why.Reason != scanfacts.FileCopy {
		t.Errorf("the second spelling: %+v (listed %v)", why, ok)
	}
	addsUp(t, notesOf(t, o).Summary)
}
