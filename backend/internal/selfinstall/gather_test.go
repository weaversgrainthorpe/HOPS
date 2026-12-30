//go:build linux

package selfinstall

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// place is a computer to look at: a fakeSys with a /proc and service files of its own, and HOPSes that are only named so.
type place struct {
	*fakeSys
	t      *testing.T
	search hopsfind.Search
	units  map[string]string // by service: what "systemctl cat" says
	show   string            // what "systemctl show" says of the service hops, "" for one that isn't there
	noShow bool              // systemd doesn't answer
}

const thisProgram = "HOPS 3.2.0, the program"

func newPlace(t *testing.T) *place {
	t.Helper()
	p := &place{fakeSys: newFakeSys(t), t: t, units: map[string]string{}}
	proc := p.path("/proc")
	put(t, proc, "self/mountinfo", "22 1 8:1 / / rw - ext4 /dev/sda1 rw\n30 22 8:2 / "+p.path("/srv/my\\040disk")+" rw - ext4 /dev/sdb1 rw\n", 0o600, longAgo)
	must(t, os.MkdirAll(filepath.Join(proc, "self", "ns"), 0o750))
	must(t, os.Symlink("pid:[1]", filepath.Join(proc, "self", "ns", "pid")))
	put(t, p.layout.Root, "here/hops", thisProgram, 0o700, longAgo)
	p.search = hopsfind.Search{ProcDir: proc, SelfPID: 99, Exe: p.path("/here/hops"), UnitDirs: []string{filepath.Dir(p.layout.Unit())},
		IsHOPS: func(program string) (bool, error) {
			b, err := os.ReadFile(program)
			if errors.Is(err, fs.ErrNotExist) { // as the real one says it
				return false, nil
			}
			return strings.HasPrefix(string(b), "HOPS "), err
		},
		Systemctl: func(args ...string) ([]byte, error) {
			name := args[len(args)-1]
			switch args[0] {
			case "cat":
				if text, ok := p.units[name]; ok {
					return []byte(text), nil
				}
				return nil, errors.New("No files found for " + name)
			case "show":
				if p.noShow {
					return nil, errors.New("systemd took too long to answer")
				}
				if p.show != "" {
					return []byte(p.show), nil
				}
				return []byte("LoadState=not-found\nActiveState=inactive\nUnitFileState=\nFragmentPath=\n"), nil
			}
			return nil, nil
		}}
	p.health = func(string, int) (Health, error) { return Health{}, errors.New("nothing answers") }
	return p
}

func (p *place) path(name string) string { return filepath.Join(p.layout.Root, name) }

// service makes the service of a HOPS that has its program and data in these folders.
func (p *place) hopsService(name, folder, data string) {
	put(p.t, p.path(folder), "hops", "HOPS 3.1.0", 0o700, longAgo)
	text := "# " + filepath.Join(filepath.Dir(p.layout.Unit()), name) + "\n[Service]\nExecStart=" + p.path(folder) + "/hops --data " + p.path(data) + "\n"
	put(p.t, filepath.Dir(p.layout.Unit()), name, text, 0o600, longAgo)
	p.units[name] = text
	if name == ourService {
		p.show = "LoadState=loaded\nActiveState=inactive\nUnitFileState=disabled\nFragmentPath=" + p.layout.Unit() + "\n"
	}
}

// runs makes that HOPS run, and have a port.
func (p *place) runs(pid int, service, folder, data string, port int) {
	dir := filepath.Join(p.search.ProcDir, strconv.Itoa(pid))
	put(p.t, dir, "cmdline", p.path(folder)+"/hops\x00--data\x00"+p.path(data)+"\x00", 0o600, longAgo)
	put(p.t, dir, "cgroup", "0::/system.slice/"+service+"\n", 0o600, longAgo)
	put(p.t, dir, "status", "PPid:\t1\nUid:\t54321\t54321\t54321\t54321\nNSsid:\t1\n", 0o600, longAgo)
	must(p.t, os.MkdirAll(filepath.Join(dir, "ns"), 0o750))
	for link, to := range map[string]string{"exe": p.path(folder) + "/hops", "cwd": p.path(folder), "ns/pid": "pid:[1]"} {
		must(p.t, os.Symlink(to, filepath.Join(dir, link)))
	}
	p.holds[pid] = port
}

// database makes a data folder whose settings have this port, in the form of HOPS 2, or in today's.
func (p *place) database(data string, port int, now bool) {
	p.t.Helper()
	dir := p.path(data)
	must(p.t, os.MkdirAll(dir, 0o750))
	db, err := sql.Open("sqlite", filepath.Join(dir, database)+"?_pragma=synchronous(OFF)")
	must(p.t, err)
	defer db.Close()
	if now {
		must(p.t, store.FreshInstall(context.Background(), db, dir, "3.2.0", 1))
		res, err := db.Exec(`UPDATE settings SET server_port = ?`, port)
		must(p.t, err)
		if n, _ := res.RowsAffected(); n != 1 {
			p.t.Fatalf("%d rows", n)
		}
		return
	}
	for _, q := range []string{`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT)`, `INSERT INTO config VALUES (1, '{"dashboards":[]}')`,
		`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`, fmt.Sprintf(`INSERT INTO app_settings VALUES ('server.port', '%d')`, port)} {
		_, err := db.Exec(q)
		must(p.t, err)
	}
}

func (p *place) answers(at map[int]Health) {
	p.health = func(_ string, port int) (Health, error) {
		if h, ok := at[port]; ok {
			return h, nil
		}
		return Health{}, errors.New("nothing answers")
	}
}

func (p *place) gather(o Options) Facts {
	p.t.Helper()
	f, err := Gather(p, p.search, p.layout, o, "3.2.0")
	must(p.t, err)
	return f
}

func TestGather_Nothing(t *testing.T) {
	p := newPlace(t)
	f := p.gather(Options{})
	data := p.layout.Data()
	if there, told := f.HasDatabase[data]; there || !told {
		t.Error("the standard folder isn't there, and that isn't said")
	}
	if len(f.Found.Installs) != 0 || f.DataInPlace != nil || f.OtherService != nil || f.UnitElsewhere != nil || f.Healthy || len(f.Unfit) != 0 || len(f.PortHolder) != 0 {
		t.Errorf("%+v", f)
	}
	if f.Self != "3.2.0" || f.SelfSize != int64(len(thisProgram)) || f.Layout != p.layout {
		t.Errorf("%q, %d, %v", f.Self, f.SelfSize, f.Layout)
	}
	for _, dir := range []string{data, filepath.Dir(data), p.layout.ProgramDir()} {
		if f.Free[dir] <= 0 || f.Disks[dir] != "/" {
			t.Errorf("%s: %d free, on %q", dir, f.Free[dir], f.Disks[dir])
		}
	}
	if plan := Decide(f, Options{Yes: true}); plan.Action != FreshInstall {
		t.Errorf("%+v", plan)
	}
	p.ports[8080] = `"nginx" (process 99)`
	if f = p.gather(Options{}); f.PortHolder[""] != p.ports[8080] {
		t.Errorf("port 8080 is taken: %q", f.PortHolder)
	}
}

// All there is to know of a HOPS elsewhere that runs.
func TestGather_Old(t *testing.T) {
	p := newPlace(t)
	p.hopsService("dashboards.service", "/home/sam/HOPS", "/home/sam/HOPS/data")
	p.database("/home/sam/HOPS/data", 8095, false)
	p.runs(812, "dashboards.service", "/home/sam/HOPS", "/home/sam/HOPS/data", 8095)
	p.answers(map[int]Health{8095: {Status: "ok", Version: "3.1.0"}})
	data := p.path("/home/sam/HOPS/data")
	before := listed(t, data)
	f := p.gather(Options{})
	if len(f.Found.Installs) != 1 || f.Found.Installs[0].PID != 812 {
		t.Fatalf("%+v", f.Found)
	}
	if f.Versions[data] != "3.1.0" || f.Ports[data] != 8095 || !f.HasDatabase[data] || f.Real[data] != data || f.PortHolder[data] != "" {
		t.Errorf("%+v", f)
	}
	if f.Sizes[data].Files != 1 || f.Free[data] <= 0 || f.Free[filepath.Dir(data)] <= 0 || f.Fixed[data] || f.Unfit[data] != nil {
		t.Errorf("%+v", f)
	}
	if f.Units["dashboards.service"] != p.units["dashboards.service"] || f.OtherService != nil {
		t.Errorf("%q, %+v", f.Units, f.OtherService)
	}
	if after := listed(t, data); after != before {
		t.Errorf("the data folder was changed:\n%s\nwas\n%s", after, before)
	}
	if plan := Decide(f, Options{Yes: true}); plan.Action != Move {
		t.Errorf("%+v", plan)
	}
}

// listed is every name in a folder, with its size, its permissions and its time.
func listed(t *testing.T, dir string) string {
	t.Helper()
	var all []string
	entries, err := os.ReadDir(dir)
	must(t, err)
	for _, e := range entries {
		info, err := e.Info()
		must(t, err)
		all = append(all, fmt.Sprint(info.Name(), info.Size(), info.Mode(), info.ModTime()))
	}
	info, err := os.Stat(dir)
	must(t, err)
	return strings.Join(append(all, info.ModTime().String()), "\n")
}

// The version is only what that HOPS says itself: another program at its port says nothing about it.
func TestGather_Version(t *testing.T) {
	const data = "/home/sam/HOPS/data"
	ok := Health{Status: "ok", Version: "3.1.0"}
	for name, c := range map[string]struct {
		saved, last, has int
		answers          map[int]Health
		other            int // a port that another program has
		version, holder  string
	}{
		"at the saved port":             {saved: 8095, has: 8095, answers: map[int]Health{8095: ok}, version: "3.1.0"},
		"at the port it had last":       {saved: 80, last: 8095, has: 8095, answers: map[int]Health{8095: ok}, version: "3.1.0"},
		"another HOPS has its port":     {saved: 8095, has: 8096, answers: map[int]Health{8095: ok}, other: 8095, holder: "another"},
		"no answer":                     {saved: 8095, has: 8095},
		"an answer that isn't HOPS's":   {saved: 8095, has: 8095, answers: map[int]Health{8095: {Body: "hello"}}},
		"HOPS 1, which says no version": {saved: 8095, has: 8095, answers: map[int]Health{8095: {Status: "ok"}}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlace(t)
			p.hopsService("dashboards.service", "/home/sam/HOPS", data)
			p.database(data, c.saved, false)
			if c.last != 0 {
				put(t, p.path(data), ".last-port", strconv.Itoa(c.last), 0o600, longAgo)
			}
			p.runs(812, "dashboards.service", "/home/sam/HOPS", data, c.has)
			p.answers(c.answers)
			if c.other != 0 {
				p.ports[c.other] = "another"
			}
			f := p.gather(Options{})
			if got, told := f.Versions[p.path(data)]; got != c.version || told != (c.version != "") {
				t.Errorf("version %q (%v), want %q", got, told, c.version)
			}
			if got := f.PortHolder[p.path(data)]; got != c.holder {
				t.Errorf("port %d is said to be of %q, want %q", c.saved, got, c.holder)
			}
			if f.Healthy {
				t.Error("it is taken for the new one")
			}
			if c.version == "" && len(f.Unknown) == 0 {
				t.Error("why its version isn't known is nowhere")
			}
		})
	}
}

// Under the line that says "couldn't" is why, in 1 line and without the words of a system call.
func TestGather_Why(t *testing.T) {
	const data = "/home/sam/HOPS/data"
	inLondon(t)
	for name, c := range map[string]struct {
		has     int
		answers map[int]Health
		spoil   func(p *place)
		port    int
		says    string
	}{
		"no answer":             {has: 8095, says: "It didn't answer on port 8095."},
		"another port":          {has: 8096, says: "It isn't listening on port 8095, which it is set to."},
		"no version in it":      {has: 8095, answers: map[int]Health{8095: {Status: "ok"}}, says: "Its answer on port 8095 has no version in it."},
		"settings not readable": {has: 8095, spoil: func(p *place) { put(p.t, p.path(data), database, "no database", 0o600, longAgo) }, says: "Its settings couldn't be read: "},
		"and a port was typed":  {has: 8095, spoil: func(p *place) { put(p.t, p.path(data), database, "no database", 0o600, longAgo) }, port: 9000, says: "Its settings couldn't be read: "},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlace(t)
			p.hopsService("dashboards.service", "/home/sam/HOPS", data)
			p.database(data, 8095, false)
			p.runs(812, "dashboards.service", "/home/sam/HOPS", data, c.has)
			p.answers(c.answers)
			if c.spoil != nil {
				c.spoil(p)
			}
			o := Options{Port: c.port}
			text := shown(Decide(p.gather(o), o))
			if !strings.Contains(flat(text), c.says) || strings.Contains(text, "process 812") {
				t.Errorf("%q isn't in:\n%s", c.says, text)
			}
		})
	}
}

// A HOPS that is updating its data is left to it.
func TestGather_Updating(t *testing.T) {
	p := newPlace(t)
	p.hopsService(ourService, "/opt/hops", "/var/lib/hops")
	p.database("/var/lib/hops", 8080, false)
	p.runs(640, ourService, "/opt/hops", "/var/lib/hops", 8080)
	p.answers(map[int]Health{8080: {Status: "updating", Seconds: 90}})
	if _, err := Gather(p, p.search, p.layout, Options{}, "3.2.0"); err == nil || !strings.Contains(err.Error(), "is updating its data") {
		t.Errorf("%v", err)
	}
}

// Somebody has let the service see the home folders (systemctl edit, ProtectHome=false). A HOPS of this version that answers from
// there is left alone, with --yes too. An older one is moved, as the service that this version writes couldn't see its data.
func TestGather_WorksFromAHome(t *testing.T) {
	inLondon(t)
	const data = "/home/sam/hops-data"
	for name, c := range map[string]struct {
		program string
		now     bool // its data is in today's form
		health  Health
		want    Action
		says    string
	}{
		"this version": {thisProgram, true, Health{Status: "ok", Version: "3.2.0"}, Nothing, "HOPS 3.2.0 is already installed and running, so nothing was changed."},
		"an older one": {"HOPS 3.1.0", false, Health{Status: "ok", Version: "3.1.0"}, Move, "Copy your data to "},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlace(t)
			p.hopsService(ourService, "/opt/hops", data)
			put(t, p.path("/opt/hops"), "hops", c.program, 0o700, longAgo)
			p.database(data, 8080, c.now)
			p.runs(640, ourService, "/opt/hops", data, 8080)
			p.answers(map[int]Health{8080: c.health})
			for _, o := range []Options{{}, {Yes: true}} {
				f := p.gather(o)
				f.HasTerminal = !o.Yes
				plan := Decide(f, o)
				if plan.Action != c.want || !strings.Contains(flat(shown(plan)), c.says) {
					t.Errorf("--yes %v: %q, want %q\n%s", o.Yes, plan.Action, c.want, shown(plan))
				}
			}
		})
	}
}

func TestGather_InPlace(t *testing.T) {
	for name, c := range map[string]struct {
		program  string
		now      bool // its data is in today's form
		runs     bool
		health   Health
		version  string
		healthy  bool
		want     Action
		notAsRun bool
	}{
		"this version, working":                       {program: thisProgram, now: true, runs: true, health: Health{Status: "ok", Version: "3.2.0"}, version: "3.2.0", healthy: true, want: Nothing},
		"this version, not ready":                     {program: thisProgram, now: true, runs: true, health: Health{Status: "degraded", Version: "3.2.0"}, version: "3.2.0", want: Repair},
		"an older one":                                {program: "HOPS 3.1.0", runs: true, health: Health{Status: "ok", Version: "3.1.0"}, version: "3.1.0", want: UpgradeInPlace},
		"this program, not running":                   {program: thisProgram, now: true, version: "3.2.0", want: Repair},
		"this program, not answering":                 {program: thisProgram, now: true, runs: true, version: "3.2.0", want: Repair},
		"this program, its data not updated yet":      {program: thisProgram, want: UpgradeInPlace}, // a Repair keeps no copy
		"another program of the same size, stopped":   {program: strings.ToUpper(thisProgram), now: true, want: UpgradeInPlace},
		"another program of another size, not awake":  {program: "HOPS 3.1.0", want: UpgradeInPlace},
		"another program, but its data is up to date": {program: "HOPS 3.2.0, another build", now: true, want: UpgradeInPlace},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlace(t)
			p.hopsService(ourService, "/opt/hops", "/var/lib/hops")
			p.units[ourService] = "# " + p.layout.Unit() + "\n" + writtenByHOPS + "\n[Service]\nExecStart=" + p.layout.Program() + " --data " + p.layout.Data() + "\n"
			put(t, p.path("/opt/hops"), "hops", c.program, 0o700, longAgo)
			p.database("/var/lib/hops", 8080, c.now)
			if c.runs {
				p.runs(640, ourService, "/opt/hops", "/var/lib/hops", 8080)
				if c.health.Status != "" {
					p.answers(map[int]Health{8080: c.health})
				}
			}
			f := p.gather(Options{Yes: true})
			if f.Versions[p.layout.Data()] != c.version || f.Healthy != c.healthy {
				t.Errorf("version %q, healthy %v", f.Versions, f.Healthy)
			}
			if f.DataInPlace == nil || f.DataInPlace.Files != 1 {
				t.Errorf("the data in place: %+v", f.DataInPlace)
			}
			if plan := Decide(f, Options{Yes: true}); plan.Action != c.want {
				t.Errorf("%s:\n%s", plan.Action, shown(plan))
			}
		})
	}
}

// What a data folder can be, besides a good one.
func TestGather_Folders(t *testing.T) {
	const data = "/var/lib/hops"
	for name, c := range map[string]struct {
		make          func(p *place)
		there, told   bool
		inPlace       bool
		unfit         string
		fixed, unreal bool
	}{
		"empty":                       {make: func(p *place) { must(p.t, os.Mkdir(p.path(data), 0o750)) }, told: true},
		"only the disk's own folder":  {make: func(p *place) { must(p.t, os.MkdirAll(p.path(data+"/lost+found"), 0o750)) }, told: true},
		"files, but no database":      {make: func(p *place) { put(p.t, p.path(data), "notes", "", 0o600, longAgo) }, told: true, inPlace: true},
		"a copy that wasn't finished": {make: func(p *place) { must(p.t, os.MkdirAll(p.path(data+"/"+workCopying), 0o750)) }, unfit: "never finished"},
		"a file":                      {make: func(p *place) { put(p.t, p.path("/var/lib"), "hops", "", 0o600, longAgo) }, unfit: "isn't a folder"},
		"a link to nothing":           {make: func(p *place) { must(p.t, os.Symlink(p.path("/mnt/away"), p.path(data))) }, unfit: "isn't there", fixed: true, unreal: true},
		"a link to a disk": {make: func(p *place) {
			p.database("/srv/my disk", 8080, false)
			must(p.t, os.Symlink(p.path("/srv/my disk"), p.path(data)))
		}, there: true, told: true, inPlace: true, fixed: true},
		"a link out of it": {make: func(p *place) {
			p.database(data, 8080, false)
			must(p.t, os.Symlink("/etc/hostname", p.path(data+"/x")))
		}, there: true, told: true, unfit: "/etc/hostname"},
		"a database that is elsewhere": {make: func(p *place) {
			must(p.t, os.Mkdir(p.path(data), 0o750))
			must(p.t, os.Symlink("/etc/hostname", p.path(data+"/hops.db")))
		}, there: true, told: true, unfit: "/etc/hostname"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlace(t)
			c.make(p)
			f := p.gather(Options{})
			dir := p.layout.Data()
			if there, told := f.HasDatabase[dir]; there != c.there || told != c.told {
				t.Errorf("has a database: %v, told: %v", there, told)
			}
			if (f.DataInPlace != nil) != c.inPlace {
				t.Errorf("the data in place: %+v", f.DataInPlace)
			}
			if err := f.Unfit[dir]; (err != nil) != (c.unfit != "") || err != nil && !strings.Contains(err.Error(), c.unfit) {
				t.Errorf("unfit: %v, want %q", err, c.unfit)
			}
			if f.Fixed[dir] != c.fixed {
				t.Errorf("fixed: %v", f.Fixed[dir])
			}
			if _, told := f.Real[dir]; told == c.unreal {
				t.Errorf("the real folder: %q", f.Real)
			}
		})
	}
}

// Disks, by the computer's own list of what is mounted where.
func TestGather_Mounted(t *testing.T) {
	p := newPlace(t)
	p.database("/srv/my disk", 8080, false)
	dir := p.path("/srv/my disk")
	o := Options{From: dir}
	f := p.gather(o)
	if !f.Fixed[dir] || f.Disks[dir] != dir || f.Disks[filepath.Dir(dir)] != "/" || !f.HasDatabase[dir] || f.Ports[dir] != 8080 || f.Real[dir] != dir {
		t.Errorf("%+v", f)
	}
	must(t, os.Remove(filepath.Join(p.search.ProcDir, "self", "mountinfo")))
	if f = p.gather(o); len(f.Disks) != 0 || len(f.Unknown) == 0 {
		t.Errorf("the disks can't be told: %q, %q", f.Disks, f.Unknown)
	}
}

func TestGather_ServiceHops(t *testing.T) {
	const showScript = "LoadState=loaded\nActiveState=active\nUnitFileState=disabled\nFragmentPath=%s\n"
	script := func(p *place) {
		put(t, p.path("/home/sam"), "start.sh", "#!/bin/sh", 0o700, longAgo)
		text := "# " + p.layout.Unit() + "\n[Service]\nExecStart=" + p.path("/home/sam/start.sh") + " now\n"
		put(t, filepath.Dir(p.layout.Unit()), ourService, text, 0o600, longAgo)
		p.units[ourService], p.show = text, fmt.Sprintf(showScript, p.layout.Unit())
	}
	t.Run("a script", func(t *testing.T) {
		p := newPlace(t)
		script(p)
		f := p.gather(Options{})
		if f.OtherService == nil || !f.OtherService.On || f.OtherService.Starts != p.path("/home/sam/start.sh")+" now" || f.UnitElsewhere != nil {
			t.Errorf("%+v", f.OtherService)
		}
		p.show = strings.Replace(p.show, "ActiveState=active", "ActiveState=inactive", 1)
		if f = p.gather(Options{}); f.OtherService == nil || f.OtherService.On {
			t.Errorf("off: %+v", f.OtherService)
		}
		p.show = strings.Replace(p.show, "UnitFileState=disabled", "UnitFileState=enabled", 1)
		if f = p.gather(Options{}); f.OtherService == nil || !f.OtherService.On {
			t.Errorf("starts with the computer: %+v", f.OtherService)
		}
		delete(p.units, ourService)
		if f = p.gather(Options{}); f.OtherService == nil || f.OtherService.Starts != "" || len(f.Unknown) == 0 {
			t.Errorf("can't be read: %+v, %q", f.OtherService, f.Unknown)
		}
	})
	t.Run("a script that starts a HOPS", func(t *testing.T) {
		p := newPlace(t)
		script(p)
		put(t, p.path("/home/sam/HOPS"), "hops", "HOPS 3.1.0", 0o700, longAgo)
		p.database("/home/sam/HOPS/data", 8080, false)
		p.runs(812, ourService, "/home/sam/HOPS", "/home/sam/HOPS/data", 8080)
		if f := p.gather(Options{}); f.OtherService != nil {
			t.Errorf("%+v", f.OtherService)
		}
	})
	t.Run("its program is gone", func(t *testing.T) {
		p := newPlace(t)
		p.hopsService(ourService, "/opt/hops", "/var/lib/hops")
		must(t, os.Remove(p.layout.Program()))
		if f := p.gather(Options{}); f.OtherService != nil || f.Units[ourService] == "" {
			t.Errorf("%+v, %q", f.OtherService, f.Units)
		}
	})
	t.Run("systemd doesn't say", func(t *testing.T) {
		p := newPlace(t)
		p.noShow = true
		if _, err := Gather(p, p.search, p.layout, Options{}, "3.2.0"); err == nil || !strings.Contains(err.Error(), "took too long") {
			t.Errorf("%v", err)
		}
	})
	t.Run("its file is elsewhere", func(t *testing.T) {
		p := newPlace(t)
		p.show = "LoadState=loaded\nActiveState=inactive\nUnitFileState=enabled\nFragmentPath=/usr/lib/systemd/system/hops.service\n"
		p.units[ourService] = "# /usr/lib/systemd/system/hops.service\n[Service]\nExecStart=/bin/true\n"
		if f := p.gather(Options{}); f.UnitElsewhere == nil || *f.UnitElsewhere != (UnitElsewhere{"/usr/lib/systemd/system/hops.service", true}) {
			t.Errorf("%+v", f.UnitElsewhere)
		}
		// A link to it in the usual folder can be moved like any file.
		must(t, os.Symlink("/usr/lib/systemd/system/hops.service", p.layout.Unit()))
		if f := p.gather(Options{}); f.UnitElsewhere != nil {
			t.Errorf("%+v", f.UnitElsewhere)
		}
	})
}

// What can't be found out is said, and never taken for "none".
func TestGather_Unknown(t *testing.T) {
	const data = "/home/sam/HOPS/data"
	there := func(t *testing.T) *place {
		p := newPlace(t)
		p.hopsService("dashboards.service", "/home/sam/HOPS", data)
		p.database(data, 8095, false)
		return p
	}
	t.Run("the settings", func(t *testing.T) {
		p := there(t)
		must(t, os.WriteFile(filepath.Join(p.path(data), database), []byte("not a database"), 0o600))
		put(t, p.path(data), ".last-port", "8096", 0o600, longAgo)
		f := p.gather(Options{})
		if _, told := f.Ports[p.path(data)]; told || len(f.Unknown) == 0 {
			t.Errorf("%v, %q", f.Ports, f.Unknown)
		}
		if got := f.portsOf(p.path(data)); !slices.Equal(got, []int{8096}) {
			t.Errorf("it is to be asked at %v", got)
		}
	})
	t.Run("both ports", func(t *testing.T) {
		p := there(t)
		put(t, p.path(data), ".last-port", "8096", 0o600, longAgo)
		f := p.gather(Options{})
		if got := f.portsOf(p.path(data)); !slices.Equal(got, []int{8095, 8096}) {
			t.Errorf("%v", got)
		}
		must(t, os.Remove(filepath.Join(p.path(data), ".last-port")))
		if got := f.portsOf(p.path(data)); !slices.Equal(got, []int{8095}) {
			t.Errorf("without the last one: %v", got)
		}
	})
	t.Run("who has the port", func(t *testing.T) {
		p := there(t)
		p.fail = func(call string) error {
			if strings.HasPrefix(call, "PortHolder") {
				return syscall.EACCES
			}
			return nil
		}
		if _, err := Gather(p, p.search, p.layout, Options{}, "3.2.0"); !errors.Is(err, syscall.EACCES) {
			t.Errorf("%v", err)
		}
	})
	t.Run("the size of this program", func(t *testing.T) {
		p := there(t)
		p.search.Exe = p.path("/gone")
		if _, err := Gather(p, p.search, p.layout, Options{}, "3.2.0"); err == nil {
			t.Error("no error")
		}
	})
	t.Run("the settings, without a temporary folder", func(t *testing.T) {
		p := there(t)
		t.Setenv("TMPDIR", p.path("/gone"))
		if f := p.gather(Options{}); len(f.Ports) != 0 || len(f.Unknown) == 0 {
			t.Errorf("%v, %q", f.Ports, f.Unknown)
		}
	})
}

// Every field of Facts is one that Gather fills in, so a new one isn't forgotten here.
func TestGather_EveryMapIsThere(t *testing.T) {
	f := newPlace(t).gather(Options{})
	for name, there := range map[string]bool{"Versions": f.Versions != nil, "HasDatabase": f.HasDatabase != nil, "Real": f.Real != nil, "Sizes": f.Sizes != nil,
		"Unfit": f.Unfit != nil, "Units": f.Units != nil, "Free": f.Free != nil, "Disks": f.Disks != nil, "Fixed": f.Fixed != nil, "Ports": f.Ports != nil,
		"PortHolder": f.PortHolder != nil} {
		if !there {
			t.Errorf("%s is nil", name)
		}
	}
	if keys := slices.Sorted(maps.Keys(f.HasDatabase)); len(keys) != 1 {
		t.Errorf("%q", keys)
	}
}

// Whose a port is, by /proc.
func TestHolds(t *testing.T) {
	const head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	b := newBox(t)
	if _, err := b.Holds(812, 8080); err == nil {
		t.Error("the ports can't be read, and no error")
	}
	put(t, b.proc, "net/tcp", head+"   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 5551 1 0 100 0 0 10 0\n", 0o600, longAgo)
	if its, err := b.Holds(812, 8080); its || err == nil {
		t.Errorf("no program is seen to have it: %v, %v", its, err)
	}
	put(t, b.proc, "812/fd/0", "", 0o600, longAgo)
	link(t, "socket:[5551]", filepath.Join(b.proc, "812/fd/7"))
	for _, c := range []struct {
		pid, port int
		want      bool
	}{{812, 8080, true}, {813, 8080, false}, {812, 80, false}} {
		if its, err := b.Holds(c.pid, c.port); its != c.want || err != nil {
			t.Errorf("%+v: %v, %v", c, its, err)
		}
	}
}

// The home folders are known as they really are, and when they can't be read, that is in the log.
func TestGather_Homes(t *testing.T) {
	c := newTrial(t, kindOf(t, "move"))
	real := c.path("/mnt/sam")
	must(t, os.MkdirAll(filepath.Dir(real), 0o755))
	must(t, os.Rename(c.path("/home/sam"), real))
	must(t, os.Symlink(real, c.path("/home/sam")))
	f := Facts{}
	(&gatherer{Facts: &f, sys: c}).homes()
	if !slices.Contains(f.Homes, real) || !slices.Contains(f.Homes, c.path("/root")) || f.Unknown != nil {
		t.Errorf("got %q, %q", f.Homes, f.Unknown)
	}
	c.noHomes, f = true, Facts{}
	(&gatherer{Facts: &f, sys: c}).homes()
	if f.Homes != nil || len(f.Unknown) != 1 {
		t.Errorf("not known: got %q, %q", f.Homes, f.Unknown)
	}
}
