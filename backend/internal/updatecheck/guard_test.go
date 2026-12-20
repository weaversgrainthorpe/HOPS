package updatecheck

import (
	"context"
	"errors"
	"net/http"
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
