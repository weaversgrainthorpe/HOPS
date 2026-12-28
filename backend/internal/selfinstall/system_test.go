package selfinstall

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// What the tests from when there was only Linux ask of it.
func isServiceHops(in *hopsfind.Install) bool { return Layout{}.isService(in) }

func WaitNew(ctx context.Context, sys Sys, data, host string, ports []int, version string, say func(string)) error {
	return waitFor(ctx, sys, Layout{}, Layout{}.Service(), data, host, ports, version, quietLimit, say)
}

func TestThisSystem(t *testing.T) {
	if want := map[string]System{"linux": Linux, "darwin": Mac, "windows": Windows}[runtime.GOOS]; ThisSystem() != want {
		t.Errorf("%s is %d, want %d", runtime.GOOS, ThisSystem(), want)
	}
	if (Layout{}).On != Linux {
		t.Error("a layout that doesn't say is Linux's")
	}
}

// Everything has its place on each system, written as that system writes it, whichever this test runs on.
func TestLayout_EachSystem(t *testing.T) {
	const stamp = "2026-12-27_14-05-00Z"
	all := func(l Layout) [][2]string {
		return [][2]string{
			{"Service", l.Service()}, {"ServiceShown", l.ServiceShown()}, {"Account", l.Account()},
			{"ProgramDir", l.ProgramDir()}, {"Program", l.Program()}, {"Data", l.Data()}, {"OldData", l.OldData()},
			{"Unit", l.Unit()}, {"UnitName", l.unitName()}, {"UnitDropIns", l.UnitDropIns()}, {"Kept", l.Kept()},
			{"LogFile", l.LogFile()}, {"ServiceLog", l.ServiceLog()}, {"FailedLog", l.FailedLog()}, {"KeptSetAside", l.KeptSetAside(stamp)},
			{"Incoming", Incoming(l.Kept())}, {"SetAside", SetAside(l.Data(), stamp)}, {"Previous", Previous(l.Data())},
		}
	}
	const mac, win = "/Library/Application Support/HOPS", `C:\Program Files\HOPS`
	for _, c := range []struct {
		on   System
		want []string
	}{
		{Mac, []string{"lan.hops.server", "lan.hops.server", "_hops", mac, mac + "/hops", mac + "/data", mac + "-old-data",
			"/Library/LaunchDaemons/lan.hops.server.plist", "lan.hops.server.plist", "", mac + "/previous",
			"/Library/Logs/HOPS/install.log", "/Library/Logs/HOPS/hops.log", mac + "/failed-start.log", mac + "/set-aside-" + stamp,
			mac + "/previous.incoming", mac + "/data.set-aside-" + stamp, mac + "/data.previous"}},
		{Windows, []string{"HOPSServer", "HOPS server", `NT SERVICE\HOPSServer`, win, win + `\hops.exe`, `C:\ProgramData\HOPS`, `C:\ProgramData\HOPS-old-data`,
			win + `\service.txt`, "service.txt", "", win + `\previous`,
			`C:\ProgramData\HOPS logs\install.log`, `C:\ProgramData\HOPS logs\hops.log`, `C:\ProgramData\HOPS logs\failed-start.log`, win + `\set-aside-` + stamp,
			win + `\previous.incoming`, `C:\ProgramData\HOPS.set-aside-` + stamp, `C:\ProgramData\HOPS.previous`}},
	} {
		for i, got := range all(Layout{On: c.on}) {
			want := c.want[i]
			if c.on == Mac {
				want = filepath.FromSlash(want)
			}
			if got[1] != want {
				t.Errorf("system %d: %s = %q, want %q", c.on, got[0], got[1], want)
			}
		}
	}
	l := Layout{}
	if l.Service() != "hops.service" || l.ServiceShown() != "hops" || l.Account() != "hops" || l.ServiceLog() != "" || l.unitName() != "hops.service" {
		t.Errorf("Linux: %q", all(l))
	}
	// Under a root there are real folders, on the computer that the test runs on.
	root := t.TempDir()
	if got, want := (Layout{Root: root, On: Windows}).Program(), filepath.Join(root, "Program Files", "HOPS", "hops.exe"); got != want {
		t.Errorf("under a root: %q, want %q", got, want)
	}
	if got, want := (Layout{Root: root, On: Mac}).Data(), filepath.Join(root, "Library", "Application Support", "HOPS", "data"); got != want {
		t.Errorf("under a root: %q, want %q", got, want)
	}
}

// On Linux and a Mac a window that is gone doesn't end the work. On Windows it always does, so only Ctrl+C is waited for: whatever
// else is caught there would only cut its own undoing short.
func TestWatched(t *testing.T) {
	want := []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE}
	for on, want := range map[System][]os.Signal{Linux: want, Mac: want, Windows: {os.Interrupt}} {
		if got := watched(on); !slices.Equal(got, want) {
			t.Errorf("system %d: %v, want %v", on, got, want)
		}
	}
	if !slices.Equal(Watched(), watched(ThisSystem())) {
		t.Errorf("this computer: %v", Watched())
	}
}

func TestUnitTextFor(t *testing.T) {
	o := UnitOptions{Data: "/var/lib/hops", Host: "192.0.2.10", Native: true}
	if runtime.GOOS != "windows" { // where that isn't a full path
		want, err := UnitText(o)
		must(t, err)
		if got, err := unitTextFor(Layout{}, o); err != nil || got != want {
			t.Errorf("Linux: %v, %q", err, got)
		}
	}
	if text, err := unitTextFor(Layout{On: Windows}, UnitOptions{Data: `C:\ProgramData\HOPS`}); err != nil || !strings.Contains(text, "HOPSServer") {
		t.Errorf("Windows: %q, %v", text, err)
	}
}

func TestIsInstallers(t *testing.T) {
	for text, want := range map[string]bool{
		"# Written by HOPS (\"hops install\", service file 3).\n[Unit]\n":                                                     true,
		"# mine\n# Written by HOPS\n[Unit]\n":                                                                                 true,
		"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- Written by HOPS (\"hops install\"). -->\n<plist version=\"1.0\">\n": true,
		"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\"><!-- Written by HOPS -->\n":                       false,
		"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- Written by sam -->\n<plist version=\"1.0\">\n":                      false,
		"": false,
	} {
		if isInstallers(text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

// ---- finding out, where there is no systemd ----

const macProgram, macData = "/Library/Application Support/HOPS/hops", "/Library/Application Support/HOPS/data"

// gathering is what Gather goes by on a computer of a system, with these HOPSes on it.
func gathering(f *fakeSys, found ...hopsfind.Install) *gatherer {
	return &gatherer{Facts: &Facts{Layout: f.layout, Found: hopsfind.Result{Installs: found}, Units: map[string]string{}, Free: map[string]int64{},
		Disks: map[string]string{}, NoRoom: map[string]string{}, Fixed: map[string]bool{}, Real: map[string]string{}}, sys: f, upToDate: map[string]bool{}}
}

func TestGather_ServiceWithoutSystemd(t *testing.T) {
	for _, on := range []System{Mac, Windows} {
		f := newFakeSys(t)
		f.layout.On = on
		service, file := f.layout.Service(), f.layout.Unit()
		its := hopsfind.Install{Kind: hopsfind.SystemService, Service: service, DataDir: f.layout.Data()}

		g := gathering(f)
		if err := g.services(); err != nil || len(g.Units) != 0 || g.OtherService != nil || g.UnitElsewhere != nil {
			t.Errorf("system %d, no service: %v, %+v", on, err, g.Facts)
		}

		must(t, os.MkdirAll(filepath.Dir(file), 0o755))
		const ours, sams = "<!-- x -->\n<!-- Written by HOPS -->\n", "sam's own\n"
		for _, c := range []struct {
			what, text string
			found      []hopsfind.Install
			looked     string
			running    bool
			want       *OtherService
		}{
			{"it starts HOPS", ours, []hopsfind.Install{its}, "", true, nil},
			{"its program is gone", ours, nil, "service " + service + ": its program isn't there (x)", false, nil},
			{"what a cut left", ours, nil, "", false, &OtherService{}},
			{"HOPS's, and it runs something", ours, nil, "", true, &OtherService{On: true}},
			{"somebody else's", sams, nil, "", false, &OtherService{On: true}}, // nothing says that it doesn't start with the computer
		} {
			must(t, os.WriteFile(file, []byte(c.text), 0o600))
			g := gathering(f, c.found...)
			if c.looked != "" {
				g.Found.Looked = []string{c.looked}
			}
			f.service(service).Running = c.running
			if err := g.services(); err != nil {
				t.Errorf("system %d, %s: %v", on, c.what, err)
			}
			if g.Units[service] != c.text || g.UnitElsewhere != nil || (g.OtherService == nil) != (c.want == nil) || c.want != nil && *g.OtherService != *c.want {
				t.Errorf("system %d, %s: %q, %+v", on, c.what, g.Units, g.OtherService)
			}
		}
		f.fail = func(string) error { return errStep }
		if err := gathering(f).services(); !errors.Is(err, errStep) {
			t.Errorf("system %d: it couldn't be told whether it runs, and that was kept quiet: %v", on, err)
		}
	}
}

// Without a list of mounts nothing is said about the disks; with one, the folder that a disk is mounted on is told.
func TestGather_DisksOfAMac(t *testing.T) {
	f := newFakeSys(t)
	f.layout.On = Mac
	disk := filepath.Join(f.layout.Root, "Volumes", "my disk")
	must(t, os.MkdirAll(disk, 0o755))
	was := macMounts
	t.Cleanup(func() { macMounts = was })
	top := filepath.VolumeName(disk) + string(filepath.Separator)
	macMounts = func() ([]string, error) { return []string{top, disk}, nil }
	g := gathering(f)
	g.data = []string{disk, f.layout.Data()}
	g.Real[disk] = disk
	g.disks()
	if g.Disks[disk] != disk || !g.Fixed[disk] || g.Disks[f.layout.Data()] != top || g.Fixed[f.layout.Data()] || g.Disks[f.layout.ProgramDir()] != top || len(g.Unknown) != 0 {
		t.Errorf("%q, %v, %q", g.Disks, g.Fixed, g.Unknown)
	}
	macMounts = func() ([]string, error) { return nil, fs.ErrPermission }
	g = gathering(f)
	g.data = []string{disk}
	if g.disks(); len(g.Disks) != 0 || len(g.Unknown) != 1 {
		t.Errorf("the disks can't be told: %q, %q", g.Disks, g.Unknown)
	}
}

func TestGather_DisksOfWindows(t *testing.T) {
	f := newFakeSys(t)
	f.layout.On = Windows
	g := gathering(f)
	data := f.layout.Data()
	g.data = []string{data}
	g.disks()
	if want := filepath.VolumeName(data) + string(filepath.Separator); g.Disks[data] != want || g.Disks[f.layout.ProgramDir()] != want || g.Fixed[data] || len(g.Unknown) != 0 {
		t.Errorf("%q, %v, %q", g.Disks, g.Fixed, g.Unknown)
	}
}

// What an old service has besides HOPS's own command isn't read on a Mac and on Windows.
func TestNotCarried_WithoutSystemd(t *testing.T) {
	for _, on := range []System{Mac, Windows} {
		l := Layout{On: on}
		d := &decider{Facts: Facts{Layout: l, Units: map[string]string{
			"com.example.dash": "ExecStart=/x\nNice=5\n", l.Service(): "x\n<!-- Written by HOPS -->\nNice=5\n"}}}
		in := hopsfind.Install{Kind: hopsfind.SystemService, Service: "com.example.dash", Program: "/x", Args: []string{"--data", "/srv/data", "--host", "192.0.2.10", "--log-level", "debug"}}
		if got := d.notCarried(&in, false); len(got) != 1 || got[0] != (lostLine{"", "--log-level debug"}) {
			t.Errorf("system %d: %q", on, got)
		}
		in.Service, in.Program = l.Service(), l.Program()
		if got := d.notCarried(&in, true); len(got) != 0 {
			t.Errorf("system %d, HOPS's own: %q", on, got)
		}
	}
}

// A service whose program is gone is asked about when it may be a HOPS: on Linux by its name, elsewhere by what hopsfind says, whatever it is
// called.
func TestSort_ProgramGone(t *testing.T) {
	line := func(service string) string { return "service " + service + ": its program isn't there (/x)" }
	for _, c := range []struct {
		on      System
		service string
		gone    bool // hopsfind says that it may be a HOPS
		want    bool
	}{
		{Linux, "hops.service", false, true}, {Linux, "hops-kids.service", false, true}, {Linux, "sam-hops.service", false, false},
		{Mac, "lan.hops.server", true, true}, {Mac, "com.example.dashboards", true, true}, {Mac, "com.example.printer", false, false},
		{Windows, "HOPS", true, true}, {Windows, "HOPSServer", true, true}, {Windows, "Dashboards", true, true}, {Windows, "Printer", false, false},
	} {
		d := &decider{Facts: Facts{Layout: Layout{On: c.on}, Found: hopsfind.Result{Looked: []string{line(c.service), "service x: something else"}}}}
		if c.gone {
			d.Found.Gone = []hopsfind.Job{{Name: c.service, Program: "/x"}}
		}
		if d.sort(); (len(d.gone) == 1) != c.want || c.want && d.gone[0] != line(c.service) {
			t.Errorf("system %d, %s: %q", c.on, c.service, d.gone)
		}
		if ours := c.service == d.Layout.Service(); d.unitGone() != ours {
			t.Errorf("system %d, %s: the program of HOPS's own service is gone: %v", c.on, c.service, d.unitGone())
		}
		// With a HOPS to upgrade, only the service whose name the new one takes matters.
		d = &decider{Facts: Facts{Layout: Layout{On: c.on}, Found: d.Found}}
		d.Found.Installs = []hopsfind.Install{{Program: "/y", DataDir: "/z", PID: 5}}
		if d.sort(); (len(d.gone) == 1) != (c.service == d.Layout.Service()) {
			t.Errorf("system %d, %s, beside a HOPS: %q", c.on, c.service, d.gone)
		}
	}
}
