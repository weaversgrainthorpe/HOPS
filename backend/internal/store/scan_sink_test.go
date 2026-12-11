package store

import (
	"context"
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
		scan *discovery.Scan
		plan *discovery.FilePlan
	}{
		{&discovery.Scan{CIDR: "192.168.1.0/24", Intensity: discovery.IntensityPassive}, nil},
		{&discovery.Scan{CIDR: "192.168.1.10-20", Intensity: discovery.IntensityLight, DomainLinks: "example.lan"}, nil},
		{&discovery.Scan{CIDR: "192.168.1.5", Intensity: discovery.IntensityFull}, nil},
		{&discovery.Scan{CIDR: discovery.FileScanCIDR, Intensity: discovery.IntensityFile}, &discovery.FilePlan{Upload: upload}},
		{&discovery.Scan{CIDR: discovery.FileScanCIDR, Intensity: discovery.IntensityFile}, nil},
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
			if got.Source != "file" || got.File == nil || *got.File != want {
				t.Fatalf("case %d: file check read back as %+v %+v", i, got.Source, got.File)
			}
		} else if got.Source != "network" || got.Ranges != c.scan.CIDR || got.Intensity != c.scan.Intensity ||
			got.DomainTried != c.scan.DomainLinks {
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
		run, err := sink.Start(ctx, discovery.NewScanOf(&discovery.Scan{CIDR: "192.168.1.0/24",
			Intensity: discovery.IntensityLight}, nil, 100+int64(i)))
		must(t, err)
		if err := sink.SetGateway(ctx, run, g); err != nil {
			t.Fatalf("%+v: %v (%s)", g, err, detailOf(err))
		}
		got, err := ReadScan(ctx, db)
		must(t, err)
		w := got.Gateway.ProblemWords
		got.Gateway.ProblemWords = ""
		if !reflect.DeepEqual(*got.Gateway, g) {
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

	run, err := sink.Start(ctx, discovery.NewScanOf(&discovery.Scan{CIDR: "192.168.1.0/24",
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
	run, err := sink.Start(ctx, discovery.NewScanOf(&discovery.Scan{CIDR: "192.168.1.0/24",
		Intensity: discovery.IntensityLight, DomainLinks: "example.lan"}, nil, 100))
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
		if _, err := sink.SetResultDomain(ctx, run, ids[0], "", dc); err != nil {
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
	changed, err := sink.SetResultDomain(ctx, run, ids[0], addr, DomainCheck{Outcome: discovery.DomainShared,
		URL: "https://media.example.lan/", AddressURL: addr})
	if err != nil || !changed {
		t.Fatalf("revise: changed %v, %v", changed, err)
	}
}
