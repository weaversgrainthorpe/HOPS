package discovery

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c c2, E3 (a) (owner 2026-12-12): an internet site is followed through up to 3 redirects, each to an
// internet address, checked when HOPS connects (pinned to the check's own lookup), never into your home network;
// a home site keeps 1 redirect to the same name. In these tests 127.0.0.2–127.0.0.6 stand for internet sites
// (withInternetAt) and 127.0.0.1 for your home network: nothing leaves this computer.

// hopTo is a handler that sends every visitor to target (a format with the port filled in later).
func hopTo(target *string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, *target, http.StatusFound) })
}

// An internet site that sends visitors on to other internet names, 3 times, is followed to the page; its row
// keeps the address from your file and has the page's name. A user name and password in a redirect are dropped.
func TestFileCheckInternetSiteFollowsThreeRedirects(t *testing.T) {
	withInternetAt(t, "127.0.0.2", "127.0.0.3", "127.0.0.4", "127.0.0.5")
	var auth atomic.Int32
	var b, c, d string
	end := loopSiteAt(t, "127.0.0.5", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.User != nil {
			auth.Add(1)
		}
		fmt.Fprint(w, "<title>Sign in to Example</title>")
	}))
	p4 := loopSiteAt(t, "127.0.0.4", 0, hopTo(&d))
	p3 := loopSiteAt(t, "127.0.0.3", 0, hopTo(&c))
	p2 := loopSiteAt(t, "127.0.0.2", 0, hopTo(&b))
	b = fmt.Sprintf("http://www.example.com:%d/", p3)
	c = fmt.Sprintf("http://who:secret@login.example.com:%d/start", p4)
	d = fmt.Sprintf("http://127.0.0.5:%d/signin", end)
	withFakeFileDNS(t, map[string][]string{"example.com": {"127.0.0.2"}, "www.example.com": {"127.0.0.3"},
		"login.example.com": {"127.0.0.4"}})
	a := FileAddress{Scheme: "http", Host: "example.com", Port: p2}
	o, _, dd, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, entries = %+v", rows, dd.entries)
	}
	if r := rows[0]; r.URL != fileURLWith(a, "http") || r.Name != "Sign in to Example" {
		t.Errorf("row = %+v", r)
	}
	if auth.Load() != 0 {
		t.Error("a redirect's user name and password were sent on")
	}
	addsUp(t, notesOf(t, o).Summary)
}

// A fourth redirect is one too many: the address is listed as one that keeps sending visitors on, and the fourth
// place is never opened.
func TestFileCheckInternetSiteFourthRedirectTooMany(t *testing.T) {
	withInternetAt(t, "127.0.0.2", "127.0.0.3", "127.0.0.4", "127.0.0.5", "127.0.0.6")
	var last atomic.Int32
	var to3, to4, to5, to6 string
	p6 := loopSiteAt(t, "127.0.0.6", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last.Add(1)
		fmt.Fprint(w, "<title>Too far</title>")
	}))
	p5 := loopSiteAt(t, "127.0.0.5", 0, hopTo(&to6))
	p4 := loopSiteAt(t, "127.0.0.4", 0, hopTo(&to5))
	p3 := loopSiteAt(t, "127.0.0.3", 0, hopTo(&to4))
	p2 := loopSiteAt(t, "127.0.0.2", 0, hopTo(&to3))
	to3 = fmt.Sprintf("http://127.0.0.3:%d/", p3)
	to4 = fmt.Sprintf("http://127.0.0.4:%d/", p4)
	to5 = fmt.Sprintf("http://127.0.0.5:%d/", p5)
	to6 = fmt.Sprintf("http://127.0.0.6:%d/", p6)
	a := FileAddress{Scheme: "http", Host: "127.0.0.2", Port: p2}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.LeftOutTwoHops {
		t.Errorf("not a page = %+v", why)
	}
	if n := last.Load(); n != 0 {
		t.Errorf("the place after the third redirect was opened %d times", n)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// An internet site that sends visitors into your home network is not followed (written as a name, an address,
// or a name with a home address among its addresses), and says so; your home network gets no request. One that
// sends them to an address HOPS never opens, or to a name that can't be looked up, says that.
func TestFileCheckInternetRedirectIntoHomeRefused(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	var homeHits atomic.Int32
	home := loopSiteAt(t, "127.0.0.1", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		homeHits.Add(1)
		fmt.Fprint(w, "<title>NAS</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"nas.lan": {"127.0.0.1"}, "both.example.com": {"127.0.0.2", "127.0.0.1"},
		"meta.example.com": {"169.254.169.254"}}, "broken.example.com")
	cases := []struct {
		path, to string
		want     scanfacts.FileEntry
	}{
		{"/name", fmt.Sprintf("http://nas.lan:%d/", home), scanfacts.FileEntry{Reason: scanfacts.FileIntoHome}},
		{"/address", fmt.Sprintf("http://127.0.0.1:%d/", home), scanfacts.FileEntry{Reason: scanfacts.FileIntoHome}},
		{"/both", fmt.Sprintf("http://both.example.com:%d/", home), scanfacts.FileEntry{Reason: scanfacts.FileIntoHome}},
		{"/meta", "http://meta.example.com/", scanfacts.FileEntry{Reason: scanfacts.FileRedirectNoAnswer,
			Target: "meta.example.com", NoAnswer: scanfacts.NoAnswerBlocked}},
		{"/broken", "http://broken.example.com/", scanfacts.FileEntry{Reason: scanfacts.FileRedirectNotLookedUp,
			Target: "broken.example.com"}},
	}
	sends := map[string]string{}
	for _, c := range cases {
		sends[c.path] = c.to
	}
	p := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sends[r.URL.Path], http.StatusFound)
	}))
	var addrs []FileAddress
	for _, c := range cases {
		addrs = append(addrs, FileAddress{Scheme: "http", Host: "127.0.0.2", Port: p, Path: c.path})
	}
	// Each its own site (a path of a site that answered would be offered in its row instead).
	for i, a := range addrs {
		t.Run(cases[i].path, func(t *testing.T) {
			o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
			if len(rows) != 0 {
				t.Fatalf("rows = %+v", rows)
			}
			why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a))
			w := cases[i].want
			if why.Reason != w.Reason || why.Target != w.Target || why.NoAnswer != w.NoAnswer {
				t.Errorf("not a page = %+v, want %+v", why, w)
			}
			addsUp(t, notesOf(t, o).Summary)
		})
	}
	if n := homeHits.Load(); n != 0 {
		t.Errorf("your home network got %d requests from an internet site's redirects", n)
	}
}

// A home site keeps its rule: one redirect, to the same name only; another name, even on your home network,
// isn't followed.
func TestFileCheckHomeSiteRedirectRuleUnchanged(t *testing.T) {
	var other atomic.Int32
	op := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Add(1)
		fmt.Fprint(w, "<title>Other</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"other.lan": {"127.0.0.1"}})
	p := loopSite(t, http.RedirectHandler(fmt.Sprintf("http://other.lan:%d/", op), http.StatusFound))
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.FileOtherAddress {
		t.Errorf("not a page = %+v", why)
	}
	if other.Load() != 0 {
		t.Error("a home site's redirect to another name was followed")
	}
}
