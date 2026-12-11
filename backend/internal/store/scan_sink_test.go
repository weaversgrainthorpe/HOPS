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
