package updatecheck

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// Task 5.A4b §1: the version check's own client (DefaultClient, the one main.go uses) dials through HOPS's outbound
// guard. Its address is fixed (LatestReleaseURL, never typed by anyone), but a redirect or a name that resolved to
// a refused address would still be refused before any connection. Nothing here leaves this computer.
func TestDefaultClientDialsThroughTheGuard(t *testing.T) {
	c := DefaultClient()
	for _, u := range []string{"https://169.254.169.254/", "https://[fd00:ec2::254]/", "https://0xa9fea9fe/"} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
		if _, err := c.Do(req); !errors.Is(err, netguard.ErrBlocked) {
			t.Errorf("%s: %v, want refused by the guard", u, err)
		}
	}
}

// Task 7.30: a redirect of the version check passes no Referer header on, as every request HOPS makes by itself.
func TestDefaultClientPassesNoRefererOn(t *testing.T) {
	var asked int
	var referers []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/moved", http.StatusFound)
			return
		}
		asked++
		referers = append(referers, r.Header["Referer"]...)
	}))
	defer srv.Close()
	c := DefaultClient()
	c.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	resp, err := c.Get(srv.URL + "/latest?key=made-up")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if asked != 1 || len(referers) != 0 {
		t.Errorf("after the redirect: asked %d times, Referer %q, want once and none", asked, referers)
	}
}
