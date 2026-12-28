//go:build !windows

package hopsfind

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// fakeComputer is a made-up /proc and systemd unit folder, and which programs on it are HOPS.
type fakeComputer struct {
	t     *testing.T
	proc  string
	units string
	hops  map[string]bool // programs that are HOPS, by full path
	s     Search
}

func newComputer(t *testing.T, hops ...string) *fakeComputer {
	t.Helper()
	c := &fakeComputer{t: t, proc: t.TempDir(), units: t.TempDir(), hops: map[string]bool{}}
	for _, p := range hops {
		c.hops[p] = true
	}
	c.link("pid:[1]", filepath.Join(c.proc, "self", "ns", "pid"))
	c.s = Search{ProcDir: c.proc, UnitDirs: []string{c.units}, SelfPID: 99, IsHOPS: func(p string) (bool, error) {
		if to, err := os.Readlink(p); err == nil && strings.HasPrefix(p, c.proc) {
			p = strings.TrimSuffix(to, " (deleted)")
		}
		return c.hops[p], nil
	}}
	return c
}

func (c *fakeComputer) link(to, at string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		c.t.Fatal(err)
	}
}

func (c *fakeComputer) file(path, text string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *fakeComputer) unit(name, text string) { c.file(filepath.Join(c.units, name), text) }

// enable makes the service start with the computer, as systemctl enable does.
func (c *fakeComputer) enable(name string) {
	c.link(filepath.Join(c.units, name), filepath.Join(c.units, "multi-user.target.wants", name))
}

// process is a running program. Left empty: cgroup is a terminal's, pidNS and mntNS are the computer's own, and it was
// started by process 1.
type process struct {
	exe, cwd, cgroup, pidNS, mntNS string
	argv                           []string
	uid, parent                    int
	leader                         bool // of a session of its own, as systemd starts a service
}

func (c *fakeComputer) run(pid int, p process) {
	c.t.Helper()
	d := filepath.Join(c.proc, fmt.Sprint(pid))
	fakeProc(c.t, c.proc, fmt.Sprint(pid), p.argv, p.cwd)
	c.link(p.exe, filepath.Join(d, "exe"))
	or := func(s, own string) string {
		if s == "" {
			return own
		}
		return s
	}
	c.file(filepath.Join(d, "cgroup"), "0::"+or(p.cgroup, "/user.slice/user-1000.slice/session-3.scope")+"\n")
	parent, session := max(p.parent, 1), 1
	if p.leader {
		session = pid
	}
	c.file(filepath.Join(d, "status"), fmt.Sprintf("Name:\thops\nPPid:\t%d\nUid:\t%d\t%d\t%d\t%d\nNSsid:\t%d\n", parent, p.uid, p.uid, p.uid, p.uid, session))
	c.link(or(p.pidNS, "pid:[1]"), filepath.Join(d, "ns", "pid"))
	c.link(or(p.mntNS, "mnt:[1]"), filepath.Join(d, "ns", "mnt"))
}

// expect fails unless exactly these were found, and nothing was in the way of looking.
func expect(t *testing.T, r Result, want ...Install) {
	t.Helper()
	if len(r.Blocked) != 0 {
		t.Errorf("blocked: %q", r.Blocked)
	}
	if len(r.Installs) != len(want) {
		t.Fatalf("found %d, want %d:\n%+v\nlooked %q", len(r.Installs), len(want), r.Installs, r.Looked)
	}
	for i := range want {
		if !reflect.DeepEqual(r.Installs[i], want[i]) {
			t.Errorf("number %d:\n got %+v\nwant %+v", i+1, r.Installs[i], want[i])
		}
	}
}

func TestInstalls_ServiceOfAnyName(t *testing.T) {
	c := newComputer(t, "/srv/apps/start-page")
	c.unit("dashboard.service", "[Service]\nUser=sam\nExecStart=/srv/apps/start-page --data /srv/pages\n")
	c.unit("hops-helper.service", "[Service]\nExecStart=/opt/hops-helper/hops-helper --data /var/lib/hops-helper\n")
	c.enable("dashboard.service")
	expect(t, c.s.Installs(""), Install{Program: "/srv/apps/start-page", Args: []string{"--data", "/srv/pages"}, Dir: "/",
		DataDir: "/srv/pages", Service: "dashboard.service", Kind: SystemService, User: "sam", Enabled: true,
		How: []string{"service dashboard.service"}})
}

// The HOPS helper is no HOPS, not even one whose program is gone.
func TestInstalls_Helper(t *testing.T) {
	c := newComputer(t)
	c.unit("hops-helper.service", "[Service]\nExecStart=/opt/hops-helper/hops-helper --data /var/lib/hops-helper\n")
	c.unit("hops-kids.service", "[Service]\nExecStart=/mnt/kids/hops\n")
	r := c.s.Installs("")
	expect(t, r)
	var gone []string
	for _, line := range r.Looked {
		if strings.Contains(line, ": its program isn't there (") {
			gone = append(gone, line)
		}
	}
	if len(gone) != 1 || !strings.HasPrefix(gone[0], "service hops-kids.service:") {
		t.Errorf("gone: %q", gone)
	}
}

// A second name for a service (Alias=) is the same service, and systemctl's word for "starts with the computer" is used.
func TestInstalls_AliasAndSystemctlState(t *testing.T) {
	c := newComputer(t, "/opt/a/hops", "/opt/b/hops")
	c.unit("hops.service", "[Service]\nExecStart=/opt/a/hops --data /a\n")
	c.link(filepath.Join(c.units, "hops.service"), filepath.Join(c.units, "dashboard.service"))
	b := "# /run/systemd/generator/b.service\n[Service]\nExecStart=/opt/b/hops --data /b\n" // in a folder that isn't looked in
	c.s.Systemctl = fakeSystemctl("b.service generated -\ndashboard.service alias -\nhops.service enabled enabled\n", map[string]string{
		"b.service": b, "hops.service": "[Service]\nExecStart=/opt/a/hops --data /a\n"})
	r := c.s.Installs("")
	if len(r.Installs) != 2 || r.Installs[0].DataDir != "/b" || r.Installs[0].Enabled || r.Installs[1].DataDir != "/a" || !r.Installs[1].Enabled {
		t.Errorf("found %+v", r.Installs)
	}

	// Without systemctl, the link itself says so; a link to a file kept elsewhere is a service, not a second name.
	c.s.Systemctl = nil
	c.s.UnitDirs = []string{t.TempDir(), c.units}
	mine := filepath.Join(t.TempDir(), "mine.service")
	c.file(mine, "[Service]\nExecStart=/opt/b/hops --data /b\n")
	c.link(mine, filepath.Join(c.units, "linked.service"))
	c.link(mine+".gone", filepath.Join(c.units, "unlinked.service"))
	r = c.s.Installs("")
	if len(r.Installs) != 2 || r.Installs[0].Service != "hops.service" || r.Installs[1].Service != "linked.service" {
		t.Errorf("without systemctl: found %+v", r.Installs)
	}
	if !strings.Contains(strings.Join(r.Looked, "\n"), "service unlinked.service: its file isn't there") {
		t.Errorf("looked %q", r.Looked)
	}
}

// A service whose file is kept elsewhere under another name: systemctl calls it an alias, but there is no other name
// for it in the list. What starts it with the computer is its link.
func TestInstalls_LinkedUnderAnotherName(t *testing.T) {
	c := newComputer(t, "/opt/a/hops")
	const text = "[Service]\nExecStart=/opt/a/hops --data /a\n"
	dash := filepath.Join(t.TempDir(), "dash.service")
	c.file(dash, text)
	c.link(dash, filepath.Join(c.units, "hops.service"))
	c.s.Systemctl = fakeSystemctl("hops.service alias -\n", map[string]string{"hops.service": text})
	want := Install{Program: "/opt/a/hops", Args: []string{"--data", "/a"}, Dir: "/", DataDir: "/a", Service: "hops.service",
		Kind: SystemService, User: "root", How: []string{"service hops.service"}}
	expect(t, c.s.Installs(""), want)
	c.enable("hops.service")
	want.Enabled = true
	expect(t, c.s.Installs(""), want)

	// An alias only systemctl knows of is another name for one in its list.
	c.s.Systemctl = fakeSystemctl("far.service alias -\nhops.service alias -\n", map[string]string{"hops.service": text, "far.service": text})
	expect(t, c.s.Installs(""), want)
}

func TestInstalls_ServiceAndItsProcessAreOne(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	unit := "[Service]\nUser=hops\nExecStart=/opt/hops/hops --data /var/lib/hops\n"
	c.unit("hops.service", unit)
	c.unit("cron.service", "[Service]\nExecStart=/usr/sbin/cron -f\n")
	c.run(412, process{exe: "/opt/hops/hops", argv: []string{"/opt/hops/hops", "--data", "/var/lib/hops"}, cwd: "/", cgroup: "/system.slice/hops.service"})
	c.run(500, process{exe: "/opt/hops/hops", argv: []string{"hops", "--data", "/srv/other"}, cwd: "/", cgroup: "/system.slice/cron.service"})
	c.run(501, process{exe: "/usr/bin/vim", argv: []string{"hops"}, cwd: "/"})
	service := Install{Program: "/opt/hops/hops", Args: []string{"--data", "/var/lib/hops"}, Dir: "/", DataDir: "/var/lib/hops",
		PID: 412, Service: "hops.service", Kind: SystemService, User: "root", How: []string{"service hops.service", "running HOPS, process 412"}}
	// Started by cron, it isn't cron's service: stopping cron wouldn't be right.
	byHand := Install{Program: "/opt/hops/hops", Args: []string{"--data", "/srv/other"}, Dir: "/", DataDir: "/srv/other",
		PID: 500, Kind: ByHand, User: "root", StartedBy: "cron.service", How: []string{"running HOPS, process 500, started by the service cron.service"}}
	expect(t, c.s.Installs(""), service, byHand)
}

// A service that starts HOPS from a script of its own is a service: systemd says HOPS is its main program.
func TestInstalls_ServiceWithAScript(t *testing.T) {
	c := newComputer(t, "/srv/hops/hops")
	c.unit("start.service", "[Service]\nExecStart=/srv/hops/start.sh\n")
	c.enable("start.service")
	c.run(7, process{exe: "/srv/hops/hops", argv: []string{"./hops", "--data", "data"}, cwd: "/srv/hops", cgroup: "/system.slice/start.service"})
	main := "7\n"
	c.s.Systemctl = func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "show -p MainPID --value -- start.service" {
			return []byte(main), nil
		}
		return nil, nil
	}
	want := Install{Program: "/srv/hops/hops", Args: []string{"--data", "data"}, Dir: "/srv/hops", DataDir: "/srv/hops/data", PID: 7,
		Service: "start.service", Kind: SystemService, User: "root", Enabled: true, How: []string{"service start.service", "running HOPS, process 7"}}
	expect(t, c.s.Installs(""), want)

	main = "6\n" // the script is still there, as cron would be
	want.Service, want.Kind, want.Enabled = "", ByHand, false
	want.StartedBy, want.StartedByEnabled = "start.service", true
	want.How = []string{"running HOPS, process 7, started by the service start.service"}
	expect(t, c.s.Installs(""), want)
}

// One service file used for more than one service: each running one is itself.
func TestInstalls_ServiceTemplate(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	c.unit("hops@.service", "[Service]\nExecStart=/opt/hops/hops --data /srv/%i\n")
	c.link(filepath.Join(c.units, "hops@.service"), filepath.Join(c.units, "multi-user.target.wants", "hops@home.service"))
	c.run(7, process{exe: "/opt/hops/hops", argv: []string{"/opt/hops/hops", "--data", "/srv/home"}, cwd: "/", cgroup: "/system.slice/system-hops.slice/hops@home.service"})
	expect(t, c.s.Installs(""), Install{Program: "/opt/hops/hops", Args: []string{"--data", "/srv/home"}, Dir: "/", DataDir: "/srv/home",
		PID: 7, Service: "hops@home.service", Kind: SystemService, User: "root", Enabled: true,
		How: []string{"service hops@home.service", "running HOPS, process 7"}})
}

// A stopped one that starts with the computer is named as itself, with what its own drop-ins change.
func TestInstalls_ServiceTemplateStopped(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	const file = "[Service]\nExecStart=/opt/hops/hops --data /srv/data\n"
	const dropIn = "[Service]\nExecStart=\nExecStart=/opt/hops/hops --data /srv/away\n"
	c.unit("hops@.service", file)
	c.unit("hops@away.service.d/data.conf", dropIn)
	for _, name := range []string{"hops@home.service", "hops@away.service"} {
		c.link(filepath.Join(c.units, "hops@.service"), filepath.Join(c.units, "multi-user.target.wants", name))
	}
	want := func(name, data string) Install {
		return Install{Program: "/opt/hops/hops", Args: []string{"--data", data}, Dir: "/", DataDir: data, Service: name,
			Kind: SystemService, User: "root", Enabled: true, How: []string{"service " + name}}
	}
	both := []Install{want("hops@away.service", "/srv/away"), want("hops@home.service", "/srv/data")}
	expect(t, c.s.Installs(""), both...)
	c.s.Systemctl = fakeSystemctl("hops@.service indirect enabled\n", map[string]string{"hops@.service": file, "hops@home.service": file, "hops@away.service": file + dropIn})
	expect(t, c.s.Installs(""), both...)
}

// DynamicUser= makes up an account at each start: it isn't root.
func TestInstalls_DynamicUser(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	for lines, want := range map[string]string{"": "root", "DynamicUser=yes": "", "DynamicUser=no": "root", "DynamicUser=true\nUser=sam": "sam"} {
		c.unit("hops.service", "[Service]\n"+lines+"\nExecStart=/opt/hops/hops --data /d\n")
		if r := c.s.Installs(""); len(r.Installs) != 1 || r.Installs[0].User != want {
			t.Errorf("%q: %+v, want the account %q", lines, r.Installs, want)
		}
	}
}

// However long a line before it is, the rest of a service's file and of systemctl's list is read.
func TestInstalls_LongLines(t *testing.T) {
	long := strings.Repeat("x", 100_000)
	c := newComputer(t, "/opt/hops/hops")
	text := "[Service]\nEnvironment=A=" + long + "\nExecStart=/opt/hops/hops --data /d\n"
	c.unit("hops.service", text)
	if r := c.s.Installs(""); len(r.Installs) != 1 {
		t.Errorf("a long line in the file: found %+v, looked %q", r.Installs, r.Looked)
	}
	c = newComputer(t, "/opt/hops/hops")
	c.s.Systemctl = fakeSystemctl(long+".service static -\nhops.service enabled enabled\n", map[string]string{"hops.service": text, long + ".service": ""})
	if r := c.s.Installs(""); len(r.Installs) != 1 {
		t.Errorf("a long line in the list: found %+v", r.Installs)
	}
}

// The unit scripts/install-service.sh wrote up to 3.1.0, for the user sam.
func TestInstalls_InstallServiceSh(t *testing.T) {
	c := newComputer(t, "/home/sam/HOPS/backend/hops")
	c.unit("hops.service", `[Unit]
Description=HOPS - Home Operations Portal System
After=network.target

[Service]
Type=simple
User=sam
WorkingDirectory=/home/sam/HOPS/backend
ExecStart=/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`)
	c.enable("hops.service")
	expect(t, c.s.Installs(""), Install{Program: "/home/sam/HOPS/backend/hops", Args: []string{"--data", "/home/sam/HOPS/data"},
		Dir: "/home/sam/HOPS/backend", DataDir: "/home/sam/HOPS/data", Service: "hops.service", Kind: SystemService, User: "sam",
		Enabled: true, How: []string{"service hops.service"}})
}

func TestInstalls_V2Guide(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops-linux-amd64")
	c.unit("hops.service", "[Service]\nWorkingDirectory=/opt/hops\nExecStart=/opt/hops/hops-linux-amd64 --data /opt/hops/data\n")
	expect(t, c.s.Installs(""), Install{Program: "/opt/hops/hops-linux-amd64", Args: []string{"--data", "/opt/hops/data"}, Dir: "/opt/hops",
		DataDir: "/opt/hops/data", Service: "hops.service", Kind: SystemService, User: "root", How: []string{"service hops.service"}})

	// Started in backend/ with no --data, as 2.x's own scripts did: its data is ../data, by hand or as a service.
	home := realTemp(t)
	backend := filepath.Join(home, "backend")
	program := filepath.Join(backend, "hops")
	c = newComputer(t, program)
	c.file(program, "")
	c.unit("a.service", "[Service]\nWorkingDirectory="+backend+"\nExecStart="+program+"\n")
	c.run(7, process{exe: program, argv: []string{"./hops", "--frontend", "../frontend/build"}, cwd: backend})
	folders := func() (service, process string) {
		t.Helper()
		r := c.s.Installs("")
		if len(r.Installs) != 2 {
			t.Fatalf("found %+v", r.Installs)
		}
		return r.Installs[0].DataDir, r.Installs[1].DataDir
	}
	beside := filepath.Join(backend, "data")
	if s, p := folders(); s != beside || p != beside {
		t.Errorf("no hops.db anywhere: %s and %s, want HOPS 3's own place, %s", s, p, beside)
	}
	up := dataFolder(t, filepath.Join(home, "data"))
	if s, p := folders(); s != up || p != up {
		t.Errorf("hops.db in ../data: %s and %s, want %s", s, p, up)
	}
	dataFolder(t, beside)
	if s, p := folders(); s != beside || p != beside {
		t.Errorf("hops.db beside the program: %s and %s, want %s", s, p, beside)
	}
	if os.Geteuid() != 0 { // root can look inside any folder
		if err := os.Chmod(beside, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(beside, 0o700) })
		if s, p := folders(); s != "" || p != "" {
			t.Errorf("the folder beside the program can't be looked inside: %q and %q, want neither told", s, p)
		}
	}
}

// realTemp is a temporary folder by its real path (a Mac's own is under a link).
func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestInstalls_QuotesSpacesPercent(t *testing.T) {
	linked := realTemp(t)
	c := newComputer(t, "/srv/my apps/hops")
	c.link(filepath.Join(linked, "deep", "real"), filepath.Join(linked, "link"))
	if err := os.MkdirAll(filepath.Join(linked, "deep", "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	for start, want := range map[string]string{
		`"/srv/my apps/hops" --data '/srv/my data'`:                                  "/srv/my data",
		`"/srv/my apps/hops" "--data=/srv/my data"`:                                  "/srv/my data",
		`-"/srv/my apps/hops" --data "/srv/it's \"ours\""`:                           `/srv/it's "ours"`,
		`"/srv/my apps/hops" --data /srv/my\x20data`:                                 "/srv/my data",
		`"/srv/my apps/hops" --data '/srv/my\sdata\303\251'`:                         "/srv/my dataé",
		`@"/srv/my apps/hops" hops --data /srv/data`:                                 "/srv/data",
		`"/srv/my apps/hops" --data /srv/100%%/$$5`:                                  "/srv/100%/$5",
		`:"/srv/my apps/hops" --data /srv/$$5/$HOME`:                                 "/srv/$$5/$HOME", // ":" turns variables off
		"\"/srv/my apps/hops\" \\\n# not this: --data /x\n --data /srv":              "/srv",
		`"/srv/my apps/hops" --data %h/hops`:                                         "",
		`"/srv/my apps/hops" --data=%S/hops`:                                         "",
		`"/srv/my apps/hops" --data ${DATA}`:                                         "",
		`"/srv/my apps/hops" $OPTIONS`:                                               "", // may hold a --data
		`"/srv/my apps/hops" --data ""`:                                              "",
		`"/srv/my apps/hops" --data`:                                                 "",
		"\"/srv/my apps/hops\" --data data\nWorkingDirectory=/srv/a b":               "/srv/a b/data",
		"\"/srv/my apps/hops\" --data data\nWorkingDirectory=-/srv/a":                "/srv/a/data",
		"\"/srv/my apps/hops\" --data data\nWorkingDirectory=/a\nWorkingDirectory=":  "/data",
		"\"/srv/my apps/hops\" --data data\nWorkingDirectory=~":                      "",
		"\"/srv/my apps/hops\" --data data\nWorkingDirectory=%h/hops":                "",
		"\"/srv/my apps/hops\" --data ../data\nWorkingDirectory=" + linked + "/link": filepath.Join(linked, "deep", "data"),
	} {
		c.unit("hops.service", "[Service]\nExecStart="+start+"\n")
		r := c.s.Installs("")
		if len(r.Installs) != 1 || r.Installs[0].DataDir != want || r.Installs[0].Program != "/srv/my apps/hops" {
			t.Errorf("%s:\n got %+v\nwant the data folder %q", start, r.Installs, want)
			continue
		}
		if said := strings.Contains(strings.Join(r.Looked, "\n"), "service hops.service: couldn't tell its data folder"); said != (want == "") {
			t.Errorf("%s: said it couldn't tell: %v; looked %q", start, said, r.Looked)
		}
	}

	// Running, its own command says what the file leaves to systemd.
	c.unit("hops.service", "[Service]\nExecStart=\"/srv/my apps/hops\" --data %h/hops\n")
	c.run(7, process{exe: "/srv/my apps/hops", argv: []string{"/srv/my apps/hops", "--data", "/root/hops"}, cwd: "/", cgroup: "/system.slice/hops.service"})
	if r := c.s.Installs(""); len(r.Installs) != 1 || r.Installs[0].DataDir != "/root/hops" || strings.Contains(strings.Join(r.Looked, "\n"), "couldn't tell") {
		t.Errorf("running: %+v, looked %q", r.Installs, r.Looked)
	}
}

// A program that systemd looks for itself, as its file gives no folder.
func TestInstalls_ProgramWithNoFolder(t *testing.T) {
	bin := t.TempDir()
	c := newComputer(t, filepath.Join(bin, "hops"))
	c.s.programDirs = []string{t.TempDir(), bin}
	c.file(filepath.Join(bin, "hops"), "")
	c.unit("hops.service", "[Service]\nExecStart=hops --data /srv/data\n")
	if r := c.s.Installs(""); len(r.Installs) != 1 || r.Installs[0].Program != filepath.Join(bin, "hops") {
		t.Errorf("found %+v, looked %q", r.Installs, r.Looked)
	}
}

func TestInstalls_DropIn(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	c.unit("hops.service", "[Service]\nUser=hops\nExecStart=/opt/hops/hops --data /var/lib/hops\n")
	c.unit("hops.service.d/override.conf", "[Service]\nUser=sam\nExecStart=\nExecStart=/opt/hops/hops --host 192.0.2.10 --data /srv/hops\n")
	want := Install{Program: "/opt/hops/hops", Args: []string{"--host", "192.0.2.10", "--data", "/srv/hops"}, Dir: "/", DataDir: "/srv/hops",
		Host: "192.0.2.10", Service: "hops.service", Kind: SystemService, User: "sam", How: []string{"service hops.service"}}
	expect(t, c.s.Installs(""), want)

	// A drop-in in a folder only systemd knows of is seen through systemctl.
	c.s.Systemctl = fakeSystemctl("hops.service disabled enabled\n", map[string]string{"hops.service": "[Service]\nUser=sam\n" +
		"ExecStart=/opt/hops/hops --data /var/lib/hops\n# /etc/systemd/system/service.d/all.conf\nExecStart=\nExecStart=/opt/hops/hops --host=192.0.2.11 --data /srv/hops\n"})
	want.Args, want.Host = []string{"--host=192.0.2.11", "--data", "/srv/hops"}, "192.0.2.11"
	expect(t, c.s.Installs(""), want)
}

// A service file changed since HOPS was started: its running program is on one folder and the next start would be on
// another, so neither is taken for its data. A --host in either is kept, as losing it would open HOPS to the network.
func TestInstalls_FileChangedSinceItStarted(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	c.unit("hops.service", "[Service]\nExecStart=/opt/hops/hops --data /srv/new --host 192.0.2.10\n")
	c.run(7, process{exe: "/opt/hops/hops", argv: []string{"/opt/hops/hops", "--data", "/srv/old"}, cwd: "/", cgroup: "/system.slice/hops.service"})
	r := c.s.Installs("")
	if len(r.Installs) != 1 || r.Installs[0].DataDir != "" || r.Installs[0].Host != "192.0.2.10" || r.Installs[0].PID != 7 {
		t.Errorf("found %+v", r.Installs)
	}
	if want := "service hops.service: couldn't tell its data folder: it is running on /srv/old, but its service file now says /srv/new"; !strings.Contains(strings.Join(r.Looked, "\n"), want) {
		t.Errorf("looked lacks %q: %q", want, r.Looked)
	}
}

// What the running program doesn't tell (here, the folder it runs in) is taken from its service file.
func TestInstalls_FileFillsIn(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	c.unit("hops.service", "[Service]\nWorkingDirectory=/srv\nExecStart=/opt/hops/hops --data data\n")
	c.run(7, process{exe: "/opt/hops/hops", argv: []string{"/opt/hops/hops", "--data", "data"}, cgroup: "/system.slice/hops.service"})
	expect(t, c.s.Installs(""), Install{Program: "/opt/hops/hops", Args: []string{"--data", "data"}, Dir: "/srv", DataDir: "/srv/data", PID: 7,
		Service: "hops.service", Kind: SystemService, User: "root", How: []string{"service hops.service", "running HOPS, process 7"}})
}

func TestInstalls_Container(t *testing.T) {
	c := newComputer(t, "/app/hops", "/opt/hops/hops")
	c.unit("hops.service", "[Service]\nExecStart=/opt/hops/hops --data /var/lib/hops\n")
	c.run(7, process{exe: "/app/hops", argv: []string{"./hops", "--data", "/app/data"}, cwd: "/app", pidNS: "pid:[2]", mntNS: "mnt:[2]", cgroup: "/system.slice/docker-0a1b.scope"})
	c.run(8, process{exe: "/opt/hops/hops", argv: []string{"/opt/hops/hops", "--data", "/var/lib/hops"}, cwd: "/", mntNS: "mnt:[3]", cgroup: "/system.slice/hops.service"})
	service := Install{Program: "/opt/hops/hops", Args: []string{"--data", "/var/lib/hops"}, Dir: "/", DataDir: "/var/lib/hops", PID: 8,
		Service: "hops.service", Kind: SystemService, User: "root", How: []string{"service hops.service", "running HOPS, process 8"}}
	// Its folders are the container's own: never looked for on this computer.
	inside := Install{Program: "/app/hops", Args: []string{"--data", "/app/data"}, Dir: "/app", PID: 7, Kind: InContainer, User: "root",
		How: []string{"running HOPS, process 7, in a container"}}
	expect(t, c.s.Installs(""), service, inside)

	// A container that shares the computer's process numbers is told by its cgroup; one this program is in itself isn't one.
	for _, group := range []string{"/system.slice/docker-0a1b.scope", "/docker/0a1b", "/user.slice/user-1000.slice/user@1000.service/user.slice/libpod-0a1b.scope"} {
		shared := newComputer(t, "/app/hops")
		shared.run(7, process{exe: "/app/hops", argv: []string{"./hops", "--data", "/app/data"}, cwd: "/app", cgroup: group})
		expect(t, shared.s.Installs(""), inside)
		shared.file(filepath.Join(shared.proc, "self", "cgroup"), "0::"+group+"/this.service\n")
		if r := shared.s.Installs(""); len(r.Installs) != 1 || r.Installs[0].Kind != ByHand {
			t.Errorf("this program is in %s too: found %+v", group, r.Installs)
		}
	}

	// When it can't be told, it is said, and it is treated as in a container: never touched.
	if err := os.Remove(filepath.Join(c.proc, "8", "ns", "pid")); err != nil {
		t.Fatal(err)
	}
	r := c.s.Installs("")
	if len(r.Installs) != 3 || r.Installs[2].Kind != InContainer || r.Installs[2].PID != 8 || r.Installs[0].PID != 0 {
		t.Errorf("found %+v", r.Installs)
	}
	if len(r.Blocked) != 1 || !strings.Contains(r.Blocked[0], "running HOPS, process 8: couldn't tell whether it runs in a container") {
		t.Errorf("blocked %q", r.Blocked)
	}
}

// Both ways Linux writes which service a program is in.
func TestCgroupOf(t *testing.T) {
	for cgroup, want := range map[string]string{
		"0::/system.slice/hops.service\n": "hops.service",
		"12:pids:/system.slice/other.service\n1:name=systemd:/system.slice/hops.service\n0::/\n": "hops.service",
		"0::/system.slice/hops.service/part\n":                                                   "hops.service",
		"0::/user.slice/user-1000.slice/session-3.scope\n":                                       "",
		"0::/user.slice/user-1000.slice/user@1000.service/init.scope\n":                          "",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/hops.service\n":              "own hops.service",
		"0::/\n": "",
		"":       "",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "cgroup"), []byte(cgroup), 0o600); err != nil {
			t.Fatal(err)
		}
		g, err := cgroupOf(dir)
		got := g.service
		if g.account != "" && got != "" {
			got = "own " + got
		}
		if got != want || err != nil {
			t.Errorf("%q: %q, %v; want %q", cgroup, got, err, want)
		}
	}
}

func TestInstalls_UserService(t *testing.T) {
	const account = "/user.slice/user-1000.slice/user@1000.service"
	c := newComputer(t, "/home/sam/hops")
	c.run(50, process{exe: "/usr/lib/systemd/systemd", argv: []string{"systemd", "--user"}, cwd: "/", cgroup: account + "/init.scope"})
	c.run(51, process{exe: "/usr/bin/bash", argv: []string{"bash"}, cwd: "/", cgroup: account + "/app.slice/terminal.service", parent: 50})
	run := process{exe: "/home/sam/hops", argv: []string{"/home/sam/hops", "--data", "/home/sam/data"}, cwd: "/home/sam", uid: 54321}
	at := func(pid, parent int, leader bool, unit string) {
		run.parent, run.leader, run.cgroup = parent, leader, account+"/app.slice/"+unit
		c.run(pid, run)
	}
	at(60, 50, true, "pages.service")
	at(61, 51, false, "terminal.service") // typed in a terminal window that is itself a service
	at(62, 50, false, "terminal.service") // the same, left running when its shell was closed
	at(63, 50, true, "app-terminal.scope")
	at(64, 51, true, "terminal.service") // typed there with setsid
	want := func(pid int, kind Kind, service, startedBy, how string) Install {
		return Install{Program: "/home/sam/hops", Args: []string{"--data", "/home/sam/data"}, Dir: "/home/sam", DataDir: "/home/sam/data",
			PID: pid, Service: service, Kind: kind, User: "54321", StartedBy: startedBy, StartedByUserService: startedBy != "",
			How: []string{fmt.Sprintf("running HOPS, process %d", pid) + how}}
	}
	r := c.s.Installs("")
	expect(t, r, want(60, UserService, "pages.service", "", ", a service of the account's own (pages.service)"),
		want(61, ByHand, "", "terminal.service", ", started by the account's own service terminal.service"),
		want(62, ByHand, "", "terminal.service", ", started by the account's own service terminal.service"),
		want(63, ByHand, "", "", ""),
		want(64, ByHand, "", "terminal.service", ", started by the account's own service terminal.service"))
	if !strings.Contains(strings.Join(r.Looked, "\n"), "seen only while they run") {
		t.Errorf("nothing says a stopped one can't be seen: %q", r.Looked)
	}
}

// Only a HOPS that serves dashboards is one: not a command of its own, nor this very program.
func TestInstalls_NotServers(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	run := func(pid int, exe string, args ...string) {
		c.run(pid, process{exe: exe, argv: append([]string{"hops"}, args...), cwd: "/"})
	}
	run(7, "/opt/hops/hops", "--data", "/srv/data", "reset-password")
	run(8, "/opt/hops/hops", "unpack-backup", "/tmp/a.db.gz")
	run(9, "/opt/hops/hops", "--version")
	run(99, "/opt/hops/hops", "--data", "/srv/data")                    // this program
	run(10, "/opt/hops/hops (deleted)", "--data", "/srv/data")          // replaced while it ran: still HOPS
	c.run(11, process{exe: "/usr/bin/x", cwd: "/", argv: []string{""}}) // nothing to go by but its file
	r := c.s.Installs("")
	expect(t, r, Install{Program: "/opt/hops/hops", Args: []string{"--data", "/srv/data"}, Dir: "/", DataDir: "/srv/data", PID: 10, Kind: ByHand,
		User: "root", How: []string{"running HOPS, process 10"}})
}

// One that ends while it is being looked at is gone, not something that couldn't be looked at.
func TestInstalls_EndsWhileLookedAt(t *testing.T) {
	c := newComputer(t)
	c.run(7, process{exe: "/opt/hops/hops", argv: []string{"hops", "--data", "/d"}, cwd: "/"})
	c.s.IsHOPS = func(string) (bool, error) {
		if err := os.RemoveAll(filepath.Join(c.proc, "7")); err != nil {
			t.Fatal(err)
		}
		return true, nil
	}
	r := c.s.Installs("")
	expect(t, r)
	if want := "running programs: looked at 1, none is HOPS"; !strings.Contains(strings.Join(r.Looked, "\n"), want) {
		t.Errorf("looked lacks %q: %q", want, r.Looked)
	}
}

func TestInstalls_Blocked(t *testing.T) {
	blocked := func(s Search) string {
		t.Helper()
		r := s.Installs("")
		if len(r.Installs) != 0 {
			t.Errorf("found %+v", r.Installs)
		}
		return strings.Join(r.Blocked, "\n")
	}
	has := func(what, got, want string) {
		t.Helper()
		if !strings.Contains(got, want) {
			t.Errorf("%s: blocked %q, want %q", what, got, want)
		}
	}
	denied := &fs.PathError{Op: "open", Path: "x", Err: fs.ErrPermission}

	// A file where the folder should be can't be read as one, by root either.
	c := newComputer(t)
	notAFolder := filepath.Join(t.TempDir(), "units")
	c.file(notAFolder, "")
	c.s.UnitDirs = []string{notAFolder}
	has("a unit folder", blocked(c.s), notAFolder+": couldn't read the folder (not a directory)")
	c = newComputer(t)
	c.s.ProcDir = filepath.Join(t.TempDir(), "proc")
	has("/proc", blocked(c.s), "couldn't list running programs (no such file or directory)")

	// Why the folder given with --from couldn't be looked at goes with the line, as an error whose kind can be asked.
	c = newComputer(t)
	r := c.s.Installs(notAFolder)
	has("the folder given with --from", strings.Join(r.Blocked, "\n"), notAFolder+" ("+FromFolder+"): cannot look inside (not a directory)")
	if !errors.Is(r.FromError, syscall.ENOTDIR) {
		t.Errorf("the folder given with --from: %v", r.FromError)
	}
	if r = c.s.Installs(t.TempDir()); r.FromError != nil {
		t.Errorf("a folder that can be looked at: %v", r.FromError)
	}

	// A program that can't be read may be HOPS.
	c = newComputer(t)
	c.unit("dashboard.service", "[Service]\nExecStart=/srv/apps/start-page\n")
	c.run(7, process{exe: "/srv/apps/other", argv: []string{"/srv/apps/other"}, cwd: "/"})
	c.s.IsHOPS = func(string) (bool, error) { return false, denied }
	got := blocked(c.s)
	has("a service's program", got, "/srv/apps/start-page (service dashboard.service): cannot look inside (permission denied)")
	has("a running program", got, "/srv/apps/other (process 7): cannot look inside (permission denied)")

	// Nor can a program only systemd can name be told.
	c = newComputer(t)
	c.unit("dashboard.service", "[Service]\nExecStart=%h/start-page\n")
	has("a program systemd names", blocked(c.s), "service dashboard.service: couldn't tell which program it starts (%h/start-page)")

	// A service file that can't be read, unless systemctl can.
	c = newComputer(t, "/opt/hops/hops")
	c.unit("loop.service/x", "") // a folder: reading it fails for root too
	has("a service file", blocked(c.s), "loop.service: couldn't read it (is a directory)")

	// What starts with the computer.
	c = newComputer(t)
	c.unit("x.target.wants", "") // not a folder
	has("what starts with the computer", blocked(c.s), "x.target.wants: couldn't read the folder, so what starts with the computer isn't all known (not a directory)")

	// Whether HOPS is a service's main program.
	c = newComputer(t, "/opt/hops/hops")
	c.run(7, process{exe: "/opt/hops/hops", argv: []string{"hops", "--data", "/d"}, cwd: "/", cgroup: "/system.slice/start.service"})
	c.s.Systemctl = func(args ...string) ([]byte, error) {
		if args[0] == "show" {
			return nil, errors.New("exit status 1")
		}
		return nil, nil
	}
	if r := c.s.Installs(""); len(r.Installs) != 1 || r.Installs[0].Kind != ByHand || len(r.Blocked) != 1 ||
		!strings.Contains(r.Blocked[0], "running HOPS, process 7: couldn't tell whether the service start.service runs it (exit status 1)") {
		t.Errorf("found %+v, blocked %q", r.Installs, r.Blocked)
	}

	// Nowhere to look at all is never "no HOPS here".
	has("no place to look", blocked(Search{}), "no way to look for HOPS on this system")
}

// When systemd doesn't give its list, a HOPS can be missed, so that is in Blocked. The files are still read. It is said
// for the person reading it: the raw reason is only in brackets.
func TestInstalls_SystemctlFails(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	c.unit("hops.service", "[Service]\nExecStart=/opt/hops/hops --data /d\n")
	c.unit("percent.service", "[Service]\nExecStart=/opt/hops/hops --data %h/d\n")
	c.enable("hops.service")
	c.s.Systemctl = func(...string) ([]byte, error) { return nil, errors.New("exit status 1") }
	r := c.s.Installs("")
	if len(r.Installs) != 2 || !r.Installs[0].Enabled || r.Installs[0].DataDir != "/d" {
		t.Errorf("found %+v", r.Installs)
	}
	if want := []string{"systemd didn't give its list of services, so one kept in an unusual place could be missed (exit status 1)"}; !reflect.DeepEqual(r.Blocked, want) {
		t.Errorf("blocked %q, want %q", r.Blocked, want)
	}
	looked := strings.Join(r.Looked, "\n")
	for _, want := range []string{
		"service hops.service: systemd didn't show how it starts, so its file was read instead (exit status 1)",
		"service percent.service: couldn't tell its data folder: part of its start command is only filled in when it starts (%h/d)",
	} {
		if !strings.Contains(looked, want) {
			t.Errorf("looked lacks %q: %s", want, looked)
		}
	}

	// A service whose file isn't in the folders, and that systemd won't show either, is one that couldn't be looked at.
	c = newComputer(t)
	c.s.Systemctl = fakeSystemctl("far.service enabled enabled\n", nil)
	if r, want := c.s.Installs(""), "service far.service: couldn't read how it starts (exit status 1)"; len(r.Blocked) != 1 || r.Blocked[0] != want {
		t.Errorf("blocked %q, want %q", r.Blocked, want)
	}
}

// What was looked at is said with how much of it there was, and a service whose program is gone is named.
func TestInstalls_LookedAt(t *testing.T) {
	c := newComputer(t)
	c.unit("gone.service", "[Service]\nExecStart=/opt/gone/hops --data /srv/data\n")
	c.unit("shell.service", "[Service]\nExecStart=/bin/sh -c true\n")
	c.run(7, process{exe: "/bin/sh", argv: []string{"sh"}, cwd: "/"})
	c.file(filepath.Join(c.proc, "8", "cmdline"), "")                   // part of Linux itself
	if err := os.Mkdir(filepath.Join(c.proc, "9"), 0o755); err != nil { // one that ended while it was looked at
		t.Fatal(err)
	}
	c.file(filepath.Join(c.proc, "10", "cmdline"), "hops\x00")
	r := c.s.Installs("")
	expect(t, r)
	looked := strings.Join(r.Looked, "\n")
	for _, want := range []string{"services: looked at 2, none starts HOPS", "running programs: looked at 1, none is HOPS",
		"service gone.service: its program isn't there (/opt/gone/hops)"} {
		if !strings.Contains(looked, want) {
			t.Errorf("looked lacks %q: %s", want, looked)
		}
	}
}

func TestInstalls_From(t *testing.T) {
	c := newComputer(t, "/opt/hops/hops")
	from := dataFolder(t, filepath.Join(realTemp(t), "old data"))
	expect(t, c.s.Installs(from), Install{DataDir: from, Kind: ByHand, How: []string{"the folder given with --from"}})

	empty := t.TempDir()
	r := c.s.Installs(empty)
	expect(t, r)
	if want := empty + " (the folder given with --from): no hops.db"; !strings.Contains(strings.Join(r.Looked, "\n"), want) {
		t.Errorf("looked lacks %q: %q", want, r.Looked)
	}

	// The folder of one that was found anyway, by another way to write it: 1 HOPS, not 2.
	link := filepath.Join(t.TempDir(), "link")
	c.link(from, link)
	c.unit("hops.service", "[Service]\nExecStart=/opt/hops/hops --data \""+from+"\"\n")
	expect(t, c.s.Installs(link), Install{Program: "/opt/hops/hops", Args: []string{"--data", from}, Dir: "/", DataDir: from,
		Service: "hops.service", Kind: SystemService, User: "root", How: []string{"service hops.service", "the folder given with --from"}})

	// It can't be looked inside: said, not "no hops.db".
	loop := filepath.Join(t.TempDir(), "loop")
	c.link(loop, loop)
	r = c.s.Installs(loop)
	if len(r.Installs) != 1 || len(r.Blocked) != 1 || !strings.Contains(r.Blocked[0], loop+" (the folder given with --from): cannot look inside (") {
		t.Errorf("found %+v, blocked %q", r.Installs, r.Blocked)
	}
}
