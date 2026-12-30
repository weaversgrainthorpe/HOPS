package discovery

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Task 9.12, A12-3: a name that leads only to HOPS's own computer (Debian's installer writes "127.0.1.1 server.lan" in
// that computer's own list of names) isn't opened, and is said as that, whatever its ending: one cause, one group, one
// sentence, with what to do. It was said to lead outside the home network, or to a kind of address HOPS never connects to.
func TestFileCheckNameThatLeadsToHOPSOwnComputer(t *testing.T) {
	withHOPSRuleForThisComputer(t)
	var hits atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "<title>Something on this computer</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"server.lan": {"127.0.1.1"}, "server.example.com": {"127.0.1.1", "::1"},
		"mixed.example.com": {"127.0.1.1", "169.254.169.254"}})
	home := FileAddress{Scheme: "http", Host: "server.lan", Port: port}
	other := FileAddress{Scheme: "http", Host: "server.example.com", Port: port}
	mixed := FileAddress{Scheme: "http", Host: "mixed.example.com", Port: port}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{home, other, mixed}, nil)
	if len(rows) != 0 || hits.Load() != 0 {
		t.Fatalf("%d rows, %d requests to this computer: want none", len(rows), hits.Load())
	}
	for _, a := range []FileAddress{home, other} {
		if why, ok := reasonIn(t, o, FileGroupNotChecked, FileAddressText(a)); !ok || why.Reason != scanfacts.FileThisComputer {
			t.Errorf("%s: %+v (listed %v), want its name said to lead to HOPS's own computer", FileAddressText(a), why, ok)
		}
	}
	// Not only this computer's addresses: said as before.
	if why, ok := reasonIn(t, o, FileGroupLookup, FileAddressText(mixed)); !ok || why.Reason != scanfacts.FileNameBlocked {
		t.Errorf("a name that leads elsewhere too: %+v (listed %v)", why, ok)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// An address written as this computer and a name that leads to it are in one group, each with its own true sentence.
func TestThisComputerWordsSayWhichItIs(t *testing.T) {
	for address, want := range map[string]string{
		"http://127.0.0.1:8080": ThisComputerText, "127.0.0.1:8080/app": ThisComputerText, "http://[::1]:8080": ThisComputerText,
		"localhost:3000": ThisComputerText, "https://app.localhost": ThisComputerText, "http://host.docker.internal:9000": ThisComputerText,
		"http://server.lan:9000": NameLeadsHereText, "server.example.com": NameLeadsHereText, "https://server.example.com/app": NameLeadsHereText,
	} {
		if got := ThisComputerWords(address); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}
