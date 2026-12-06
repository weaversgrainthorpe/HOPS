package store

import (
	"strings"
	"testing"
)

// Review review-3.6c-list-r2.md N1 (brief, list fix round 3): the admin's notice when the "HOPS is updating" page
// couldn't read the saved port tells the truth in both cases. The page normally uses the port HOPS last listened on,
// which is then the port HOPS uses too: nothing was different for anyone, and the notice says so. When the two
// differ, it says which port the page answered on, the port HOPS answers on (by the setting's label), and what a
// browser on that port saw meanwhile. "Again" is when the page can show: a start with an upgrade or a restore.
func TestTheStartPageNoticeSaysWhatEachPortMeant(t *testing.T) {
	const start = `While HOPS was starting (` + MomentMark + `), it couldn't read the port saved in its settings, so its ` +
		`"HOPS is updating" page answered on port `
	const again = `; if you see this again after an upgrade or a restore, open Details to see why`
	for _, c := range []struct {
		name       string
		page, hops int
		want       string
	}{
		{"same port", 9000, 9000, start + `9000. That is the port HOPS answers on now, so nothing was different for ` +
			`anyone. Nothing to do` + again},
		{"another port", 8080, 9000, start + `8080 instead of 9000, the port HOPS answers on (Settings › Global ` +
			`settings › Server › Port HOPS answers on). Until HOPS was ready, a browser that opened HOPS on port 9000 ` +
			`found nothing there. Nothing to do now` + again},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := Shown(NewNotice{Kind: StartPagePortKind, Subject: StartPagePortSubject(c.page, c.hops), At: 1764568800000, Detail: "why"})
			if !n.Known || !n.Info {
				t.Fatalf("%+v", n)
			}
			if n.Words != c.want {
				t.Fatalf("got\n%s\nwant\n%s", n.Words, c.want)
			}
		})
	}
	// Ports it can't read (a notice an earlier build stored): said without a port, never a wrong one.
	n := Shown(NewNotice{Kind: StartPagePortKind, Subject: "9000", At: 1764568800000})
	if strings.Contains(n.Words, "9000") || !strings.Contains(n.Words, "Nothing to do") {
		t.Fatalf("%q", n.Words)
	}
}
