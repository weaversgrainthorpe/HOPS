package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 8.47: a password or key typed into a tile's address is left out of every request the checker makes
// (configdoc.StripURLSecrets, the one rule); the tile's own address is unchanged everywhere else.

// askedServer answers every request with code and body, and keeps each request as "METHOD request-line", with
// " + Authorization" when that header came. headCode, when not 0, is the answer to a HEAD.
func askedServer(t *testing.T, headCode, code int, body string) (host string, asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := r.Method + " " + r.RequestURI
		if _, ok := r.Header["Authorization"]; ok {
			line += " + Authorization"
		}
		mu.Lock()
		got = append(got, line)
		mu.Unlock()
		if r.Method == http.MethodHead && headCode != 0 {
			w.WriteHeader(headCode)
			return
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://"), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

const (
	secretPage = "/page?a=1&apikey=abc123&b=2"
	cleanPage  = "/page?a=1&b=2"
)

func TestCheckEntry_LeavesThePasswordAndKeyOut(t *testing.T) {
	for _, tc := range []struct {
		name     string
		headCode int
		entry    Entry
		want     []string
	}{
		{"HEAD", 0, Entry{}, []string{"HEAD " + cleanPage}},
		{"HEAD, then GET", 405, Entry{}, []string{"HEAD " + cleanPage, "GET " + cleanPage}},
		{"Page must contain", 0, Entry{Rules: configdoc.StatusRules{MustContain: "all is well"}}, []string{"GET " + cleanPage}},
		{"the Inside HOPS question", 0, Entry{FrameOrigin: "http://hops.example.lan:8080"}, []string{"GET " + cleanPage}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, asked := askedServer(t, tc.headCode, 200, "all is well")
			e := tc.entry
			e.ID, e.URL, e.TimeoutSeconds = "k", "http://sam:secret@"+host+secretPage, 2
			if res := newBareChecker(t).checkEntry(e); res.status != "up" {
				t.Errorf("status %q (%s), want up", res.status, res.detail)
			}
			if got := asked(); !slices.Equal(got, tc.want) {
				t.Errorf("the site was asked %q, want %q", got, tc.want)
			}
		})
	}
}

// The tile dialog's own question (CheckFrame) asks the same way.
func TestCheckFrame_LeavesThePasswordAndKeyOut(t *testing.T) {
	host, asked := askedServer(t, 0, 200, "")
	v := newBareChecker(t).CheckFrame(context.Background(), "http://sam:secret@"+host+secretPage, "http://hops.example.lan:8080")
	if v.State != FrameOpens {
		t.Errorf("verdict %+v, want opens", v)
	}
	if got, want := asked(), []string{"GET " + cleanPage}; !slices.Equal(got, want) {
		t.Errorf("the site was asked %q, want %q", got, want)
	}
}

// An address with no password or key is asked for exactly as typed; so is a key inside the path, which can't be told
// from a page's name (the one rule's known limit).
func TestCheckEntry_AsksAsTypedWithNoSecret(t *testing.T) {
	for _, page := range []string{"/", "/page?a=1&b=2", "/a%20b/?q=x+y&&empty=&z=%2F", "/api/webhook/abc123", "/page?"} {
		host, asked := askedServer(t, 0, 200, "")
		newBareChecker(t).checkEntry(Entry{ID: "k", URL: "http://" + host + page, TimeoutSeconds: 2})
		if got, want := asked(), []string{"HEAD " + page}; !slices.Equal(got, want) {
			t.Errorf("the site was asked %q, want %q", got, want)
		}
	}
}

// Dead links' "Check all links now" leaves them out too, and its row still has the tile's own address.
func TestRunScan_LeavesThePasswordAndKeyOut(t *testing.T) {
	host, asked := askedServer(t, 0, 503, "")
	address := "http://sam:secret@" + host + secretPage
	c, db, _ := newTestChecker(t, oneTileConfig("http://192.0.2.1"))
	mustExec(t, db, `UPDATE link_tiles SET url = ? WHERE item_id = 'on'`, address)
	plan, err := c.PlanScan()
	if err != nil || len(plan.Probe) != 1 {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	if got := plan.Probe[0].Entry.URL; got != address {
		t.Errorf("the row's address is %q, want the tile's own", got)
	}
	var out ScanOutcome
	c.RunScan(context.Background(), plan.Probe, 1, func(_ int, o ScanOutcome) { out = o })
	if got, want := asked(), []string{"HEAD " + cleanPage, "GET " + cleanPage}; !slices.Equal(got, want) {
		t.Errorf("the site was asked %q, want %q", got, want)
	}
	want := "Offline: the service says it's unavailable (503); check that the service is working. " + shownSecretLeftOut
	if out.Up || out.Reason != want {
		t.Errorf("reason\n got %q\nwant %q", out.Reason, want)
	}
}

// A regular pass leaves them out, and its result is still kept for the tile, whose own address is unchanged.
func TestCheckAllEntries_KeepsTheResultOfATileWithAKey(t *testing.T) {
	host, asked := askedServer(t, 0, 200, "")
	address := "http://sam:secret@" + host + secretPage
	c, db, _ := newTestChecker(t, oneTileConfig("http://192.0.2.1"))
	mustExec(t, db, `UPDATE link_tiles SET url = ? WHERE item_id = 'on'`, address)
	entries, err := c.entriesToCheck()
	if err != nil || len(entries) != 1 || entries[0].URL != address {
		t.Fatalf("entries %+v, %v, want the tile's own address", entries, err)
	}
	if !strings.Contains(ruleSignature(entries[0]), "apikey=abc123") {
		t.Errorf("a changed key wouldn't be checked again at once: %q", ruleSignature(entries[0]))
	}
	c.checkAllEntries()
	if got, want := asked(), []string{"HEAD " + cleanPage}; !slices.Equal(got, want) {
		t.Errorf("the site was asked %q, want %q", got, want)
	}
	if o, code := outcomeOf(t, db, "on"); o != store.OutcomeOK || code != 200 {
		t.Errorf("result kept: %s %d, want ok 200", o, code)
	}
	var stored string
	if err := db.QueryRow(`SELECT url FROM link_tiles WHERE item_id = 'on'`).Scan(&stored); err != nil || stored != address {
		t.Errorf("the tile's address is now %q, %v", stored, err)
	}
}

// The sentence for the signed-in admin, from real checks: only where the site answered, the answer isn't up and the
// address held a password or key.
func TestAdminWords_SayThePasswordOrKeyWasLeftOut(t *testing.T) {
	const sentence = "HOPS leaves a password or key in a tile's address out of its checks, so the site may have asked it to sign in."
	only200 := []configdoc.CodeRange{{Lo: 200, Hi: 200}}
	for _, tc := range []struct {
		name  string
		code  int
		rules configdoc.StatusRules
		admin string // without the sentence
		lead  string // Dead links' own first words
		said  bool
	}{
		{"up", 200, configdoc.StatusRules{}, "", "", false},
		{"asks for a sign-in 401", 401, configdoc.StatusRules{}, "asks for a sign-in (401)", "", false},
		{"asks for a sign-in 403", 403, configdoc.StatusRules{}, "asks for a sign-in (403)", "", false},
		{"page not found", 404, configdoc.StatusRules{}, "page not found (404); edit the tile and check its address", "Answering with an error: ", true},
		{"text missing", 200, configdoc.StatusRules{MustContain: "welcome"}, ShownMustContainMiss, "Offline: ", true},
		{"own up codes", 401, configdoc.StatusRules{UpCodes: only200},
			`it answered 401, which isn't in this tile's "Only these answer codes" list`, "Answering with an error: ", true},
	} {
		host, _ := askedServer(t, 0, tc.code, "hello")
		for _, address := range []string{"http://" + host + "/page?apikey=abc123", "http://sam:secret@" + host + "/", "http://" + host + "/page"} {
			e := Entry{ID: "k", URL: address, TimeoutSeconds: 2, Rules: tc.rules}
			f, tile := factOf(newBareChecker(t).checkEntry(e)), tileOf(e)
			admin, dead := tc.admin, ""
			if tc.said && !strings.HasSuffix(address, "/page") {
				admin += ". " + sentence
			}
			if tc.lead != "" {
				dead = tc.lead + admin
			}
			if got := f.AdminWords(tile); got != admin {
				t.Errorf("%s, %s: admin words\n got %q\nwant %q", tc.name, address, got, admin)
			}
			if got := f.DeadLinksWords(tile); got != dead {
				t.Errorf("%s, %s: Dead links words\n got %q\nwant %q", tc.name, address, got, dead)
			}
			if got := f.ViewerWords(tile); strings.Contains(got, "password") || strings.Contains(got, "key") {
				t.Errorf("%s, %s: a signed-out viewer is told %q", tc.name, address, got)
			}
		}
	}
}

// Every outcome there is: the sentence ends the admin's words only for the 5 where the tile's own site answered and the
// answer isn't up. Where nothing answered, or where the place the site sent HOPS on to failed (SentTo), the site can't
// have asked HOPS to sign in. Never for a signed-out viewer, and never for an SSH address (nothing is sent to it).
func TestAdminWords_SecretSentenceByOutcome(t *testing.T) {
	const withKey, plain = "http://192.168.1.20/admin?apikey=abc123", "http://192.168.1.20/admin"
	siteAnswered := map[string]bool{store.OutcomeCode: true, store.OutcomeTextMissing: true, store.OutcomeTooManyRedirects: true,
		store.OutcomeRedirectBlocked: true, store.OutcomeRedirectNotWeb: true}
	said := 0
	facts := []Fact{{Outcome: store.OutcomeRefused, SentTo: "http://192.168.1.21:81"}}
	for _, o := range store.StatusOutcomes {
		f := Fact{Outcome: o}
		if o == store.OutcomeCode {
			f.HTTPCode = 503
		}
		facts = append(facts, f)
	}
	for _, f := range facts {
		without := f.AdminWords(store.CheckedTile{URL: plain})
		want := without
		if siteAnswered[f.Outcome] {
			said++
			want += ". " + shownSecretLeftOut
		}
		if got := f.AdminWords(store.CheckedTile{URL: withKey}); got != want {
			t.Errorf("%+v: admin words\n got %q\nwant %q", f, got, want)
		}
		if got, want := f.ViewerWords(store.CheckedTile{URL: withKey}), f.ViewerWords(store.CheckedTile{URL: plain}); got != want {
			t.Errorf("%+v: a signed-out viewer is told %q with a key in the address, %q without", f, got, want)
		}
		if got := f.AdminWords(store.CheckedTile{URL: "ssh://sam:secret@192.168.1.20"}); got != without {
			t.Errorf("%+v: SSH words %q, want %q", f, got, without)
		}
	}
	if said != len(siteAnswered) {
		t.Errorf("%d of the %d outcomes with the sentence were looked at", said, len(siteAnswered))
	}
}

// A site that is switched off (nothing answers) can't have asked for a sign-in: the words are the same with a key in
// the address as without one.
func TestAdminWords_CantReachWithAKey(t *testing.T) {
	const want = "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, " +
		"and the port in the tile's address"
	down := closedAddress(t)
	for _, page := range []string{"/admin", "/admin?apikey=abc123"} {
		e := Entry{ID: "k", URL: down + page, TimeoutSeconds: 2}
		if got := factOf(newBareChecker(t).checkEntry(e)).DeadLinksWords(tileOf(e)); got != want {
			t.Errorf("%s: words\n got %q\nwant %q", page, got, want)
		}
	}
}
