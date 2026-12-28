package store

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Every scan the engine starts (discovery.NewScanOf) is one the tables take, through the engine's Sink: each
// intensity, with and without Your domain, and a file check with its counts or with its plan lost.
func TestTheTablesTakeEveryScanTheEngineStarts(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	sink := ScanSink{DB: db}
	upload := discovery.FileUploadNotes{Found: 3, NotRead: 1, CaddyUnread: true, ProxySites: 2}
	cases := []struct {
		scan discovery.ScanParams
		plan *discovery.FilePlan
	}{
		{discovery.ScanParams{Ranges: "192.168.1.0/24", Intensity: discovery.IntensityPassive}, nil},
		{discovery.ScanParams{Ranges: "192.168.1.10-20", Intensity: discovery.IntensityLight, Domain: "example.lan"}, nil},
		{discovery.ScanParams{Ranges: "192.168.1.5", Intensity: discovery.IntensityFull}, nil},
		{discovery.ScanParams{Intensity: discovery.IntensityFile}, &discovery.FilePlan{Upload: upload}},
		{discovery.ScanParams{Intensity: discovery.IntensityFile}, nil},
	}
	for i, c := range cases {
		run, err := sink.Start(ctx, discovery.NewScanOf(c.scan, c.plan, 100+int64(i)))
		if err != nil {
			t.Fatalf("case %d: %v (%s)", i, err, detailOf(err))
		}
		must(t, sink.Progress(ctx, run, 1, 1))
		if _, err := sink.Finish(ctx, run, ScanEnd{State: discovery.StateComplete, At: 200}); err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		got, err := ReadScan(ctx, db)
		must(t, err)
		if got.State != discovery.StateComplete || got.StartedAt != 100+int64(i) {
			t.Fatalf("case %d: %+v", i, got)
		}
		if c.scan.Intensity == discovery.IntensityFile {
			want := discovery.FileUploadNotes{}
			if c.plan != nil {
				want = upload
			}
			if got.Source != "file" || got.File == nil || got.File.FileFacts != want {
				t.Fatalf("case %d: file check read back as %+v %+v", i, got.Source, got.File)
			}
		} else if got.Source != "network" || got.Ranges != c.scan.Ranges || got.Intensity != c.scan.Intensity ||
			got.DomainTried != c.scan.Domain {
			t.Fatalf("case %d: network scan read back as %+v", i, got)
		}
	}
}

// Every warning kind the engine can write has its words here, and every word is for a kind it can write: a
// kind added on one side only is caught here, not by a scan that can't save its warning.
func TestEveryWarningKindTheEngineWritesIsWorded(t *testing.T) {
	for _, k := range scanfacts.WarningKinds {
		if _, ok := warningKinds[k]; !ok {
			t.Errorf("warning kind %q has no words", k)
		}
	}
	if len(warningKinds) != len(scanfacts.WarningKinds) {
		t.Errorf("%d worded kinds, %d kinds the engine writes", len(warningKinds), len(scanfacts.WarningKinds))
	}
}

// Task 7.30: a warning is only for what can change a scan's results. The computer's own list of the devices it talked to
// (its ARP table) added nothing to any scan, so there is no warning about it, to write or to show.
func TestNoWarningAboutTheListOfDevicesThisComputerTalkedTo(t *testing.T) {
	for k, words := range warningKinds {
		if said := words(Warning{Kind: k, Subject: "x", Count: 1, Total: 2}, warningContext{noun: "scan"}); strings.HasPrefix(k, "arp-") ||
			strings.Contains(said, "talked to") {
			t.Errorf("warning kind %q: %s", k, said)
		}
	}
}

// Every gateway record and slow machine the engine writes (discovery's planGateway and noteSlowHost) is one the
// tables take and read back, a problem with its own words naming the address where it needs one.
func TestTheTablesTakeEveryGatewayAndSlowMachineTheEngineWrites(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	sink := ScanSink{DB: db}
	yesIn, notIn := true, false
	gateways := []Gateway{
		{State: discovery.GatewaySkipped, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayLoopback},
		{State: discovery.GatewaySkipped, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayListenOnly},
		{State: discovery.GatewaySkipped, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayNotHome, Address: "203.0.113.1"},
		{State: discovery.GatewayNotFound, Kind: discovery.GatewayDockerHost, Problem: scanfacts.GatewayNoRoute},
		{State: discovery.GatewayNotFound, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayUnreadable},
		{State: discovery.GatewayNotFound, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayUnsupported},
		{State: discovery.GatewayNotFound, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayTestBuildOff},
		{State: discovery.GatewayNotFound, Kind: discovery.GatewayRouter, Problem: scanfacts.GatewayNeverScans, Address: "169.254.1.1"},
		{State: discovery.GatewayExcluded, Kind: discovery.GatewayRouter, Address: "192.168.1.1"},
		{State: discovery.GatewayNotChecked, Kind: discovery.GatewayRouter, Address: "192.168.1.1", InRange: &notIn},
		{State: discovery.GatewayChecked, Kind: discovery.GatewayRouter, Address: "192.168.1.1", InRange: &yesIn,
			Name: "router.example.lan", Ports: []int{443, 80}},
		{State: discovery.GatewayStopped, Kind: discovery.GatewayRouter, Address: "192.168.1.1", InRange: &notIn, Ports: []int{80}},
		{State: discovery.GatewayOutOfTime, Kind: discovery.GatewayRouter, Address: "192.168.1.1", InRange: &notIn},
	}
	problems := map[string]bool{}
	for i, g := range gateways {
		run, err := sink.Start(ctx, discovery.NewScanOf(discovery.ScanParams{Ranges: "192.168.1.0/24",
			Intensity: discovery.IntensityLight}, nil, 100+int64(i)))
		must(t, err)
		if err := sink.SetGateway(ctx, run, g); err != nil {
			t.Fatalf("%+v: %v (%s)", g, err, detailOf(err))
		}
		got, err := ReadScan(ctx, db)
		must(t, err)
		w := got.Gateway.ProblemWords
		got.Gateway.ProblemWords = ""
		want := g
		if want.Ports == nil {
			want.Ports = []int{} // the read sends a list as [] when it is empty (the wire, 3.7b)
		}
		if !reflect.DeepEqual(*got.Gateway, want) {
			t.Errorf("read back %+v, wrote %+v", *got.Gateway, g)
		}
		if g.Problem != "" {
			problems[g.Problem] = true
			if strings.Contains(w, "doesn't recognise") || g.Address != "" && !strings.Contains(w, g.Address) {
				t.Errorf("%s: words %q", g.Problem, w)
			}
		}
	}
	for _, p := range scanfacts.GatewayProblems {
		if !problems[p] {
			t.Errorf("gateway problem %q isn't one this test writes", p)
		}
	}

	run, err := sink.Start(ctx, discovery.NewScanOf(discovery.ScanParams{Ranges: "192.168.1.0/24",
		Intensity: discovery.IntensityLight}, nil, 200))
	must(t, err)
	slow := []SlowHost{
		{Host: "192.168.1.13", HostName: "qnap.lan", Stopped: scanfacts.SlowStoppedChecks, Ports: []int{8080}},
		{Host: "192.168.1.9", Stopped: scanfacts.SlowStoppedPorts},
		{Host: "192.168.1.8", Ports: []int{80}},
	}
	for _, h := range slow {
		if err := sink.SetSlowHost(ctx, run, h); err != nil {
			t.Fatalf("%+v: %v (%s)", h, err, detailOf(err))
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if len(got.SlowHosts) != len(slow) {
		t.Fatalf("slow machines read back: %+v", got.SlowHosts)
	}
	for _, h := range got.SlowHosts {
		if !slices.ContainsFunc(slow, func(w SlowHost) bool {
			return w.Host == h.Host && w.HostName == h.HostName && w.Stopped == h.Stopped && slices.Equal(w.Ports, h.Ports)
		}) {
			t.Errorf("slow machine read back as %+v", h)
		}
	}
}

// A scan reads the detectors through its sink: each with the rule lists the engine compiles, named as results
// name it (yours:<id>, or the built-in key it changes).
func TestAScanReadsTheDetectorsThroughItsSink(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mine := Detector{Name: "Mine", Confidence: discovery.ConfidenceHigh, Enabled: true, Ports: []int{9000},
		Rules: map[string][]string{scanfacts.RuleTitleContains: {"Mine"}, scanfacts.RuleBodyPattern: {"mi-?ne"}}}
	id, err := SaveDetector(ctx, db, mine, 10)
	must(t, err)
	got, err := ScanSink{DB: db}.Detectors(ctx)
	must(t, err)
	if len(got) != 1 || got[0].Ref() != YoursDetectorRef(id) || !reflect.DeepEqual(got[0].Rules, mine.Rules) ||
		!reflect.DeepEqual(got[0].Ports, mine.Ports) || !got[0].Enabled {
		t.Fatalf("read %+v", got)
	}
}

// Every result the engine writes is one the tables take and read back: a detector's hit with its icon pointer,
// the page icon's address and the page's status, server and name source; a device that only announced itself
// (no port); and every domain check it writes, each worded (no reason the words don't know), including revise's
// shared and shared-after-added marks with the values the first check had cleared.
func TestTheTablesTakeEveryResultTheEngineWrites(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	sink := ScanSink{DB: db}
	run, err := sink.Start(ctx, discovery.NewScanOf(discovery.ScanParams{Ranges: "192.168.1.0/24",
		Intensity: discovery.IntensityLight, Domain: "example.lan"}, nil, 100))
	must(t, err)
	addr := "https://192.168.1.20:8443/"
	hit := NewResult{Host: "192.168.1.20", HostName: "media.lan", Port: 8443, URL: addr, Detector: "core/plex",
		Confidence: discovery.ConfidenceHigh, Category: discovery.CategoryMedia, Name: "Plex", Description: "Media server",
		Icon: "app:plex", PageIconURL: "https://192.168.1.20:8443/favicon.ico", HTTPCode: 200, Server: "nginx",
		Domain: &DomainCheck{Outcome: discovery.DomainSame, URL: "https://media.example.lan/", AddressURL: addr}}
	page := NewResult{Host: "192.168.1.21", Port: 8080, URL: "http://192.168.1.21:8080", Detector: "core/http-fallback",
		Confidence: discovery.ConfidenceMedium, Category: discovery.CategoryOther, Name: "Photos", NameSource: discovery.NameFromTitle,
		HTTPCode: 401, Server: "Caddy"}
	passive := NewResult{Host: "192.168.1.22", URL: "http://192.168.1.22", Detector: "passive/ssdp",
		Confidence: discovery.ConfidenceMedium, Category: discovery.CategoryNetwork, Name: "Router", Icon: "mdi:lan-pending"}
	var ids []int64
	for _, r := range []NewResult{hit, page, passive} {
		id, err := sink.AddResult(ctx, run, r)
		if err != nil {
			t.Fatalf("%s: %v (%s)", r.URL, err, detailOf(err))
		}
		ids = append(ids, id)
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if len(got.Results) != 3 {
		t.Fatalf("results read back: %+v", got.Results)
	}
	byID := map[int64]ShownResult{}
	for _, r := range got.Results {
		byID[r.ID] = r
	}
	h := byID[ids[0]]
	if h.Icon != "app:plex" || h.PageIconURL != hit.PageIconURL || h.HTTPCode != 200 || h.Server != "nginx" ||
		h.URL != addr || h.Domain == nil || h.Domain.Outcome != discovery.DomainSame || h.Domain.Name != "media.example.lan" {
		t.Errorf("detector's hit read back as %+v (domain %+v)", h, h.Domain)
	}
	if p := byID[ids[1]]; p.NameSource != discovery.NameFromTitle || p.HTTPCode != 401 || p.Server != "Caddy" || p.Icon != "" {
		t.Errorf("web page read back as %+v", p)
	}
	if p := byID[ids[2]]; p.Port != 0 || p.Icon != "mdi:lan-pending" || p.HTTPCode != 0 {
		t.Errorf("passive answer read back as %+v", p)
	}

	// Every reason a name gave no answer, and the values the other outcomes carry (or leave to the words).
	checks := []DomainCheck{
		{Outcome: discovery.DomainDifferent}, // what answered isn't recognised
		{Outcome: discovery.DomainDifferent, App: "Grafana"},
		{Outcome: discovery.DomainRedirect}, // to a page it doesn't name
		{Outcome: discovery.DomainRedirect, Target: "auth.example.lan"},
		{Outcome: discovery.DomainUsedByPort, Port: 32400},
		{Outcome: discovery.DomainNotTried},
		{Outcome: discovery.DomainShared},
		{Outcome: discovery.DomainSharedLate},
	}
	for _, why := range scanfacts.DomainWhys {
		checks = append(checks, DomainCheck{Outcome: discovery.DomainNoAnswer, Why: why})
	}
	for _, dc := range checks {
		dc.URL, dc.AddressURL = "https://media.example.lan/", addr
		if _, _, err := sink.SetResultDomain(ctx, run, ids[0], "", dc); err != nil {
			t.Fatalf("%+v: %v (%s)", dc, err, detailOf(err))
		}
		got, err := ReadScan(ctx, db)
		must(t, err)
		for _, r := range got.Results {
			if r.ID != ids[0] {
				continue
			}
			if r.Domain == nil || r.Domain.Outcome != dc.Outcome || r.Domain.Why != dc.Why ||
				strings.Contains(r.Domain.Words, "recognise") && dc.Outcome != discovery.DomainDifferent ||
				!strings.HasPrefix(r.Domain.Words, "media.example.lan") && dc.Outcome != discovery.DomainNotTried {
				t.Errorf("%+v read back as %+v", dc, r.Domain)
			}
		}
	}
	// revise: back to its address, said as shared; a link a tile has is kept.
	changed, _, err := sink.SetResultDomain(ctx, run, ids[0], addr, DomainCheck{Outcome: discovery.DomainShared,
		URL: "https://media.example.lan/", AddressURL: addr})
	if err != nil || !changed {
		t.Fatalf("revise: changed %v, %v", changed, err)
	}
}

// A domain check that met an error page nothing named keeps the page's code in the tables, and its words name it
// as before the tables (owner, 2026-12-11): written with the result, and by revise; a code anywhere else is refused.
func TestADomainCheckThatMetAnErrorPageSaysItsCode(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	sink := ScanSink{DB: db}
	run, err := sink.Start(ctx, discovery.NewScanOf(discovery.ScanParams{Ranges: "192.168.1.0/24",
		Intensity: discovery.IntensityLight, Domain: "example.lan"}, nil, 100))
	must(t, err)
	addr := "https://192.168.1.20:8443/"
	r := NewResult{Host: "192.168.1.20", HostName: "media.lan", Port: 8443, URL: addr, Detector: "core/plex",
		Confidence: discovery.ConfidenceHigh, Category: discovery.CategoryMedia, Name: "Plex", Icon: "app:plex",
		Domain: &DomainCheck{Outcome: discovery.DomainDifferent, URL: "https://media.example.lan/", AddressURL: addr, ErrorCode: 502}}
	id, err := sink.AddResult(ctx, run, r)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	words := func() string {
		got, err := ReadScan(ctx, db)
		must(t, err)
		if len(got.Results) != 1 || got.Results[0].Domain == nil {
			t.Fatalf("results read back: %+v", got.Results)
		}
		return got.Results[0].Domain.Words
	}
	if w, want := words(), "media.example.lan: a different app (an error page, code 502), using the address"; w != want {
		t.Errorf("written with the result: %q\n    want %q", w, want)
	}
	if _, _, err := sink.SetResultDomain(ctx, run, id, "", DomainCheck{Outcome: discovery.DomainDifferent,
		URL: "https://media.example.lan/", AddressURL: addr, ErrorCode: 404}); err != nil {
		t.Fatalf("revise: %v (%s)", err, detailOf(err))
	}
	if w, want := words(), "media.example.lan: a different app (an error page, code 404), using the address"; w != want {
		t.Errorf("revised: %q\n    want %q", w, want)
	}
	// Nothing named it and it wasn't an error page: not recognised, with no code.
	if _, _, err := sink.SetResultDomain(ctx, run, id, "", DomainCheck{Outcome: discovery.DomainDifferent,
		URL: "https://media.example.lan/", AddressURL: addr}); err != nil {
		t.Fatalf("revise: %v (%s)", err, detailOf(err))
	}
	if w, want := words(), "media.example.lan: a different app (not recognised), using the address"; w != want {
		t.Errorf("not an error page: %q\n    want %q", w, want)
	}
	for _, dc := range []DomainCheck{
		{Outcome: discovery.DomainDifferent, App: "Grafana", ErrorCode: 502}, // a named app has no code
		{Outcome: discovery.DomainNoAnswer, ErrorCode: 502},                  // only a different app
		{Outcome: discovery.DomainDifferent, ErrorCode: 200},                 // not an error page
		{Outcome: discovery.DomainDifferent, ErrorCode: 1000},
	} {
		dc.URL, dc.AddressURL = "https://media.example.lan/", addr
		// Refused by HOPS's own check, in its words, before the database's rule is reached.
		var ref *Refused
		if _, _, err := sink.SetResultDomain(ctx, run, id, "", dc); !errors.As(err, &ref) || !strings.HasSuffix(ref.What, scanBadValue) {
			t.Errorf("%+v: %v", dc, err)
		}
		bad := r
		bad.URL, bad.Domain = "https://192.168.1.20:8444/", &dc
		if _, err := sink.AddResult(ctx, run, bad); !errors.As(err, &ref) || !strings.HasSuffix(ref.What, scanBadValue) {
			t.Errorf("result with %+v: %v", dc, err)
		}
	}
}

// Every address a file check writes into its groups (discovery's file check: each reason with the values it
// gives it) is one the tables take and word, all in one write, and reads back with the counts worked out from
// it.
func TestTheTablesTakeEveryFileEntryTheEngineWrites(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	sink := ScanSink{DB: db}
	scan := discovery.ScanParams{Intensity: discovery.IntensityFile}
	run, err := sink.Start(ctx, discovery.NewScanOf(scan, &discovery.FilePlan{Upload: discovery.FileUploadNotes{Found: 40, NotRead: 3}}, 100))
	must(t, err)
	a := "http://192.168.1.20:8080/"
	entries := []FileEntry{
		{Group: discovery.FileGroupNotRead, Address: "late.example.com", Reason: scanfacts.FileNotReadTooMany},
		{Group: discovery.FileGroupNotRead, Address: "nas.lan", Reason: scanfacts.FileNotReadNmapCap},
		{Group: discovery.FileGroupBehind, Address: "192.168.1.30:8003", Name: "sonarr.home.example"},
		{Group: discovery.FileGroupLookup, Address: "http://flaky.example.com", Reason: scanfacts.FileLookupFailed},
		{Group: discovery.FileGroupLookup, Address: "http://gone.example.com", Reason: scanfacts.FileNameNotFound},
		{Group: discovery.FileGroupLookup, Address: "http://empty.example.com", Reason: scanfacts.FileNoAddress},
		{Group: discovery.FileGroupLookup, Address: "http://later.example.com", Reason: scanfacts.FileNotLookedUp},
		{Group: discovery.FileGroupLookup, Address: "http://meta.example.com", Reason: scanfacts.FileNameBlocked},
		{Group: discovery.FileGroupNotChecked, Address: a + "a", Reason: scanfacts.FileNotChecked},
		{Group: discovery.FileGroupNotChecked, Address: "https://late.example.com", Reason: scanfacts.FileAddressLimit},
		{Group: discovery.FileGroupNotChecked, Address: "http://192.0.2.10", Reason: scanfacts.FileTestBuildOnly},
		{Group: discovery.FileGroupNotChecked, Address: `"Send to Share"`, Reason: scanfacts.FileFavouriteScript},
		{Group: discovery.FileGroupNotChecked, Address: `"Most visited"`, Reason: scanfacts.FileFavouriteList},
		{Group: discovery.FileGroupNotChecked, Address: `"Flags"`, Reason: scanfacts.FileFavouriteBrowser},
		{Group: discovery.FileGroupNotChecked, Address: `"Notes"`, Reason: scanfacts.FileFavouriteFile},
		{Group: discovery.FileGroupNotChecked, Address: `"Write to me"`, Reason: scanfacts.FileFavouriteOther, Target: "mailto:"},
		{Group: discovery.FileGroupNotChecked, Address: "a favourite", Reason: scanfacts.FileFavouriteEmpty},
		{Group: discovery.FileGroupNotChecked, Address: "a favourite", Reason: scanfacts.FileFavouriteUnreadable},
		// phase 3.7c d6: the computer the file was written on, a site the proxy turns off, and copies of an address
		// in the group of its first time (in the groups without reasons too, keeping their values)
		{Group: discovery.FileGroupNotChecked, Address: "http://127.0.0.1:8080", Reason: scanfacts.FileThisComputer},
		{Group: discovery.FileGroupNotChecked, Address: "ha.example.com, ha.lan", Reason: scanfacts.FileTurnedOff},
		{Group: discovery.FileGroupNotChecked, Address: "http://127.0.0.1:8080", Reason: scanfacts.FileCopy},
		{Group: discovery.FileGroupSamePage, Address: a, Reason: scanfacts.FileCopy},
		{Group: discovery.FileGroupBehind, Address: "192.168.1.30:8003", Name: "sonarr.home.example", Reason: scanfacts.FileCopy},
		{Group: discovery.FileGroupNoAnswer, Address: "192.168.1.22:6379", NoAnswer: scanfacts.NoAnswerBadPort, Reason: scanfacts.FileCopy},
		{Group: discovery.FileGroupSamePage, Address: a + "b", Reason: scanfacts.FileSamePage, Link: a},
		{Group: discovery.FileGroupNotPage, Address: a + "c", Reason: scanfacts.FileOutside},
		{Group: discovery.FileGroupNotPage, Address: a + "d", Reason: scanfacts.FileRedirectNoAnswer, Target: "192.168.1.20:9",
			NoAnswer: scanfacts.NoAnswerRefused},
		{Group: discovery.FileGroupNotPage, Address: a + "e", Reason: scanfacts.LeftOutTwoHops},
		{Group: discovery.FileGroupNotPage, Address: a + "f", Reason: scanfacts.FileRedirectNotLookedUp, Target: "gone.home.example"},
		{Group: discovery.FileGroupNotPage, Address: a + "g", Reason: scanfacts.FileOtherAddress, Target: "other.home.example:81"},
		{Group: discovery.FileGroupNotPage, Address: a + "h", Reason: scanfacts.FileNotFound404},
		{Group: discovery.FileGroupNotPage, Address: a + "i", Reason: scanfacts.FileGone410},
		{Group: discovery.FileGroupNotPage, Address: a + "j", Reason: scanfacts.LeftOutNotHTTP},
		{Group: discovery.FileGroupNotPage, Address: a + "k", Reason: scanfacts.LeftOutData},
		{Group: discovery.FileGroupNotPage, Address: a + "l", Reason: scanfacts.LeftOutEmpty},
		{Group: discovery.FileGroupNotPage, Address: a + "m", Reason: scanfacts.LeftOutDefaultPage},
		{Group: discovery.FileGroupNotPage, Address: a + "n", Reason: scanfacts.LeftOutUnfinished, FetchFailure: scanfacts.FetchClosed},
		{Group: discovery.FileGroupNotPage, Address: a + "o", Reason: scanfacts.LeftOutStatus, HTTPCode: 405},
		{Group: discovery.FileGroupNotPage, Address: a + "p", Reason: scanfacts.LeftOutRedirect, Target: "192.168.1.21:443"},
		{Group: discovery.FileGroupNotPage, Address: a + "q", Reason: scanfacts.LeftOutRedirectOdd},
		{Group: discovery.FileGroupNotPage, Address: "https://cloud.example.com", Reason: scanfacts.FileIntoHome},
		{Group: discovery.FileGroupNotPage, Address: a + "r", Reason: scanfacts.FileTestBuildOnly},
		{Group: discovery.FileGroupNoAnswer, Address: "192.168.1.22:6379", NoAnswer: scanfacts.NoAnswerBadPort,
			NoSiteName: "cache.example.com"},
	}
	if err := sink.AddFileEntries(ctx, run, entries); err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	listed := entries
	if len(got.FileEntries) != len(listed) {
		t.Fatalf("%d entries read back, %d written (%d listed)", len(got.FileEntries), len(entries), len(listed))
	}
	for i, e := range got.FileEntries {
		w := e.Words
		e.Words = ""
		if e != listed[i] {
			t.Errorf("entry %d read back as %+v, want %+v", i, e, listed[i])
		}
		if w == "" || strings.Contains(w, "recognise") {
			t.Errorf("entry %+v worded %q", e, w)
		}
	}
	// Every not-page reason the file check gives is here (its group's list, as the tables check it).
	for _, g := range fileGroupReasons {
		for _, r := range g.reasons {
			if !slices.ContainsFunc(entries, func(e FileEntry) bool { return e.Group == g.group && e.Reason == r }) {
				t.Errorf("%s/%s isn't written here", g.group, r)
			}
		}
	}
	want := map[string]int{discovery.FileGroupSamePage: 2, discovery.FileGroupBehind: 2,
		discovery.FileGroupLookup: 5, discovery.FileGroupNoAnswer: 2, discovery.FileGroupNotPage: 17,
		discovery.FileGroupNotChecked: 13, discovery.FileGroupNotRead: 3} // not read: the upload's count, not the hosts listed
	if !reflect.DeepEqual(got.FileGroupCounts, want) {
		t.Errorf("counts = %v\nwant     %v", got.FileGroupCounts, want)
	}
}

// Task 126 (phase 3.7a, owed by a3): a file check's counts are in the tables, from its start (the file's
// addresses) and its entries, as a reader works them out: what discovery's
// TestFileCheckCountsAreInTheTables has its check write, a file of 2 addresses, no result, 1 name leading only to
// addresses HOPS never opens and 1 name HOPS couldn't look up. A site found by trying a path word isn't one of the file's addresses: it isn't
// counted as one, so the counts add up.
func TestAFileChecksCountsAreInTheTables(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	sink := ScanSink{DB: db}
	scan := discovery.ScanParams{Intensity: discovery.IntensityFile}
	run, err := sink.Start(ctx, discovery.NewScanOf(scan, &discovery.FilePlan{Upload: discovery.FileUploadNotes{Found: 2}}, 100))
	must(t, err)
	must(t, sink.AddFileEntries(ctx, run, []FileEntry{
		{Group: discovery.FileGroupLookup, Address: "https://meta.example.com", Reason: scanfacts.FileNameBlocked},
		{Group: discovery.FileGroupLookup, Address: "http://flaky.example.com", Reason: scanfacts.FileLookupFailed},
	}))
	// What the file held, and where its addresses went: the file's own addresses that became results (a path
	// word's find isn't one), and each group's count.
	counts := func() (found, rows int, groups map[string]int) {
		t.Helper()
		got, err := ReadScan(ctx, db)
		must(t, err)
		for _, r := range got.Results {
			if !r.PathWord {
				rows++
			}
		}
		return got.File.Found, rows, got.FileGroupCounts
	}
	want := map[string]int{}
	for _, g := range FileGroups {
		want[g] = 0
	}
	want[discovery.FileGroupLookup] = 2
	if found, rows, groups := counts(); found != 2 || rows != 0 || !reflect.DeepEqual(groups, want) {
		t.Errorf("counts: found %d, rows %d, groups %v; want 2, 0, %v", found, rows, groups, want)
	}
	// A path word's find is a result, but not one of the file's addresses.
	_, err = sink.AddResult(ctx, run, NewResult{Host: "192.168.1.20", Port: 80, URL: "http://192.168.1.20/wiki/",
		Detector: discovery.FileSiteDetectorID, Confidence: discovery.ConfidenceMedium, Name: "Wiki", PathWord: true,
		FileAddress: "http://192.168.1.20/wiki/"})
	must(t, err)
	if found, rows, groups := counts(); found != 2 || rows != 0 || !reflect.DeepEqual(groups, want) {
		t.Errorf("with a path word's find: found %d, rows %d, groups %v; want 2, 0, %v", found, rows, groups, want)
	}
}
