package discovery

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// refererSite is a site on this computer that keeps the Referer header of every request it gets, answering with h.
func refererSite(t *testing.T, h http.HandlerFunc) (port int, seen func() (asked int, referers []string)) {
	t.Helper()
	var mu sync.Mutex
	var asked int
	var referers []string
	port = loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked++
		if v, ok := r.Header["Referer"]; ok {
			referers = append(referers, r.URL.Path+": "+strings.Join(v, ", "))
		}
		mu.Unlock()
		h(w, r)
	}))
	return port, func() (int, []string) {
		mu.Lock()
		defer mu.Unlock()
		return asked, referers
	}
}

// Task 7.30: Name and Icon filled in from a tile's address that holds a key and sends HOPS on to another site: the other
// site gets no Referer header, so never the key, and the name is found as before.
func TestLookup_RedirectPassesNoRefererOn(t *testing.T) {
	second, seen := refererSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" { // a second hop, so that every hop is looked at
			http.Redirect(w, r, "/end?token=made-up-too", http.StatusFound)
			return
		}
		fmt.Fprint(w, "<title>Second site</title>")
	})
	first := loopSite(t, http.RedirectHandler(fmt.Sprintf("http://127.0.0.1:%d/hop", second), http.StatusFound))
	r := lookupOf(t, fmt.Sprintf("http://127.0.0.1:%d/api?apikey=made-up", first), LookupDeps{})
	if !r.Reached || r.Name != "Second site" {
		t.Errorf("lookup = %+v, want the second site's name", r)
	}
	asked, referers := seen()
	if asked < 2 {
		t.Fatalf("the second site was asked %d times, want both hops", asked)
	}
	if len(referers) != 0 {
		t.Errorf("the second site was told where HOPS came from: %q", referers)
	}
}

// Task 7.30, Sites from a file: a page's icon whose address holds a key and is sent on (same computer, another port) is
// asked for with no Referer header there; nor is a page that is sent on.
func TestFileCheckRedirectPassesNoRefererOn(t *testing.T) {
	second, seen := refererSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/icon.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngIcon)
			return
		}
		fmt.Fprint(w, `<html><head><title>Second site</title></head></html>`)
	})
	icon := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><head><title>First site</title><link rel="icon" href="/i.png?apikey=made-up"></head></html>`)
		case "/i.png":
			http.Redirect(w, r, fmt.Sprintf("http://127.0.0.1:%d/icon.png", second), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	page := loopSite(t, http.RedirectHandler(fmt.Sprintf("http://127.0.0.1:%d/login", second), http.StatusFound))
	for name, tc := range map[string]struct {
		a    FileAddress
		want string
	}{
		"its icon": {FileAddress{Scheme: "http", Host: "127.0.0.1", Port: icon}, "First site"},
		"its page": {FileAddress{Scheme: "http", Host: "127.0.0.1", Port: page, Path: "/api"}, "Second site"},
	} {
		t.Run(name, func(t *testing.T) {
			before, told := seen()
			_, _, _, rows := runFileCheckFor(t, []FileAddress{tc.a}, nil)
			if len(rows) != 1 || rows[0].Name != tc.want {
				t.Fatalf("rows = %+v, want 1 named %q", rows, tc.want)
			}
			asked, referers := seen()
			if asked == before {
				t.Fatal("the second site was never asked")
			}
			if len(referers) != len(told) {
				t.Errorf("the second site was told where HOPS came from: %q", referers[len(told):])
			}
		})
	}
}
