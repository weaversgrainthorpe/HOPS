package discovery

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Task 5.A5b item 8 (pen test C6): Look up, From address and the file check say a redirect they stopped at in plain
// words, the status check's own (tenet 12), never "non-http(s)" or "more than 3 redirects".
func TestRedirectRefusalsArePlainWords(t *testing.T) {
	req := func(raw string) *http.Request {
		r, err := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := req("http://192.168.1.10/")
	many := make([]*http.Request, 0, LookupMaxRedirects+1)
	for i := 0; i <= LookupMaxRedirects; i++ {
		many = append(many, first)
	}
	for _, c := range []struct {
		what   string
		client *http.Client
		next   *http.Request
		via    []*http.Request
		want   string
	}{
		{"Look up, sent to a file address", lookupClientDial(nil), req("file:///etc/passwd"), []*http.Request{first},
			"it sent HOPS on to an address that isn't a web address, which HOPS can't check"},
		{"Look up, sent on too many times", lookupClientDial(nil), req("http://192.168.1.10/again"), many,
			"it kept sending HOPS on to another page, too many times"},
		{"the file check, sent to a file address", fileFollowClient(nil, nil), req("gopher://192.168.1.10/"), []*http.Request{first},
			"it sent HOPS on to an address that isn't a web address, which HOPS can't check"},
		{"the file check, sent on too many times", fileFollowClient(nil, nil), req("http://192.168.1.10/again"), []*http.Request{first, first},
			"it kept sending HOPS on to another page, too many times"},
		{"the file check, sent to another computer", fileFollowClient(nil, nil), req("http://192.168.1.11/"), []*http.Request{first},
			"it sent HOPS on to another computer, which HOPS doesn't follow when it reads a page's icon"},
	} {
		err := c.client.CheckRedirect(c.next, c.via)
		if err == nil {
			t.Errorf("%s: followed", c.what)
			continue
		}
		got := lookupErrorText(err)
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
		for _, jargon := range []string{"non-http", "redirect", "http(s)"} {
			if strings.Contains(got, jargon) {
				t.Errorf("%s: %q says %q", c.what, got, jargon)
			}
		}
	}
}
