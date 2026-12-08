package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review review-3.6c-list-r2.md N1 (brief, list fix round 3): the admin's notice when the "HOPS is updating" page
// couldn't read the saved port tells the truth in both cases. The page normally uses the address HOPS last listened
// on, which is then where HOPS listens too: nothing was different for anyone, and the notice says so. When the two
// differ, it says where the page answered, where HOPS answers (by the settings' labels), and what a browser saw
// meanwhile. "Again" is when the page can show: a start with an upgrade or a restore.
// Review 3.6c list r3, P7: the whole address is compared, not only the port. The page falls back to the address HOPS
// last listened on (port and Listen on) or HOPS's default (every network connection), while HOPS listens as its
// settings say; so after Listen on was changed, the two can share a port on different addresses. With --host, both
// use its host, and only the port can differ.
func TestTheStartPageNoticeSaysWhatEachAddressMeant(t *testing.T) {
	const start = `While HOPS was starting (` + MomentMark + `), it couldn't read the port saved in its settings, so its ` +
		`"HOPS is updating" page answered on port `
	// Review R24-10: a step the reader can take if it happens again, not only where its reason is.
	const again = `; if you see this again after an upgrade or a restore, please report it` + plainerr.ReportWithLogs
	all := func(p int) StartPageWhere { return StartPageWhere{Port: p, Listen: "all"} }
	local := func(p int) StartPageWhere { return StartPageWhere{Port: p, Listen: "local"} }
	host := func(p int) StartPageWhere { return StartPageWhere{Port: p, Listen: StartPageHostGiven} }
	sameWords := start + `9000. That is the port HOPS answers on now, so nothing was different for anyone. Nothing to do` + again
	portWords := start + `8080 instead of 9000, the port HOPS answers on (Settings › Global settings › Server › Port HOPS ` +
		`answers on). Until HOPS was ready, a browser that opened HOPS on port 9000 found nothing there. Nothing to do now` + again
	for _, c := range []struct {
		name       string
		page, hops StartPageWhere
		want       string
	}{
		{"same address", all(9000), all(9000), sameWords},
		{"same address, this computer only", local(9000), local(9000), sameWords},
		{"same port, --host", host(9000), host(9000), sameWords},
		{"another port", all(8080), all(9000), portWords},
		{"another port, --host", host(8080), host(9000), portWords},
		// Review 3.6c list r4, R4-3: the notice is read in a browser, often on another device, so "this computer" would
		// be the reader's own; it names the computer HOPS runs on, and says the port again rather than "on it".
		{"same port, the page for this computer only", local(9000), all(9000), start + `9000 only for the computer HOPS ` +
			`runs on, while HOPS answers on port 9000 for every device that can reach that computer (Settings › Global ` +
			`settings › Server › Listen on: "Every network connection"). Until HOPS was ready, a browser on any other device ` +
			`that opened HOPS found nothing there. Nothing to do now` + again},
		{"same port, the page for every device", all(9000), local(9000), start + `9000 for every device that can reach ` +
			`the computer HOPS runs on, while HOPS answers on port 9000 only for that computer (Settings › Global settings › ` +
			`Server › Listen on: "This computer only"). Until HOPS was ready, other devices could open that page, which says ` +
			`only that HOPS is updating. Nothing to do now` + again},
		{"another port and Listen on", all(8080), local(9000), start + `8080 for every device that can reach the ` +
			`computer HOPS runs on, instead of port 9000 only for that computer, where HOPS answers (Settings › Global ` +
			`settings › Server › Port HOPS answers on and Listen on). Until HOPS was ready, a browser that opened HOPS on ` +
			`port 9000 found nothing there. Nothing to do now` + again},
		{"another port and Listen on, the page for this computer only", local(8080), all(9000), start + `8080 only for ` +
			`the computer HOPS runs on, instead of port 9000 for every device that can reach that computer, where HOPS ` +
			`answers (Settings › Global settings › Server › Port HOPS answers on and Listen on). Until HOPS was ready, a ` +
			`browser that opened HOPS on port 9000 found nothing there. Nothing to do now` + again},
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
	// A subject that can't be read (only a damaged row could hold one; one producer writes it): said without an
	// address, never a wrong one. Review 3.6c list r4, R4-2: in plain words, the settings by their labels after
	// "under", and nothing about what "this notice" could keep.
	unreadable := `While HOPS was starting (` + MomentMark + `), it couldn't read the port saved in its settings, so its ` +
		`"HOPS is updating" page may have answered somewhere other than HOPS does now, until HOPS was ready. Where HOPS ` +
		`answers is set on Settings › Global settings › Server, under Port HOPS answers on and Listen on. Nothing to do` + again
	for _, subject := range []string{"", "9000", "8080 all 9000 elsewhere", "8080 host 9000 all"} {
		n := Shown(NewNotice{Kind: StartPagePortKind, Subject: subject, At: 1764568800000})
		if n.Words != unreadable {
			t.Fatalf("%q:\ngot\n%s\nwant\n%s", subject, n.Words, unreadable)
		}
	}
}
