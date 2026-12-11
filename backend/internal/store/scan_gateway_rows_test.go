package store

import (
	"context"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7b step b4: the read labels the gateway's rows (a result's and a left-out row's gatewayNote) only when
// the scan checked the gateway (not-checked, checked, stopped, out-of-time). A skipped (not-home) or not-found
// (never-scans) gateway carries its address only so its words can name it: its rows are never labelled. An
// excluded one isn't checked either. Made-up addresses only.
func TestAGatewayRowIsLabelledOnlyWhenTheScanCheckedTheGateway(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	const gw, other = "192.168.1.1", "192.168.1.20"
	notIn := false
	for _, c := range []struct {
		g    Gateway
		note string
	}{
		{Gateway{State: discovery.GatewayChecked, Kind: discovery.GatewayRouter, InRange: &notIn}, "Your router (this computer's gateway)"},
		{Gateway{State: discovery.GatewayChecked, Kind: discovery.GatewayDockerHost, InRange: &notIn}, "This computer (Docker host)"},
		{Gateway{State: discovery.GatewayNotChecked, Kind: discovery.GatewayRouter, InRange: &notIn}, "Your router (this computer's gateway)"},
		{Gateway{State: discovery.GatewayStopped, Kind: discovery.GatewayRouter, InRange: &notIn}, "Your router (this computer's gateway)"},
		{Gateway{State: discovery.GatewayOutOfTime, Kind: discovery.GatewayRouter, InRange: &notIn}, "Your router (this computer's gateway)"},
		{Gateway{State: discovery.GatewayExcluded, Kind: discovery.GatewayRouter}, ""},
		{Gateway{State: discovery.GatewaySkipped, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayNotHome}, ""},
		{Gateway{State: discovery.GatewayNotFound, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayNeverScans}, ""},
	} {
		run := startNetwork(t, db)
		for _, host := range []string{gw, other} {
			_, err := AddResult(ctx, db, run, NewResult{Host: host, Port: 80, URL: "http://" + host + "/",
				Detector: "core/plex", Confidence: "high", Name: "Thing"})
			must(t, err)
			must(t, AddLeftOut(ctx, db, run, LeftOut{Host: host, Port: 8080, Path: "/", Reason: "status", HTTPCode: 405}))
		}
		c.g.Address = gw
		must(t, SetGateway(ctx, db, run, c.g))
		got, err := ReadScan(ctx, db)
		must(t, err)
		if len(got.Results) != 2 || len(got.LeftOut) != 2 {
			t.Fatalf("%s: read %d results and %d left out, want 2 and 2", c.g.State, len(got.Results), len(got.LeftOut))
		}
		for _, r := range got.Results {
			want := ""
			if r.Host == gw {
				want = c.note
			}
			if r.GatewayNote != want {
				t.Errorf("%s (%s): result on %s labelled %q, want %q", c.g.State, c.g.Kind, r.Host, r.GatewayNote, want)
			}
		}
		for _, l := range got.LeftOut {
			want := ""
			if l.Host == gw {
				want = c.note
			}
			if l.GatewayNote != want {
				t.Errorf("%s (%s): left-out row on %s labelled %q, want %q", c.g.State, c.g.Kind, l.Host, l.GatewayNote, want)
			}
		}
	}
}

// Old step 1's test, on the tables: "Added" is worked out from the tiles, so a tiles table that can't be read
// fails the whole read (the page's can't-load answer), never every row shown as not added.
func TestAnUnreadableTilesTableFailsTheReadNeverNotAdded(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	_, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Plex"})
	must(t, err)
	mustExec(t, db, `PRAGMA foreign_keys = OFF; ALTER TABLE link_tiles RENAME TO link_tiles_gone`)
	got, err := ReadScan(ctx, db)
	if err == nil {
		t.Fatalf("read with the tiles unreadable: %d results, the first Added=%v; want the read to fail",
			len(got.Results), len(got.Results) > 0 && got.Results[0].Added)
	}
	if got != nil {
		t.Fatalf("a failed read also answered a scan: %+v", got)
	}
}

// The warnings the tables couldn't take are worded as the scan's own are (a check's noun for a file check).
func TestUnsavedWarningsAreWordedAsTheScansOwn(t *testing.T) {
	s := &LatestScan{}
	got := s.TakeUnsaved([]Warning{{Kind: scanfacts.WarnProgressNotSaved}, {Kind: "from-a-newer-hops"}})
	if len(got) != 2 || got[0].Words == "" || !got[0].Known || got[1].Known || got[1].Words == "" {
		t.Fatalf("worded: %+v", got)
	}
	file := (&LatestScan{File: &ScanFile{}}).TakeUnsaved([]Warning{{Kind: scanfacts.WarnProgressNotSaved}})
	if file[0].Words == got[0].Words {
		t.Errorf("a file check's warning is worded as a scan's: %q", file[0].Words)
	}
	if none := s.TakeUnsaved(nil); none != nil {
		t.Errorf("no warnings worded as %+v, want none", none)
	}
}
