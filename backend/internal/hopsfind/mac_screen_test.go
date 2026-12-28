//go:build !windows

package hopsfind_test

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// A file in launchd's folders that has no Label starts nothing, so it is no HOPS that could have been missed: `hops install` says nothing of
// it, and goes on with --yes. One that can't be read is still said, and asked about.
func TestMac_FirstScreenWithoutLabels(t *testing.T) {
	for _, unreadable := range []bool{false, true} {
		l := selfinstall.Layout{On: selfinstall.Mac}
		f := selfinstall.Facts{Layout: l, Self: "3.2.0", HasTerminal: true, Found: hopsfind.MacWithoutLabels(t, unreadable),
			HasDatabase: map[string]bool{l.Data(): false}, Free: map[string]int64{l.ProgramDir(): 1 << 40, l.Data(): 1 << 40}}
		p := selfinstall.Decide(f, selfinstall.Options{Yes: true})
		if p.Action != selfinstall.FreshInstall {
			t.Fatalf("%s: %s%s", p.Action, p.Screen, p.Refusal)
		}
		if said := strings.Contains(p.Screen, "Couldn't look everywhere") && strings.Contains(p.Screen, "com.example.updater.plist"); said != unreadable {
			t.Errorf("1 can't be read: %v, and the first screen is:\n%s", unreadable, p.Screen)
		}
		if asks := p.Question != ""; asks != unreadable {
			t.Errorf("1 can't be read: %v, and with --yes it asks %q", unreadable, p.Question)
		}
	}
}
