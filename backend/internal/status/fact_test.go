package status

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.10 b2: a check's result is kept as a fact (an outcome and the answer's code), and every word each reader is
// shown is made from that fact. These tests hold the new way to the words the old path showed (the stored badge text
// for a signed-in admin, its signed-out form for a viewer, and Dead links' "Last error"), written out below as they
// were when the old path went (phase 3.10 b4b), with the causes changed on purpose (changedOnPurpose) in their new
// words; up, down or error is the same.

// probeWords are each real probe's words (TestFact_GoldenWordsFromRealProbes), by case: the admin's, a signed-out
// viewer's, and Dead links' "Last error" ("" for a tile that is up).
var probeWords = map[string][3]string{
	"up":                                   {"", "", ""},
	"up after a redirect":                  {"", "", ""},
	"asks for a sign-in 401":               {"asks for a sign-in (401)", "asks for a sign-in (401)", ""},
	"asks for a sign-in 403":               {"asks for a sign-in (403)", "asks for a sign-in (403)", ""},
	"page not found":                       {"page not found (404); edit the tile and check its address", "page not found (404)", "Answering with an error: page not found (404); edit the tile and check its address"},
	"another 4xx":                          {"it answered with error code 418; edit the tile and check its address", "it answered with error code 418", "Answering with an error: it answered with error code 418; edit the tile and check its address"},
	"500":                                  {"the service hit a problem (500); check that the service is working", "the service hit a problem (500)", "Offline: the service hit a problem (500); check that the service is working"},
	"502":                                  {"the service behind it isn't answering (502); check that the service behind it is running", "the service behind it isn't answering (502)", "Offline: the service behind it isn't answering (502); check that the service behind it is running"},
	"503":                                  {"the service says it's unavailable (503); check that the service is working", "the service says it's unavailable (503)", "Offline: the service says it's unavailable (503); check that the service is working"},
	"504":                                  {"the service behind it didn't answer in time (504); check that the service behind it is running", "the service behind it didn't answer in time (504)", "Offline: the service behind it didn't answer in time (504); check that the service behind it is running"},
	"another 5xx":                          {"it answered with error code 599; check that the service is working", "it answered with error code 599", "Offline: it answered with error code 599; check that the service is working"},
	"own codes: listed":                    {"", "", ""},
	"own codes: a listed 401 says nothing": {"", "", ""},
	"own codes: an unlisted 4xx":           {"it answered 401, which isn't in this tile's \"Only these answer codes\" list", "", "Answering with an error: it answered 401, which isn't in this tile's \"Only these answer codes\" list"},
	"own codes: an unlisted 5xx":           {"it answered 503, which isn't in this tile's \"Only these answer codes\" list", "the service says it's unavailable (503)", "Offline: it answered 503, which isn't in this tile's \"Only these answer codes\" list"},
	"own codes: an unlisted 2xx":           {"it answered 204, which isn't in this tile's \"Only these answer codes\" list", "", "Offline: it answered 204, which isn't in this tile's \"Only these answer codes\" list"},
	"page has the text":                    {"", "", ""},
	"text missing":                         {"the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)", "", "Offline: the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)"},
	"text missing: the code fails first":   {"the service hit a problem (500); check that the service is working", "the service hit a problem (500)", "Offline: the service hit a problem (500); check that the service is working"},
	"the page broke off":                   {"the page started to load, then the connection broke; check that the service is running", "the page started to load, then the connection broke", "Offline: the page started to load, then the connection broke; check that the service is running"},
	"the page took too long":               {"no answer within 1 second; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)", "no answer in time", "Offline: no answer within 1 second; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)"},
	"no answer in time":                    {"no answer within 1 second; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)", "no answer in time", "Offline: no answer within 1 second; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)"},
	"nothing listening":                    {"the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address", "the site didn't answer, as nothing is listening at that address", "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address"},
	"name not found":                       {"the name couldn't be found; edit the tile and check the name in its address", "the name couldn't be found", "Offline: the name couldn't be found; edit the tile and check the name in its address"},
	"name not looked up":                   {"the name couldn't be looked up; check that the computer HOPS runs on can look up names", "the name couldn't be looked up", "Offline: the name couldn't be looked up; check that the computer HOPS runs on can look up names"},
	"not a web address":                    {"Not checked: only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address."},
	"no address at all":                    {"Not checked: only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address."},
	"an address HOPS never contacts":       {"Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, or turn its status check Off.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, or turn its status check Off."},
	"sent on to an address HOPS never contacts": {"it sent HOPS on to an address HOPS never checks; edit the tile and check its address", "it sent HOPS on to an address HOPS never checks", "Offline: it sent HOPS on to an address HOPS never checks; edit the tile and check its address"},
	"sent on to a name HOPS never contacts":     {"it sent HOPS on to an address HOPS never checks; edit the tile and check its address", "it sent HOPS on to an address HOPS never checks", "Offline: it sent HOPS on to an address HOPS never checks; edit the tile and check its address"},
	"sent on too often":                         {"it kept sending HOPS on to another page, too many times; edit the tile and check its address", "it kept sending HOPS on to another page, too many times", "Offline: it kept sending HOPS on to another page, too many times; edit the tile and check its address"},
	"sent on to a non-web address":              {"it sent HOPS on to an address that isn't a web address, which HOPS can't check; edit the tile and check its address", "it sent HOPS on to an address that isn't a web address, which HOPS can't check", "Offline: it sent HOPS on to an address that isn't a web address, which HOPS can't check; edit the tile and check its address"},
	"SSH up":                                    {"", "", ""},
	"SSH nothing listening":                     {"the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address", "the site didn't answer, as nothing is listening at that address", "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address"},
	"SSH name not found":                        {"the name couldn't be found; edit the tile and check the name in its address", "the name couldn't be found", "Offline: the name couldn't be found; edit the tile and check the name in its address"},
	"SSH bad address":                           {"Not checked: this tile's address isn't valid. Edit the tile and check its address.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: this tile's address isn't valid. Edit the tile and check its address."},
	"SSH no host":                               {"Not checked: this tile's address isn't valid. Edit the tile and check its address.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: this tile's address isn't valid. Edit the tile and check its address."},
	"SSH an address HOPS never contacts":        {"Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, or turn its status check Off.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, or turn its status check Off."},
}

// connectionWords are each failed connection's words (TestFact_GoldenWordsFromFailedConnections), as probeWords.
var connectionWords = map[string][3]string{
	"refused":                                {"the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address", "the site didn't answer, as nothing is listening at that address", "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address"},
	"cut off":                                {"the site cut the connection off before it answered; check that the service is running", "the site cut the connection off before it answered", "Offline: the site cut the connection off before it answered; check that the service is running"},
	"host unreachable":                       {"HOPS can't reach that address from the computer it runs on; check that the computer at that address is switched on and connected", "HOPS can't reach that address from the computer it runs on", "Offline: HOPS can't reach that address from the computer it runs on; check that the computer at that address is switched on and connected"},
	"network unreachable":                    {"HOPS can't reach that address from the computer it runs on; check that the computer at that address is switched on and connected", "HOPS can't reach that address from the computer it runs on", "Offline: HOPS can't reach that address from the computer it runs on; check that the computer at that address is switched on and connected"},
	"name not found":                         {"the name couldn't be found; edit the tile and check the name in its address", "the name couldn't be found", "Offline: the name couldn't be found; edit the tile and check the name in its address"},
	"name not looked up":                     {"the name couldn't be looked up; check that the computer HOPS runs on can look up names", "the name couldn't be looked up", "Offline: the name couldn't be looked up; check that the computer HOPS runs on can look up names"},
	"name lookup timed out":                  {"no answer within 7 seconds; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)", "no answer in time", "Offline: no answer within 7 seconds; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)"},
	"deadline":                               {"no answer within 7 seconds; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)", "no answer in time", "Offline: no answer within 7 seconds; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)"},
	"unknown":                                {"couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts", "couldn't connect", "Offline: couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts"},
	"too many redirects":                     {"it kept sending HOPS on to another page, too many times; edit the tile and check its address", "it kept sending HOPS on to another page, too many times", "Offline: it kept sending HOPS on to another page, too many times; edit the tile and check its address"},
	"redirect not web":                       {"it sent HOPS on to an address that isn't a web address, which HOPS can't check; edit the tile and check its address", "it sent HOPS on to an address that isn't a web address, which HOPS can't check", "Offline: it sent HOPS on to an address that isn't a web address, which HOPS can't check; edit the tile and check its address"},
	"redirected to a blocked address":        {"it sent HOPS on to an address HOPS never checks; edit the tile and check its address", "it sent HOPS on to an address HOPS never checks", "Offline: it sent HOPS on to an address HOPS never checks; edit the tile and check its address"},
	"own name resolved to a blocked address": {"Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, or turn its status check Off.", "Not checked: HOPS doesn't check this tile's address.", "Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, or turn its status check Off."},
}

// tileOf is the tile as CheckedTiles reads it for the entry the probe used: its wait in effect and its own rules.
func tileOf(e Entry) store.CheckedTile {
	return store.CheckedTile{ID: e.ID, URL: e.URL, TimeoutSeconds: e.TimeoutSeconds, Rules: e.Rules}
}

// changedOnPurpose are the causes whose words differ from the old path's, on purpose (phase 3.10 b4, controller: the
// old words weren't true): a signed-out viewer was told "couldn't connect" (on a badge reading "Answering with an
// error") where nothing was contacted; a redirect HOPS stopped at was "couldn't connect" with the reason in Settings ›
// Logs, though the cause is known; and since b4w B2, every cause an admin can act on says what to check or do. Every
// other cause keeps today's exact words.
var changedOnPurpose = map[string]struct{ admin, viewer, dead string }{
	store.OutcomeNotWeb:     {shownNotChecked, shownViewerNotChecked, shownNotChecked},
	store.OutcomeBadAddress: {shownBadAddress, shownViewerNotChecked, shownBadAddress},
	// b4w B2 (R29): an admin's words say what to check or do; a signed-out viewer's keep to the cause alone.
	store.OutcomeBlocked: {shownBlocked + " " + adminBlockedNext, shownViewerNotChecked, shownBlocked + " " + adminBlockedNext},
	store.OutcomeTooManyRedirects: {"it kept sending HOPS on to another page, too many times; edit the tile and check its address",
		"it kept sending HOPS on to another page, too many times",
		"Offline: it kept sending HOPS on to another page, too many times; edit the tile and check its address"},
	store.OutcomeRedirectNotWeb: {"it sent HOPS on to an address that isn't a web address, which HOPS can't check; edit the tile and check its address",
		"it sent HOPS on to an address that isn't a web address, which HOPS can't check",
		"Offline: it sent HOPS on to an address that isn't a web address, which HOPS can't check; edit the tile and check its address"},
	// HOPS did connect (phase 3.10 b4b, controller: a viewer's "couldn't connect" wasn't true); the cause carries no
	// address, so a viewer sees it too.
	store.OutcomeRedirectBlocked: {"it sent HOPS on to an address HOPS never checks; edit the tile and check its address",
		"it sent HOPS on to an address HOPS never checks",
		"Offline: it sent HOPS on to an address HOPS never checks; edit the tile and check its address"},
	store.OutcomeReadFailed: {"the page started to load, then the connection broke; check that the service is running",
		"the page started to load, then the connection broke",
		"Offline: the page started to load, then the connection broke; check that the service is running"},
	store.OutcomeRefused: {"the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address",
		"the site didn't answer, as nothing is listening at that address",
		"Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address"},
	store.OutcomeReset: {"the site cut the connection off before it answered; check that the service is running",
		"the site cut the connection off before it answered",
		"Offline: the site cut the connection off before it answered; check that the service is running"},
	// It was said alone, with no Offline word (b4w B2).
	store.OutcomeUnreachable: {"HOPS can't reach that address from the computer it runs on; check that the computer at that address is switched on and connected",
		"HOPS can't reach that address from the computer it runs on",
		"Offline: HOPS can't reach that address from the computer it runs on; check that the computer at that address is switched on and connected"},
	store.OutcomeName: {"the name couldn't be found; edit the tile and check the name in its address", "the name couldn't be found",
		"Offline: the name couldn't be found; edit the tile and check the name in its address"},
	store.OutcomeNameLookup: {"the name couldn't be looked up; check that the computer HOPS runs on can look up names",
		"the name couldn't be looked up", "Offline: the name couldn't be looked up; check that the computer HOPS runs on can look up names"},
}

// sameWords fails unless the fact's words for each reader are want (the admin's, a viewer's, Dead links'), and its
// status wantStatus. A cause changed on purpose must have its new words in want.
func sameWords(t *testing.T, name string, want [3]string, known bool, f Fact, tile store.CheckedTile, wantStatus string) {
	t.Helper()
	if !known {
		t.Errorf("%s: no words written out for this case", name)
		return
	}
	admin, viewer, dead := want[0], want[1], want[2]
	if c, ok := changedOnPurpose[f.Outcome]; ok && (c.admin != admin || c.viewer != viewer || c.dead != dead) {
		t.Errorf("%s: written-out words %q aren't the words %s changed to on purpose", name, want, f.Outcome)
	}
	if got := f.AdminWords(tile); got != admin {
		t.Errorf("%s: admin words %q, want %q", name, got, admin)
	}
	if got := f.ViewerWords(tile); got != viewer {
		t.Errorf("%s: viewer words %q, want %q", name, got, viewer)
	}
	if got := f.DeadLinksWords(tile); got != dead {
		t.Errorf("%s: Dead links words %q, want %q", name, got, dead)
	}
	if got := f.Status(); got != wantStatus {
		t.Errorf("%s: status %q, want %q", name, got, wantStatus)
	}
}

func redirectTo(t *testing.T, target string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func openPort(t *testing.T) string {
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
			conn.Close()
		}
	}()
	return ln.Addr().String()
}

// Every cause a real probe can meet on this computer, through the checker itself: the fact it makes, and the words
// made from that fact for each reader, against the words the old path keeps.
func TestFact_GoldenWordsFromRealProbes(t *testing.T) {
	c := newBareChecker(t)
	c.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "meta.invalid":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "slow-dns.invalid":
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	c.client = c.buildClient()
	codes := func(s string) []configdoc.CodeRange {
		r, err := configdoc.ParseUpCodes(s)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	hijacked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			conn.Close()
		}
	}))
	t.Cleanup(hijacked.Close)
	slowBody := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(slowBody.Close)
	stalled := httptest.NewServer(stall(3 * time.Second))
	t.Cleanup(stalled.Close)
	loop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	t.Cleanup(loop.Close)

	for _, tc := range []struct {
		name       string
		entry      Entry
		outcome    string
		code       int
		wantStatus string
	}{
		{"up", Entry{URL: codeServer(t, 200).URL}, store.OutcomeOK, 200, "up"},
		{"up after a redirect", Entry{URL: redirectTo(t, codeServer(t, 204).URL)}, store.OutcomeOK, 204, "up"},
		{"asks for a sign-in 401", Entry{URL: codeServer(t, 401).URL}, store.OutcomeOK, 401, "up"},
		{"asks for a sign-in 403", Entry{URL: codeServer(t, 403).URL}, store.OutcomeOK, 403, "up"},
		{"page not found", Entry{URL: codeServer(t, 404).URL}, store.OutcomeCode, 404, "error"},
		{"another 4xx", Entry{URL: codeServer(t, 418).URL}, store.OutcomeCode, 418, "error"},
		{"500", Entry{URL: codeServer(t, 500).URL}, store.OutcomeCode, 500, "down"},
		{"502", Entry{URL: codeServer(t, 502).URL}, store.OutcomeCode, 502, "down"},
		{"503", Entry{URL: codeServer(t, 503).URL}, store.OutcomeCode, 503, "down"},
		{"504", Entry{URL: codeServer(t, 504).URL}, store.OutcomeCode, 504, "down"},
		{"another 5xx", Entry{URL: codeServer(t, 599).URL}, store.OutcomeCode, 599, "down"},
		{"own codes: listed", Entry{URL: codeServer(t, 404).URL, Rules: configdoc.StatusRules{UpCodes: codes("404")}},
			store.OutcomeOK, 404, "up"},
		{"own codes: a listed 401 says nothing", Entry{URL: codeServer(t, 401).URL,
			Rules: configdoc.StatusRules{UpCodes: codes("200-299, 401")}}, store.OutcomeOK, 401, "up"},
		{"own codes: an unlisted 4xx", Entry{URL: codeServer(t, 401).URL, Rules: configdoc.StatusRules{UpCodes: codes("200")}},
			store.OutcomeCode, 401, "error"},
		{"own codes: an unlisted 5xx", Entry{URL: codeServer(t, 503).URL, Rules: configdoc.StatusRules{UpCodes: codes("200")}},
			store.OutcomeCode, 503, "down"},
		{"own codes: an unlisted 2xx", Entry{URL: codeServer(t, 204).URL, Rules: configdoc.StatusRules{UpCodes: codes("200")}},
			store.OutcomeCode, 204, "down"},
		{"page has the text", Entry{URL: bodyServer(t, "<h1>Welcome</h1>").URL, Rules: configdoc.StatusRules{MustContain: "welcome"}},
			store.OutcomeOK, 200, "up"},
		{"text missing", Entry{URL: bodyServer(t, "hello").URL, Rules: configdoc.StatusRules{MustContain: "welcome"}},
			store.OutcomeTextMissing, 0, "down"},
		{"text missing: the code fails first", Entry{URL: codeServer(t, 500).URL, Rules: configdoc.StatusRules{MustContain: "welcome"}},
			store.OutcomeCode, 500, "down"},
		{"the page broke off", Entry{URL: hijacked.URL, Rules: configdoc.StatusRules{MustContain: "welcome"}},
			store.OutcomeReadFailed, 0, "down"},
		{"the page took too long", Entry{URL: slowBody.URL, TimeoutSeconds: 1, Rules: configdoc.StatusRules{MustContain: "welcome"}},
			store.OutcomeTimeout, 0, "down"},
		{"no answer in time", Entry{URL: stalled.URL, TimeoutSeconds: 1}, store.OutcomeTimeout, 0, "down"},
		{"nothing listening", Entry{URL: "http://" + closedPort(t) + "/"}, store.OutcomeRefused, 0, "down"},
		{"name not found", Entry{URL: "http://nothing.invalid/"}, store.OutcomeName, 0, "down"},
		{"name not looked up", Entry{URL: "http://slow-dns.invalid/"}, store.OutcomeNameLookup, 0, "down"},
		{"not a web address", Entry{URL: "ftp://files.example.lan/"}, store.OutcomeNotWeb, 0, "error"},
		{"no address at all", Entry{URL: "nas.example.lan"}, store.OutcomeNotWeb, 0, "error"},
		{"an address HOPS never contacts", Entry{URL: "http://169.254.169.254/latest"}, store.OutcomeBlocked, 0, "error"},
		{"sent on to an address HOPS never contacts", Entry{URL: redirectTo(t, "http://169.254.169.254/latest")},
			store.OutcomeRedirectBlocked, 0, "down"},
		{"sent on to a name HOPS never contacts", Entry{URL: redirectTo(t, "http://meta.invalid/latest")},
			store.OutcomeRedirectBlocked, 0, "down"},
		{"sent on too often", Entry{URL: loop.URL}, store.OutcomeTooManyRedirects, 0, "down"},
		{"sent on to a non-web address", Entry{URL: redirectTo(t, "ftp://files.example.lan/")}, store.OutcomeRedirectNotWeb, 0, "down"},
		{"SSH up", Entry{URL: "ssh://admin@" + openPort(t)}, store.OutcomeOK, 0, "up"},
		{"SSH nothing listening", Entry{URL: "ssh://" + closedPort(t)}, store.OutcomeRefused, 0, "down"},
		{"SSH name not found", Entry{URL: "ssh://nothing.invalid"}, store.OutcomeName, 0, "down"},
		{"SSH bad address", Entry{URL: "ssh://nas.example.lan:0"}, store.OutcomeBadAddress, 0, "error"},
		{"SSH no host", Entry{URL: "ssh://"}, store.OutcomeBadAddress, 0, "error"},
		{"SSH an address HOPS never contacts", Entry{URL: "ssh://169.254.169.254"}, store.OutcomeBlocked, 0, "error"},
	} {
		e := tc.entry
		e.ID = "t"
		if e.TimeoutSeconds == 0 {
			e.TimeoutSeconds = 2
		}
		res := c.checkEntry(e)
		f := factOf(res)
		if f.Outcome != tc.outcome || f.HTTPCode != tc.code {
			t.Errorf("%s: fact %+v, want %s %d (status %q, words %q)", tc.name, f, tc.outcome, tc.code, res.status, res.shown)
			continue
		}
		if res.status != tc.wantStatus {
			t.Errorf("%s: today's status %q, want %q", tc.name, res.status, tc.wantStatus)
		}
		want, known := probeWords[tc.name]
		sameWords(t, tc.name, want, known, f, tileOf(e), tc.wantStatus)
	}
}

// The failures a probe on this computer can't stage (a cut-off connection, an unreachable network, a cause HOPS has
// no words for), and those whose error carries the cause, through failRequest as the checker meets them.
func TestFact_GoldenWordsFromFailedConnections(t *testing.T) {
	dial := func(errno syscall.Errno) error { return fmt.Errorf("dial tcp 192.0.2.5:8080: %w", errno) }
	blocked := fmt.Errorf("dial tcp: %w: 169.254.169.254", netguard.ErrBlocked)
	for _, tc := range []struct {
		name       string
		err        error
		redirected bool
		outcome    string
		wantStatus string
	}{
		{"refused", dial(syscall.ECONNREFUSED), false, store.OutcomeRefused, "down"},
		{"cut off", dial(syscall.ECONNRESET), false, store.OutcomeReset, "down"},
		{"host unreachable", dial(syscall.EHOSTUNREACH), false, store.OutcomeUnreachable, "down"},
		{"network unreachable", dial(syscall.ENETUNREACH), false, store.OutcomeUnreachable, "down"},
		{"name not found", &net.DNSError{Err: "no such host", Name: "nas.example.lan", IsNotFound: true}, false, store.OutcomeName, "down"},
		{"name not looked up", &net.DNSError{Err: "server misbehaving", Name: "nas.example.lan"}, false, store.OutcomeNameLookup, "down"},
		{"name lookup timed out", &net.DNSError{Err: "i/o timeout", Name: "nas.example.lan", IsTimeout: true}, false, store.OutcomeTimeout, "down"},
		{"deadline", context.DeadlineExceeded, false, store.OutcomeTimeout, "down"},
		{"unknown", errors.New("tls: handshake failure"), false, store.OutcomeUnknown, "down"},
		{"too many redirects", &urlError{errTooManyRedirects}, true, store.OutcomeTooManyRedirects, "down"},
		{"redirect not web", &urlError{errRedirectNotWeb}, true, store.OutcomeRedirectNotWeb, "down"},
		{"redirected to a blocked address", blocked, true, store.OutcomeRedirectBlocked, "down"},
		// A name that resolved to an address HOPS never contacts: today "down" here but "error" when the address is
		// written as one (checkEntryCtx's own check). The words are the same sentence ("Not checked: …") for every
		// reader; the fact is one, so its status is one: error, as the other "Not checked" outcomes.
		{"own name resolved to a blocked address", blocked, false, store.OutcomeBlocked, "error"},
	} {
		res := statusCheckResult{entryID: "t"}
		res.failRequest(tc.err, tc.redirected, 7*time.Second)
		f := factOf(res)
		if f.Outcome != tc.outcome || f.HTTPCode != 0 {
			t.Errorf("%s: fact %+v, want %s", tc.name, f, tc.outcome)
			continue
		}
		want, known := connectionWords[tc.name]
		sameWords(t, tc.name, want, known, f, store.CheckedTile{ID: "t", TimeoutSeconds: 7}, tc.wantStatus)
	}
}

// urlError wraps a redirect refusal as the HTTP client returns it.
type urlError struct{ err error }

func (e *urlError) Error() string { return "Get \"http://192.0.2.5/\": " + e.err.Error() }
func (e *urlError) Unwrap() error { return e.err }

// The outcome mapping: every cause the checker tells apart is an outcome on the list, and every outcome on the list
// but a certificate problem (which today's checker never stops at) comes from a probe.
func TestFact_EveryCauseHasAnOutcomeOnTheList(t *testing.T) {
	made := map[string]bool{store.OutcomeOK: true, store.OutcomeCode: true}
	for c := causeNone + 1; c < causeEnd; c++ {
		f := factOf(statusCheckResult{status: "down", cause: c})
		if !slices.Contains(store.StatusOutcomes, f.Outcome) {
			t.Errorf("cause %d: outcome %q isn't on store.StatusOutcomes", c, f.Outcome)
		}
		made[f.Outcome] = true
	}
	for _, o := range store.StatusOutcomes {
		if !made[o] && o != store.OutcomeTLS {
			t.Errorf("outcome %q comes from no cause", o)
		}
	}
	// A failure that named no cause is never written as up.
	if f := factOf(statusCheckResult{status: "down"}); f.Outcome != store.OutcomeUnknown {
		t.Errorf("a failure with no cause: %+v, want unknown", f)
	}
	if f := factOf(statusCheckResult{status: "error", httpCode: 404}); f.Outcome != store.OutcomeCode || f.HTTPCode != 404 {
		t.Errorf("an answer that isn't up: %+v, want code 404", f)
	}
}

// Up, down or error from the fact alone: an up code is up (401 and 403 too: signed-in only), a 4xx that isn't up is
// an error, any other code that isn't up is down; "Not checked" outcomes are errors, every other failure is down.
func TestFact_StatusFromTheFact(t *testing.T) {
	for _, tc := range []struct {
		f    Fact
		want string
	}{
		{Fact{Outcome: store.OutcomeOK, HTTPCode: 200}, "up"}, {Fact{Outcome: store.OutcomeOK, HTTPCode: 302}, "up"}, {Fact{Outcome: store.OutcomeOK, HTTPCode: 401}, "up"},
		{Fact{Outcome: store.OutcomeOK, HTTPCode: 403}, "up"}, {Fact{Outcome: store.OutcomeOK, HTTPCode: 404}, "up"}, {Fact{Outcome: store.OutcomeOK, HTTPCode: 0}, "up"},
		{Fact{Outcome: store.OutcomeCode, HTTPCode: 400}, "error"}, {Fact{Outcome: store.OutcomeCode, HTTPCode: 404}, "error"}, {Fact{Outcome: store.OutcomeCode, HTTPCode: 499}, "error"},
		{Fact{Outcome: store.OutcomeCode, HTTPCode: 500}, "down"}, {Fact{Outcome: store.OutcomeCode, HTTPCode: 503}, "down"}, {Fact{Outcome: store.OutcomeCode, HTTPCode: 599}, "down"},
		{Fact{Outcome: store.OutcomeCode, HTTPCode: 204}, "down"}, {Fact{Outcome: store.OutcomeCode, HTTPCode: 101}, "down"}, {Fact{Outcome: store.OutcomeCode, HTTPCode: 700}, "down"},
		{Fact{Outcome: store.OutcomeNotWeb, HTTPCode: 0}, "error"}, {Fact{Outcome: store.OutcomeBadAddress, HTTPCode: 0}, "error"}, {Fact{Outcome: store.OutcomeBlocked, HTTPCode: 0}, "error"},
		{Fact{Outcome: store.OutcomeTimeout, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeRefused, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeTextMissing, HTTPCode: 0}, "down"},
		{Fact{Outcome: store.OutcomeTLS, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeName, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeNameLookup, HTTPCode: 0}, "down"},
		{Fact{Outcome: store.OutcomeRedirectBlocked, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeTooManyRedirects, HTTPCode: 0}, "down"},
		{Fact{Outcome: store.OutcomeRedirectNotWeb, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeReadFailed, HTTPCode: 0}, "down"},
		{Fact{Outcome: store.OutcomeReset, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeUnreachable, HTTPCode: 0}, "down"}, {Fact{Outcome: store.OutcomeUnknown, HTTPCode: 0}, "down"},
	} {
		if got := tc.f.Status(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.f, got, tc.want)
		}
	}
}

// The words, written out: the fact's words for each reader, with the admin's "no answer within N seconds" from the tile's wait
// in effect now (the HOPS default of 10 s when it has none); a signed-out viewer isn't told the wait (Task 7.27).
func TestFact_WordsWrittenOut(t *testing.T) {
	logs := "couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts"
	// b4w B2 (R29): what an admin could check or do follows the cause; a signed-out viewer sees the cause alone.
	wait := "check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)"
	blocked := "Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and change its address, " +
		"or turn its status check Off."
	reach := "HOPS can't reach that address from the computer it runs on; check that the computer at that address is " +
		"switched on and connected"
	for _, tc := range []struct {
		f                   Fact
		tile                store.CheckedTile
		admin, viewer, dead string
	}{
		{Fact{Outcome: store.OutcomeTimeout, HTTPCode: 0}, store.CheckedTile{TimeoutSeconds: 7}, "no answer within 7 seconds; " + wait, "no answer in time",
			"Offline: no answer within 7 seconds; " + wait},
		{Fact{Outcome: store.OutcomeTimeout, HTTPCode: 0}, store.CheckedTile{TimeoutSeconds: 90}, "no answer within 1 minute 30 seconds; " + wait,
			"no answer in time", "Offline: no answer within 1 minute 30 seconds; " + wait},
		{Fact{Outcome: store.OutcomeTimeout, HTTPCode: 0}, store.CheckedTile{TimeoutSeconds: 10}, "no answer within 10 seconds; " + wait, "no answer in time",
			"Offline: no answer within 10 seconds; " + wait},
		{Fact{Outcome: store.OutcomeCode, HTTPCode: 404}, store.CheckedTile{}, "page not found (404); edit the tile and check its address",
			"page not found (404)", "Answering with an error: page not found (404); edit the tile and check its address"},
		{Fact{Outcome: store.OutcomeOK, HTTPCode: 401}, store.CheckedTile{}, "asks for a sign-in (401)", "asks for a sign-in (401)", ""},
		{Fact{Outcome: store.OutcomeOK, HTTPCode: 200}, store.CheckedTile{}, "", "", ""},
		{Fact{Outcome: store.OutcomeNotWeb, HTTPCode: 0}, store.CheckedTile{}, shownNotChecked,
			"Not checked: HOPS doesn't check this tile's address.", shownNotChecked},
		{Fact{Outcome: store.OutcomeBlocked, HTTPCode: 0}, store.CheckedTile{}, blocked, "Not checked: HOPS doesn't check this tile's address.", blocked},
		{Fact{Outcome: store.OutcomeTooManyRedirects, HTTPCode: 0}, store.CheckedTile{},
			"it kept sending HOPS on to another page, too many times; edit the tile and check its address",
			"it kept sending HOPS on to another page, too many times",
			"Offline: it kept sending HOPS on to another page, too many times; edit the tile and check its address"},
		{Fact{Outcome: store.OutcomeUnreachable, HTTPCode: 0}, store.CheckedTile{}, reach, "HOPS can't reach that address from the computer it runs on",
			"Offline: " + reach},
		{Fact{Outcome: store.OutcomeTextMissing, HTTPCode: 0}, store.CheckedTile{}, ShownMustContainMiss, "", "Offline: " + ShownMustContainMiss},
		{Fact{Outcome: store.OutcomeUnknown, HTTPCode: 0}, store.CheckedTile{}, logs, "couldn't connect", "Offline: " + logs},
		{Fact{Outcome: store.OutcomeTLS, HTTPCode: 0}, store.CheckedTile{}, logs, "couldn't connect", "Offline: " + logs},
	} {
		if got := tc.f.AdminWords(tc.tile); got != tc.admin {
			t.Errorf("%+v admin: %q, want %q", tc.f, got, tc.admin)
		}
		if got := tc.f.ViewerWords(tc.tile); got != tc.viewer {
			t.Errorf("%+v viewer: %q, want %q", tc.f, got, tc.viewer)
		}
		if got := tc.f.DeadLinksWords(tc.tile); got != tc.dead {
			t.Errorf("%+v Dead links: %q, want %q", tc.f, got, tc.dead)
		}
	}
}

// No reader is told a word that isn't true: "couldn't connect" only where HOPS tried to connect and the cause isn't
// known, and never after "Answering with an error" (an answer came, or nothing was contacted).
func TestFact_NoUntrueWords(t *testing.T) {
	for _, o := range store.StatusOutcomes {
		for _, code := range []int{0, 404, 503} {
			f := Fact{Outcome: o, HTTPCode: code}
			tile := store.CheckedTile{TimeoutSeconds: 5}
			for reader, w := range map[string]string{"admin": f.AdminWords(tile), "viewer": f.ViewerWords(tile),
				"Dead links": f.DeadLinksWords(tile)} {
				if strings.Contains(w, "couldn't connect") && o != store.OutcomeUnknown && o != store.OutcomeTLS {
					t.Errorf("%+v %s: %q says couldn't connect", f, reader, w)
				}
				if f.Status() == "error" && strings.Contains(w, "couldn't connect") {
					t.Errorf("%+v %s: %q: an error badge with couldn't connect", f, reader, w)
				}
			}
		}
	}
}
