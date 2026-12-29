package discovery

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Task 8.51: the Name and Icon fill-in and Sites from a file leave a password or key typed into an address out of the
// addresses they ask for (configdoc.StripURLSecrets, the one rule).

// askedSite is a site on this computer that answers with h and keeps what it was asked: each request line's address
// (lines), and every request whole, headers included (all).
func askedSite(t *testing.T, h http.HandlerFunc) (host string, lines func() []string, all func() string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	var whole strings.Builder
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := httputil.DumpRequest(r, false)
		if err != nil {
			t.Error(err)
		}
		mu.Lock()
		asked = append(asked, r.RequestURI)
		whole.Write(b)
		mu.Unlock()
		h(w, r)
	}))
	return fmt.Sprintf("127.0.0.1:%d", port), func() []string {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(asked)
		}, func() string {
			mu.Lock()
			defer mu.Unlock()
			return whole.String()
		}
}

// noSecretIn fails when a request had the test's password or key in it anywhere, or signed in.
func noSecretIn(t *testing.T, all string) {
	t.Helper()
	for _, bad := range []string{"abc123", "secret", "sam", "Authorization"} {
		if strings.Contains(all, bad) {
			t.Errorf("the site was sent %q:\n%s", bad, all)
		}
	}
}

func TestLookup_LeavesThePasswordAndKeyOut(t *testing.T) {
	host, lines, all := askedSite(t, page(200, "<title>My NAS</title>"))
	r := lookupOf(t, "http://sam:secret@"+host+"/page?apikey=abc123&page=2", LookupDeps{})
	if !r.Reached || r.Name != "My NAS" || r.NameSource != NameFromTitle {
		t.Errorf("lookup = %+v, want the page's name", r)
	}
	if got, want := lines(), []string{"/page?page=2", "/favicon.ico"}; !slices.Equal(got, want) {
		t.Errorf("the site was asked %q, want %q", got, want)
	}
	noSecretIn(t, all())
}

// Add to HOPS's bookmark also sends the icon the page declares: a key in its address is left out the same way.
func TestLookup_LeavesTheKeyOutOfTheBookmarksIcon(t *testing.T) {
	host, lines, all := askedSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logo.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngIcon)
			return
		}
		fmt.Fprint(w, "<title>My NAS</title>")
	})
	icon, err := ParseLookupURL("http://sam:secret@" + host + "/logo.png?v=3&token=abc123")
	if err != nil {
		t.Fatal(err)
	}
	r := lookupOf(t, "http://"+host+"/", LookupDeps{PageIcon: icon})
	if r.IconSource != IconFromPage || r.IconURL == "" {
		t.Errorf("lookup = %+v, want the page's icon", r)
	}
	if got, want := lines(), []string{"/", "/favicon.ico", "/logo.png?v=3"}; !slices.Equal(got, want) {
		t.Errorf("the site was asked %q, want %q", got, want)
	}
	noSecretIn(t, all())
}

// An address with no password or key is asked for exactly as typed; so is a key inside the path, or one whose name
// the rule doesn't know (the one rule's known limits).
func TestLookup_AsksAsTypedWithNoSecret(t *testing.T) {
	for _, typed := range []string{"/", "/page?a=1&b=2", "/a%20b/?q=x+y&&empty=&z=%2F", "/api/webhook/abc123", "/page?", "/page?myown=abc123"} {
		host, lines, _ := askedSite(t, page(200, "<title>My NAS</title>"))
		lookupOf(t, "http://"+host+typed+"#section", LookupDeps{})
		if got := lines(); len(got) == 0 || got[0] != typed {
			t.Errorf("the site was asked %q, want %q first", got, typed)
		}
	}
}

// A redirect is the site's own address: it is followed as the site wrote it, a token-like part of it included.
func TestLookup_FollowsTheSitesOwnRedirectAsWritten(t *testing.T) {
	host, lines, all := askedSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" {
			http.Redirect(w, r, "/login?token=sites-own", http.StatusFound)
			return
		}
		fmt.Fprint(w, "<title>My NAS</title>")
	})
	r := lookupOf(t, "http://sam:secret@"+host+"/page?apikey=abc123&page=2", LookupDeps{})
	if !r.Reached || r.Name != "My NAS" {
		t.Errorf("lookup = %+v, want the name of the page it was sent on to", r)
	}
	if got := lines(); len(got) < 2 || got[0] != "/page?page=2" || got[1] != "/login?token=sites-own" {
		t.Errorf("the site was asked %q", got)
	}
	noSecretIn(t, all())
}

// A site that wants its key answers with its sign-in page: that title gives no name, so the name comes from the
// address, as for any sign-in page.
func TestLookup_ASiteThatWantsItsKeyIsNamedByItsAddress(t *testing.T) {
	host, _, _ := askedSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "abc123" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, "<title>Sign in</title>")
			return
		}
		fmt.Fprint(w, "<title>Behind the key</title>")
	})
	keyed := lookupOf(t, "http://"+host+"/page?apikey=abc123", LookupDeps{})
	plain := lookupOf(t, "http://"+host+"/page", LookupDeps{})
	if !keyed.Reached || keyed.Name == "" || keyed.NameSource == NameFromTitle || keyed.Name != plain.Name ||
		keyed.NameSource != plain.NameSource || keyed.Error != "" {
		t.Errorf("with a key %+v, without one %+v: want both named by the address", keyed, plain)
	}
}

// Sites from a file keeps only an address's scheme, host, port and path, so it asks for no password, key or other
// part after the "?", and its row's address holds none either.
func TestFileCheckLeavesThePasswordAndKeyOut(t *testing.T) {
	host, lines, all := askedSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" {
			http.Redirect(w, r, "/login?token=sites-own", http.StatusFound)
			return
		}
		fmt.Fprint(w, "<title>My NAS</title>")
	})
	ex := ExtractAddresses("http://sam:secret@" + host + "/page?apikey=abc123&page=2")
	if len(ex.Addresses) != 1 {
		t.Fatalf("addresses read from the file: %+v, want 1", ex.Addresses)
	}
	_, _, _, rows := runFileCheckFor(t, ex.Addresses, nil)
	if len(rows) != 1 || rows[0].Name != "My NAS" || rows[0].URL != "http://"+host+"/page" {
		t.Errorf("rows = %+v, want 1 named by its page, its address without the password and key", rows)
	}
	if got := lines(); len(got) < 2 || got[0] != "/page" || got[1] != "/login?token=sites-own" {
		t.Errorf("the site was asked %q", got)
	}
	noSecretIn(t, all())
}
