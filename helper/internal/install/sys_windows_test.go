//go:build windows

package install

import (
	"os/user"
	"strings"
	"testing"
)

// The account the task runs as is the account itself, not the computer
// (Windows' lookup answers name before domain; reading them the other way
// round made a task for "COMPUTER\COMPUTER", which Windows refused).
func TestLookupAccountNamesTheAccount(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{u.Username, shortName(u.Username)} {
		a, err := osSys{}.LookupAccount(name)
		if err != nil {
			t.Fatalf("LookupAccount(%q): %v", name, err)
		}
		if !strings.EqualFold(a.Name, u.Username) {
			t.Errorf("LookupAccount(%q).Name = %q, want %q", name, a.Name, u.Username)
		}
	}
}
