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

// CurrentSID is this process's own account (H1 compares it with the
// --account's SID before pairing).
func TestCurrentSIDIsThisAccount(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := osSys{}.CurrentSID()
	if err != nil || sid == "" {
		t.Fatalf("CurrentSID = %q, %v", sid, err)
	}
	a, err := osSys{}.LookupAccount(u.Username)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(sid, a.SID) || !strings.EqualFold(sid, u.Uid) {
		t.Errorf("CurrentSID %q, account %q, user.Current %q", sid, a.SID, u.Uid)
	}
}
