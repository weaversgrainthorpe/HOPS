package store

import (
	"context"
	"strings"
	"testing"
)

// 3.7b b16: the scan's page names the machines the scan ran out of time on (old step: its own field, today's
// words), and only those: a machine whose ports only stopped answering ran out of no time.
func TestTheLatestScanNamesTheMachinesItRanOutOfTimeOn(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.OutOfTimeWords != "" {
		t.Errorf("no slow machine, but %q", got.OutOfTimeWords)
	}
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.12", Stopped: "checks"}))
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.9", Stopped: "ports"}))
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.11", Ports: []int{9000}}))
	got, err = ReadScan(ctx, db)
	must(t, err)
	want := "HOPS ran out of time checking 192.168.1.9 and 192.168.1.12, so it may not have recognised every app on them."
	if got.OutOfTimeWords != want {
		t.Errorf("out of time = %q, want %q", got.OutOfTimeWords, want)
	}
	if w := wireOf(t, got)["outOfTimeWords"]; w != want {
		t.Errorf("sent as %v", w)
	}
}

// 3.7b b16: the latest scan carries the entry of every icon its results point at (the one found and the one chosen
// in Edit…), so the page draws one of yours from its address, as the detectors list does.
func TestTheLatestScanCarriesTheEntriesOfItsResultsIcons(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	p := newPictures(t)
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("lab"), Name: "Lab pic"})
	must(t, err)
	run := startNetwork(t, db)
	id := fillScan(t, db, run) // found icon mdi:home, Edit…'s mdi:server
	got, err := ReadScan(ctx, db)
	must(t, err)
	refs := map[string]PictureEntry{}
	for _, e := range got.Icons {
		refs[e.Ref] = e
	}
	if _, ok := refs["mdi:home"]; !ok || len(got.Icons) != 2 {
		t.Fatalf("icons = %+v", got.Icons)
	}
	if _, ok := refs["mdi:server"]; !ok {
		t.Fatalf("Edit…'s icon has no entry: %+v", got.Icons)
	}
	must(t, SetResultEdits(ctx, db, id, Edits{Icon: icon.Ref}))
	got, err = ReadScan(ctx, db)
	must(t, err)
	refs = map[string]PictureEntry{}
	for _, e := range got.Icons {
		refs[e.Ref] = e
	}
	if e := refs[icon.Ref]; e.Name != "Lab pic" || !strings.HasPrefix(e.Address, "/pictures/") {
		t.Errorf("your icon's entry = %+v (all %+v)", e, got.Icons)
	}
	if l, ok := wireOf(t, got)["icons"].([]any); !ok || len(l) != len(got.Icons) {
		t.Errorf("icons sent as %v", wireOf(t, got)["icons"])
	}
	// None: sent as [], never null.
	db2 := created(t)
	startNetwork(t, db2)
	empty, err := ReadScan(ctx, db2)
	must(t, err)
	if l, ok := wireOf(t, empty)["icons"].([]any); !ok || len(l) != 0 {
		t.Errorf("no icons sent as %v, not []", wireOf(t, empty)["icons"])
	}
}

// 3.7b b16: the line under a row's link is the server's (the page's own copy of these words is gone): exact words
// for the cases the page's tests checked, and the row switched back to its address says it was your choice.
func TestTheLineUnderARowsLinkSaysWhatYourDomainGave(t *testing.T) {
	dc := DomainCheck{Name: "proxmox.example.com", URL: "https://proxmox.example.com/", AddressURL: "https://192.0.2.3:8006/"}
	with := func(outcome string, f func(*DomainCheck)) DomainCheck {
		d := dc
		d.Outcome = outcome
		if f != nil {
			f(&d)
		}
		return d
	}
	for _, c := range []struct {
		dc      DomainCheck
		current string
		want    string
	}{
		{with("same", nil), "https://proxmox.example.com/", "proxmox.example.com: same app, using it"},
		{with("same", nil), "https://192.0.2.3:8006/", "proxmox.example.com: same app; using the address (your choice)"},
		{with("no-answer", nil), "", "proxmox.example.com: no answer, using the address"},
		{with("different", func(d *DomainCheck) { d.App = "Grafana" }), "", "proxmox.example.com: a different app (Grafana), using the address"},
		{with("redirect", func(d *DomainCheck) { d.Target = "auth.example.com" }), "", "proxmox.example.com: sends visitors to auth.example.com, which HOPS doesn't follow, using the address"},
		{with("used-by-port", func(d *DomainCheck) { d.Port = 8006 }), "", "proxmox.example.com: already the link of port 8006 on this machine, using the address"},
		{with("outside", nil), "", "proxmox.example.com: not on your home network, using the address"},
		{with("out-of-time", nil), "", "proxmox.example.com: not checked (time ran out), using the address"},
		{with("not-tried", nil), "", "not tried: HOPS can't tell which app this is, so it can't check proxmox.example.com"},
	} {
		if got := domainWords(c.dc, c.current); got != c.want {
			t.Errorf("%s at %q: %q, want %q", c.dc.Outcome, c.current, got, c.want)
		}
	}
}

// 3.7b b26: a result's built-in app icon (HOPS's own row, app:hops) carries the address HOPS serves it at, as the
// dashboards' read gives it (FillBuiltInAddresses), found or chosen in Edit…; without it the page called it missing.
func TestTheLatestScanGivesABuiltInAppIconItsAddress(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.20", Port: 8080, URL: "http://192.168.1.20:8080/",
		Detector: "core/hops", Confidence: "high", Category: "other", Name: "HOPS", Icon: "app:hops", HTTPCode: 200,
		NameSource: "title"})
	must(t, err)
	want, ok, err := BuiltInIcon("app:hops")
	must(t, err)
	if !ok || want.Address == "" {
		t.Fatalf("HOPS has no built-in app:hops to test with (%+v)", want)
	}
	entryOf := func(ref string) PictureEntry {
		t.Helper()
		got, err := ReadScan(ctx, db)
		must(t, err)
		for _, e := range got.Icons {
			if e.Ref == ref {
				return e
			}
		}
		t.Fatalf("%s has no entry: %+v", ref, got.Icons)
		return PictureEntry{}
	}
	if e := entryOf("app:hops"); e.Address != want.Address {
		t.Errorf("found app icon's entry = %+v, want address %q", e, want.Address)
	}
	other, ok, err := BuiltInIcon("app:plex")
	must(t, err)
	if !ok {
		t.Fatal("HOPS has no built-in app:plex to test with")
	}
	must(t, SetResultEdits(ctx, db, id, Edits{Icon: "app:plex"}))
	if e := entryOf("app:plex"); e.Address != other.Address {
		t.Errorf("Edit…'s app icon's entry = %+v, want address %q", e, other.Address)
	}
}
