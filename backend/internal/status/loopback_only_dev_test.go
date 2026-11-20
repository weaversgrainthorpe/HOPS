//go:build dev

package status

import (
	"context"
	"testing"
)

// The test server's switch: a public name is refused before any lookup; localhost still works.
func TestOnlyLoopback_RefusesPublicNames(t *testing.T) {
	old := devLookup
	t.Cleanup(func() { devLookup = old })
	OnlyLoopback()
	if _, err := devLookup(context.Background(), "www.wikipedia.org"); err == nil {
		t.Fatal("a public name was resolved")
	}
	a, err := devLookup(context.Background(), "localhost")
	if err != nil || len(a) != 1 || !a[0].IsLoopback() {
		t.Fatalf("localhost = %v, %v", a, err)
	}
	c := &Checker{lookup: devLookup}
	if c.dialer(0).Lookup == nil {
		t.Fatal("the dialer does not use the switch")
	}
}
