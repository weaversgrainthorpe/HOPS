package store

import (
	"context"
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
