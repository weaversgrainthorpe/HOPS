//go:build linux

package selfinstall

import (
	"cmp"
	"context"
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
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

// The accounts of the computer in these tests.
const (
	rootID = 0
	hopsID = 990
	samID  = 1000
)

type inode struct{ dev, ino uint64 }

func inodeOf(info fs.FileInfo) inode {
	st := info.Sys().(*syscall.Stat_t)
	return inode{st.Dev, st.Ino}
}

// proc is a HOPS that runs.
type proc struct {
	hopsfind.Install
	version string
	port    int
}

// computer is a fakeSys on which HOPS really needs its program, its data and its owners: a program file says "HOPS 3.1.0", a
// database "data of 3.1.0", and a HOPS only runs on data that is whole, isn't newer than it is, and that its account can
// use. After every call, and before every change to the disk, it looks whether anything is as it may never be.
type computer struct {
	*fakeSys
	t        *testing.T
	real     *linuxSys // for changing owners
	ids      map[inode][2]int
	runs     map[string]*proc  // by service, or process number
	bad      map[string]string // by version: how it doesn't work: "dies", "silent", "unsafe"
	lands    int               // the port a HOPS gets, when it isn't the one it wants
	onHit    func(name string)
	breaches []string

	// Every call and every change to the disk has a number. At number at (and after it, when onward), how happens.
	n      int
	points []string
	at     int
	how    string // "" (only count), "before", "after", "half", "cancel", "cut", "cut after"
	only   func(name string) bool
	onward bool
	hits   int
	cancel context.CancelFunc
}

func newComputer(t *testing.T) *computer {
	t.Helper()
	c := &computer{fakeSys: newFakeSys(t), t: t, ids: map[inode][2]int{}, runs: map[string]*proc{}, bad: map[string]string{}}
	c.real = &linuxSys{
		tool: func(name string) (string, error) { return "", &noToolError{name} },
		note: func(string) {}, noted: map[string]bool{},
		chown: func(in *os.Root, name string, uid, gid int) error {
			info, err := in.Lstat(name)
			if err != nil {
				return err
			}
			c.ids[inodeOf(info)] = [2]int{uid, gid}
			return nil
		},
	}
	must(t, os.MkdirAll(c.path("/home/sam"), 0o755))
	return c
}

func (c *computer) path(p string) string { return c.layout.at(p) }

// hit is one more call, or change to the disk. disk: it can't fail halfway, or after it was done.
func (c *computer) hit(name string, disk bool) (before, half, after error) {
	c.look("before " + name)
	c.n++
	c.points = append(c.points, name)
	if c.onHit != nil {
		c.onHit(name)
	}
	if c.how == "" || c.n < c.at || c.n > c.at && !c.onward || c.only != nil && !c.only(name) {
		return nil, nil, nil
	}
	c.hits++
	switch c.how {
	case "before":
		return errStep, nil, nil
	case "half":
		return nil, errStep, nil
	case "after":
		return nil, nil, errStep
	case "cancel":
		c.cancel()
	case "cut":
		panic(cut{})
	case "cut after":
		if disk {
			panic(cut{})
		}
		return nil, nil, cutLater
	}
	return nil, nil, nil
}

var cutLater = errors.New("the power goes when this is done")

// done is what a call that did its work answers. What it left is looked at before the next one.
func (c *computer) done(after error) error {
	if after == cutLater { //nolint:errorlint // that very one
		panic(cut{})
	}
	return after
}

// plug puts c's numbers before every change to the disk, and every one of the steps in many. unplug takes them out again.
func (c *computer) plug() (unplug func()) {
	wasDo, wasMany, wasOwner := do, many, ownerOf
	do.Sync = func(*os.File) error { return nil }
	do.SyncDir = func(string) error { return nil }
	create, dir := do.Create, do.Mkdir
	do.Create = func(file string) (*os.File, error) {
		f, err := create(file)
		if err == nil {
			info, err := f.Stat()
			must(c.t, err)
			delete(c.ids, inodeOf(info)) // it is root's, whoever had a file by this number before
		}
		return f, err
	}
	do.Mkdir = func(p string, mode fs.FileMode) error {
		err := dir(p, mode)
		if err == nil {
			info, err := os.Lstat(p)
			must(c.t, err)
			delete(c.ids, inodeOf(info))
		}
		return err
	}
	do.Own = func(p string, like fs.FileInfo) error {
		info, err := os.Lstat(p)
		if err == nil {
			c.ids[inodeOf(info)] = c.ids[inodeOf(like)]
		}
		return err
	}
	everyStep(func(int) error {
		before, _, _ := c.hit("disk", true)
		return before
	})
	ownerOf = func(info fs.FileInfo) (int, int, error) {
		id := c.ids[inodeOf(info)]
		return id[0], id[1], nil
	}
	many.CopyTree = func(ctx context.Context, src, dst string) (Tree, error) {
		c.off("CopyTree", src, dst)
		before, _, _ := c.hit("CopyTree", true)
		if before != nil {
			return Tree{}, before
		}
		return wasMany.CopyTree(ctx, src, dst)
	}
	many.Swap = func(newDir, dst, aside string) error {
		c.off("Swap", newDir, dst, aside)
		if before, _, _ := c.hit("Swap", true); before != nil {
			return before
		}
		return wasMany.Swap(newDir, dst, aside)
	}
	many.Settle = func(dst string) error {
		c.off("Settle", dst)
		if before, _, _ := c.hit("Settle", true); before != nil {
			return before
		}
		return wasMany.Settle(dst)
	}
	many.WriteRecord = func(l Layout, r Record) error {
		before, _, after := c.hit("WriteRecord", false)
		if before != nil {
			return before
		}
		if err := wasMany.WriteRecord(l, r); err != nil {
			return err
		}
		return c.done(after)
	}
	return func() { do, many, ownerOf = wasDo, wasMany, wasOwner }
}

// off notes a folder that is copied or swapped while a HOPS runs on it.
func (c *computer) off(what string, dirs ...string) {
	for _, dir := range dirs {
		for _, p := range c.runs {
			if sameData(p.DataDir, dir) {
				c.breach("%s of %s while HOPS %s runs on it", what, dir, p.version)
			}
		}
	}
}

func (c *computer) breach(format string, a ...any) {
	c.breaches = append(c.breaches, fmt.Sprintf(format, a...))
}

// effective is what systemd would do with a service: the last word of its drop-ins wins.
func (c *computer) effective(service string) (in hopsfind.Install, isHOPS bool) {
	file := c.unitFile(service)
	text, there, err := readUnit(file)
	if err != nil || !there {
		return in, false
	}
	texts := []string{text}
	drops, _ := os.ReadDir(file + ".d")
	for _, d := range drops {
		if text, _, err := readUnit(filepath.Join(file+".d", d.Name())); err == nil && strings.HasSuffix(d.Name(), ".conf") {
			texts = append(texts, text)
		}
	}
	in = hopsfind.Install{Service: filepath.Base(file), Kind: hopsfind.SystemService, User: "root"}
	start := ""
	for _, l := range readUnitLines(strings.Join(texts, "\n")) {
		switch l.key {
		case "ExecStart":
			start = cmp.Or(l.value, start)
		case "User":
			in.User = l.value
		}
	}
	all := strings.Fields(start)
	if len(all) == 0 {
		return in, false
	}
	in.Program, in.Args = all[0], all[1:]
	if in.Program == (Layout{}).Program() {
		in.Program = c.layout.Program()
	}
	for i, a := range in.Args[:max(0, len(in.Args)-1)] {
		switch a {
		case "--data":
			in.DataDir = in.Args[i+1]
		case "--host":
			in.Host = in.Args[i+1]
		}
	}
	return in, strings.HasSuffix(in.Program, "/hops")
}

func (c *computer) uid(user string) int {
	return map[string]int{"hops": hopsID, "sam": samID, "root": rootID}[user]
}

// fits says why a HOPS couldn't run as it is installed, and its version.
func (c *computer) fits(in hopsfind.Install) (version string, err error) {
	b, err := os.ReadFile(in.Program)
	if err != nil {
		return "", err
	}
	version, ok := strings.CutPrefix(string(b), "HOPS ")
	if !ok {
		return "", fmt.Errorf("%s isn't a whole program: %q", in.Program, b)
	}
	if in.User == "hops" && !c.account {
		return version, errors.New("there is no account hops")
	}
	if at, err := unfinished(in.DataDir); err != nil || at != "" && at != workDone {
		return version, fmt.Errorf("the data has %q in it, or: %v", at, err)
	}
	db, err := os.ReadFile(filepath.Join(in.DataDir, database))
	if errors.Is(err, fs.ErrNotExist) {
		if all, err := os.ReadDir(in.DataDir); err != nil || len(all) > 0 {
			return version, fmt.Errorf("the data folder has %d things in it, but no database, or: %v", len(all), err)
		}
	} else if err != nil {
		return version, err
	} else if of := versionOf(string(db)); of == "" {
		return version, fmt.Errorf("the database isn't whole: %q", db)
	} else if newer, _ := Newer(of, version); newer {
		return version, fmt.Errorf("HOPS %s can't use the data of HOPS %s", version, of)
	}
	uid := c.uid(in.User)
	return version, filepath.WalkDir(in.DataDir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if filepath.Base(p) == "read-only.txt" { // the admin's own: HOPS doesn't need it
			return nil
		}
		if id := c.ids[inodeOf(info)]; uid != rootID && id[0] != uid && info.Mode()&fs.ModeSymlink == 0 {
			return fmt.Errorf("%s belongs to %d, and HOPS runs as %d", p, id[0], uid)
		}
		if need := fs.FileMode(0o700); info.IsDir() && uid != rootID && info.Mode()&need != need {
			return fmt.Errorf("%s is closed: %v", p, info.Mode())
		}
		return nil
	})
}

func versionOf(db string) string {
	of, ok := strings.CutPrefix(db, "data of ")
	of, _, whole := strings.Cut(of, ":")
	if !ok || !whole {
		return ""
	}
	return of
}

// look notes what may never be: 2 HOPSes that start with the computer or use one folder, or one that starts with the
// computer and couldn't run.
func (c *computer) look(when string) {
	c.t.Helper()
	var on []hopsfind.Install
	for name, s := range c.services {
		if !s.Boot {
			continue
		}
		if in, isHOPS := c.effective(name); isHOPS {
			on = append(on, in)
		}
	}
	if len(on) > 1 {
		c.breach("%s: %d HOPSes start with the computer", when, len(on))
	}
	for _, in := range on {
		if _, err := c.fits(in); err != nil {
			c.breach("%s: the service %s starts with the computer, but: %v", when, in.Service, err)
		}
	}
	seen := map[string]string{}
	for name, p := range c.runs {
		if seen[p.DataDir] != "" {
			c.breach("%s: %s and %s run on %s", when, seen[p.DataDir], name, p.DataDir)
		}
		seen[p.DataDir] = name
	}
}

// begin starts a HOPS, which then does to its data what a real one does.
func (c *computer) begin(name string, in hopsfind.Install) {
	if c.runs[name] != nil {
		return
	}
	version, err := c.fits(in)
	if err != nil {
		c.breach("HOPS was started where it can't run: %v", err)
		return
	}
	put := func(file, text string) {
		must(c.t, os.WriteFile(file, []byte(text), 0o600))
		must(c.t, os.Chtimes(file, c.clock, c.clock))
		info, err := os.Lstat(file)
		must(c.t, err)
		c.ids[inodeOf(info)] = [2]int{c.uid(in.User), c.uid(in.User)}
	}
	if c.bad[version] == "dies" {
		return
	}
	file := filepath.Join(in.DataDir, database)
	db, _ := os.ReadFile(file)
	if of := versionOf(string(db)); of != version && c.bad[version] != "unsafe" { // it is asked about after this
		if of != "" {
			if dir := filepath.Join(in.DataDir, "backups"); !isThere(dir) {
				must(c.t, os.Mkdir(dir, 0o700))
				c.owned(dir, c.uid(in.User))
			}
			backup := filepath.Join(in.DataDir, "backups", "hops-backup-2026-12-27_14-06-00Z_pre-upgrade-to-"+version+".db.gz")
			put(backup, string(db))
		}
		put(file, "data of "+version+":"+strings.TrimPrefix(string(db), "data of "+of+":"))
	}
	port := cmp.Or(c.lands, safemode.DefaultPort)
	if last, err := lastPort(in.DataDir); err == nil && c.lands == 0 {
		port = last
	}
	if had, _ := os.ReadFile(filepath.Join(in.DataDir, safemode.LastPortFile)); string(had) != strconv.Itoa(port)+"\n" {
		put(filepath.Join(in.DataDir, safemode.LastPortFile), strconv.Itoa(port)+"\n")
	}
	c.runs[name] = &proc{in, version, port}
}

// ---- its answers ----

func (c *computer) Account() (Made, string, error) {
	before, half, after := c.hit("Account", false)
	switch {
	case before != nil:
		return Made{}, "", before
	case c.account:
		return Made{}, c.person, c.done(errors.Join(half, after))
	case half != nil:
		return Made{Group: true}, "", half
	}
	c.account = true
	return Made{Account: true, Group: true}, "", c.done(after)
}

func (c *computer) RemoveAccount(made Made) error {
	before, _, after := c.hit("RemoveAccount", false)
	if before != nil {
		return before
	}
	if made.Account {
		c.account = false
	}
	return c.done(after)
}

// owning does something to the owners of a folder, that can fail halfway.
func (c *computer) owning(name, dir string, all func(*folder) error) error {
	c.off(name, dir)
	before, half, after := c.hit(name, false)
	if before != nil {
		return before
	}
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	if half != nil {
		chown, n := c.real.chown, 0
		defer func() { c.real.chown = chown }()
		c.real.chown = func(in *os.Root, name string, uid, gid int) error {
			if n++; n > 4 {
				return half
			}
			return chown(in, name, uid, gid)
		}
	}
	if err := all(f); err != nil {
		return err
	}
	return c.done(after)
}

func (c *computer) Own(dir string) error {
	if !c.account {
		return noAccount()
	}
	return c.owning("Own", dir, func(f *folder) error {
		if _, err := c.real.give(f, hopsID, hopsID); err != nil {
			return err
		}
		if err := chmodIn(f, ".", 0o750); err != nil {
			return err
		}
		return c.real.chownIn(f, ".", hopsID, hopsID)
	})
}

func (c *computer) Private(dir string) error {
	return c.owning("Private", dir, func(f *folder) error {
		_, err := c.real.give(f, rootID, rootID)
		return err
	})
}

func (c *computer) Owners(dir string, alone bool) (Owners, error) {
	if before, _, _ := c.hit("Owners", false); before != nil {
		return Owners{}, before
	}
	return c.real.Owners(dir, alone)
}

func (c *computer) GiveBack(dir string, was Owners) error {
	return c.owning("GiveBack", dir, func(*folder) error { return c.real.GiveBack(dir, was) })
}

func (c *computer) Label(path string) error {
	before, _, after := c.hit("Label", false)
	if before != nil {
		return before
	}
	if _, err := os.Lstat(path); err != nil {
		return couldnt("find", path, err)
	}
	return c.done(after)
}

func (c *computer) all() (running []hopsfind.Install) {
	for _, name := range slices.Sorted(maps.Keys(c.runs)) {
		running = append(running, c.runs[name].Install)
	}
	return running
}

func (c *computer) Stop(old hopsfind.Install) error {
	before, _, after := c.hit("Stop", false)
	if before != nil {
		return before
	}
	if err := refuseStop(old, c.all()); err != nil {
		return err
	}
	name := old.Service
	if old.Kind == hopsfind.ByHand {
		name = strconv.Itoa(old.PID)
	} else if err := c.hasUnit(name); err != nil {
		return err
	}
	if c.wontStop[name] {
		return &StillRunning{HOPS: old}
	}
	delete(c.runs, name)
	c.Sleep(10 * time.Second)
	for _, in := range c.all() {
		if uses, unsure := usesData(in, old.DataDir); uses {
			return &StillRunning{HOPS: in, Again: true, Unsure: unsure}
		}
	}
	return c.done(after)
}

func (c *computer) StartOld(old hopsfind.Install) (bool, error) {
	if err := stoppable(old); err != nil || old.Kind == hopsfind.ByHand {
		return err == nil, err
	}
	return false, c.Start(old.Service)
}

func (c *computer) SetBoot(service string, on bool) error {
	name := "SetBoot " + strconv.FormatBool(on)
	before, _, after := c.hit(name, false)
	if before != nil {
		return before
	}
	if err := c.hasUnit(service); err != nil {
		return err
	}
	c.service(service).Boot = on
	return c.done(after)
}

func (c *computer) MoveUnit(from, to string) error {
	before, _, after := c.hit("MoveUnit", false)
	if before != nil {
		return before
	}
	if err := moveUnitFiles(from, to); err != nil {
		return err
	}
	return c.done(after)
}

func (c *computer) UnitHere() (UnitOptions, error) {
	before, _, _ := c.hit("UnitHere", false)
	return c.here, before
}

func (c *computer) WriteUnit(text string) error {
	before, _, after := c.hit("WriteUnit", false)
	if before != nil {
		return before
	}
	if err := writeUnitFile(c.layout.Unit(), text); err != nil {
		return err
	}
	return c.done(after)
}

func (c *computer) Start(service string) error {
	before, _, after := c.hit("Start", false)
	if before != nil {
		return before
	}
	if err := c.hasUnit(service); err != nil {
		return err
	}
	if in, isHOPS := c.effective(service); isHOPS {
		c.begin(in.Service, in)
	}
	return c.done(after)
}

func (c *computer) Running(service string) (bool, error) {
	before, _, _ := c.hit("Running", false)
	return c.runs[strings.TrimSuffix(service, ".service")+".service"] != nil, before
}

func (c *computer) PortHolder(port int) (string, error) {
	before, _, _ := c.hit("PortHolder", false)
	return c.ports[port], before
}

func (c *computer) Listens(service string, port int) (bool, error) {
	before, _, _ := c.hit("Listens", false)
	p := c.runs[strings.TrimSuffix(service, ".service")+".service"]
	return p != nil && p.port == port, before
}

func (c *computer) Health(_ string, port int) (Health, error) {
	if before, _, _ := c.hit("Health", false); before != nil {
		return Health{}, before
	}
	for _, p := range c.runs {
		if p.port == port && c.bad[p.version] != "silent" {
			if c.bad[p.version] == "unsafe" {
				return Health{Status: "unsafe-to-start"}, nil
			}
			return Health{Status: "ok", Version: p.version}, nil
		}
	}
	return Health{}, errors.New("connection refused")
}

func (c *computer) Log(string, time.Time) string { return "HOPS wrote this" }

// reboot is what a power cut does, and what starts by itself after it.
func (c *computer) reboot() {
	c.runs = map[string]*proc{}
	for name, s := range c.services {
		if in, isHOPS := c.effective(name); isHOPS && s.Boot {
			c.begin(name, in)
		}
	}
}

// ---- what is on it ----

// give makes everything in a folder somebody's.
func (c *computer) owned(dir string, uid int) {
	must(c.t, filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		must(c.t, err)
		info, err := os.Lstat(p)
		must(c.t, err)
		c.ids[inodeOf(info)] = [2]int{uid, uid}
		return nil
	}))
}

func (c *computer) data(dir, version string, uid int) string {
	dir = c.path(dir)
	put(c.t, dir, database, "data of "+version+":dashboards", 0o600, longAgo.Add(2*time.Hour))
	put(c.t, dir, "icons/one.png", "a picture", 0o644, longAgo)
	put(c.t, dir, safemode.LastPortFile, "8080\n", 0o644, longAgo)
	put(c.t, dir, "own/script.sh", "", 0o750, longAgo)
	put(c.t, dir, "own/read-only.txt", "", 0o400, longAgo)
	c.owned(dir, uid)
	c.owned(filepath.Join(dir, "own", "read-only.txt"), rootID)
	return dir
}

func (c *computer) program(path, version string, uid int) string {
	path = c.path(path)
	put(c.t, filepath.Dir(path), filepath.Base(path), "HOPS "+version, 0o755, longAgo)
	c.owned(path, uid)
	return path
}

// unit writes a service file that isn't HOPS's own, on and running.
func (c *computer) unit(service, program, data, user string) hopsfind.Install {
	put(c.t, filepath.Dir(c.layout.Unit()), service, "[Service]\nUser="+user+"\nExecStart="+program+" --data "+data+"\n", 0o644, longAgo)
	c.service(service).Boot = true
	return c.up(service, 812)
}

// up starts a service, and is how it is then found.
func (c *computer) up(service string, pid int) hopsfind.Install {
	in, _ := c.effective(service)
	c.begin(service, in)
	in.PID, in.Enabled, in.Dir = pid, c.service(service).Boot, filepath.Dir(in.Program)
	if p := c.runs[service]; p != nil {
		p.Install = in
	} else {
		c.t.Fatalf("%s didn't start: %v", service, c.breaches)
	}
	return in
}

// ours is HOPS in the standard place, with its data somewhere.
func (c *computer) ours(version, data string) hopsfind.Install {
	c.account = true
	c.data(data, version, hopsID)
	c.program("/opt/hops/hops", version, rootID)
	text, err := UnitText(UnitOptions{Data: c.path(data), Native: true})
	must(c.t, err)
	put(c.t, filepath.Dir(c.layout.Unit()), ourService, text, 0o644, longAgo)
	c.service(ourService).Boot = true
	return c.up(ourService, 640)
}

// offOfInstallers is a service hops that a HOPS installer wrote for another HOPS, with a change, and that is off.
func (c *computer) offOfInstallers() {
	text, err := UnitText(UnitOptions{Data: c.path("/srv/earlier"), Native: true})
	must(c.t, err)
	put(c.t, filepath.Dir(c.layout.Unit()), ourService, text, 0o644, longAgo)
	c.drop(ourService, "[Service]\nNice=5\n")
	c.service(ourService)
}

// drop adds a change to a service.
func (c *computer) drop(service, text string) {
	dir := c.unitFile(service) + ".d"
	put(c.t, dir, "override.conf", text, 0o644, longAgo)
	must(c.t, os.Chtimes(dir, longAgo, longAgo))
}

// state is everything of the computer that has to be as it was after a failure.
func (c *computer) state() map[string]string {
	all := map[string]string{"account": strconv.FormatBool(c.account)}
	for _, dir := range []string{"/opt", "/var/lib", "/etc/systemd/system", "/home/sam", "/srv"} {
		if !isThere(c.path(dir)) {
			continue
		}
		for name, what := range snapshot(c.t, c.path(dir)) {
			p := filepath.Join(c.path(dir), name)
			info, err := os.Lstat(p)
			must(c.t, err)
			if info.IsDir() || p == c.layout.Unit() { // HOPS's own service file is written again
				kind, rest, _ := strings.Cut(what, " ")
				if what = kind; !info.IsDir() {
					what += rest[strings.LastIndex(rest, " "):]
				}
			}
			all[filepath.Join(dir, name)] = what + " of " + fmt.Sprint(c.ids[inodeOf(info)])
		}
	}
	for name, s := range c.services {
		if isThere(c.unitFile(name)) {
			all["service "+name] = fmt.Sprintf("boot %v, running %v", s.Boot, c.runs[name] != nil)
		}
	}
	for name, p := range c.runs {
		all["running "+name] = p.version + " on " + p.DataDir
	}
	return all
}

// kinds are the installs that are tried with a failure at every point.
type kind struct {
	name string
	make func(c *computer) (Plan, With)
}

func (c *computer) with(from string) With {
	return With{Program: c.program("/home/sam/download/hops", "3.2.0", samID), Version: "3.2.0", FromVersion: from, Ports: []int{8080}, Address: "192.0.2.10"}
}

func upgrading(a Action, in hopsfind.Install) Plan { return Plan{Action: a, Old: &in} }

func (c *computer) sams() hopsfind.Install {
	data := c.data("/home/sam/HOPS/data", "3.1.0", samID)
	program := c.program("/home/sam/HOPS/hops", "3.1.0", samID)
	c.drop(ourService, "[Service]\nNice=5\n")
	return c.unit(ourService, program, data, "sam")
}

func (c *computer) samsByHand() hopsfind.Install {
	in := hopsfind.Install{Program: c.program("/home/sam/hops/hops", "3.1.0", samID), Args: []string{"--host", "192.0.2.7"}, Dir: c.path("/home/sam/hops"),
		DataDir: c.data("/home/sam/hops/data", "3.1.0", samID), Host: "192.0.2.7", PID: 903, Kind: hopsfind.ByHand, User: "sam"}
	c.begin("903", in)
	return in
}

func kinds() []kind {
	return []kind{
		{"move", func(c *computer) (Plan, With) { return upgrading(Move, c.sams()), c.with("3.1.0") }},
		{"upgrade", func(c *computer) (Plan, With) {
			in := c.ours("3.1.0", "/var/lib/hops")
			c.drop(ourService, "[Service]\nMemoryMax=300M\n")
			dataFolder(c.t, c.path("/var/lib/hops.previous"), "b") // of the upgrade before
			put(c.t, c.path("/opt/hops/previous"), "hops", "HOPS 3.0.0", 0o755, longAgo)
			return upgrading(UpgradeInPlace, in), c.with("3.1.0")
		}},
		{"data", func(c *computer) (Plan, With) {
			c.data("/var/lib/hops", "3.1.0", samID)
			in := hopsfind.Install{DataDir: c.layout.Data(), Kind: hopsfind.ByHand}
			return upgrading(UseDataInPlace, in), c.with("")
		}},
		{"repair", func(c *computer) (Plan, With) {
			in := c.ours("3.2.0", "/var/lib/hops")
			delete(c.runs, ourService)
			in.PID = 0
			return upgrading(Repair, in), c.with("")
		}},
		{"fresh", func(c *computer) (Plan, With) {
			must(c.t, os.Remove(c.path("/opt/hops")))
			must(c.t, os.Remove(c.path("/opt")))
			return Plan{Action: FreshInstall}, c.with("")
		}},
		{"other data in place", func(c *computer) (Plan, With) {
			c.data("/var/lib/hops", "3.0.0", hopsID)
			return upgrading(Move, c.sams()), c.with("3.1.0")
		}},
		{"by hand", func(c *computer) (Plan, With) {
			p := upgrading(Move, c.samsByHand())
			p.Host = p.Old.Host
			return p, c.with("3.1.0")
		}},
		{"another service hops", func(c *computer) (Plan, With) {
			data := c.data("/srv/hops/data", "3.1.0", samID)
			in := c.unit("dashboards.service", c.program("/srv/hops/hops", "3.1.0", samID), data, "sam")
			oldUnit(c.t, c.layout.Unit())
			c.service(ourService)
			p := upgrading(Move, in)
			p.KeepUnit = true
			return p, c.with("3.1.0")
		}},
		{"inside /opt/hops", func(c *computer) (Plan, With) {
			data := c.data("/opt/hops/data", "2.2.0", hopsID)
			c.account = true
			return upgrading(Move, c.unit(ourService, c.program("/opt/hops/hops", "2.2.0", hopsID), data, "hops")), c.with("2.2.0")
		}},
		{"own drop-in", func(c *computer) (Plan, With) {
			c.ours("3.1.0", "/srv/dashboards")
			delete(c.runs, ourService)
			data := c.path("/srv/dashboards")
			c.drop(ourService, "[Service]\nExecStart=\nExecStart=/opt/hops/hops --data "+data+"\n")
			return upgrading(UpgradeInPlace, c.up(ourService, 640)), c.with("3.1.0")
		}},
		{"fresh, with a service that is off", func(c *computer) (Plan, With) {
			must(c.t, os.Mkdir(c.layout.Data(), 0o755))
			oldUnit(c.t, c.layout.Unit())
			c.service(ourService)
			return Plan{Action: FreshInstall, KeepUnit: true}, c.with("")
		}},
		{"data, with an installer's service that is off", func(c *computer) (Plan, With) {
			c.data("/var/lib/hops", "3.1.0", samID)
			c.offOfInstallers()
			in := hopsfind.Install{DataDir: c.layout.Data(), Kind: hopsfind.ByHand}
			p := upgrading(UseDataInPlace, in)
			p.KeepUnit = true
			return p, c.with("")
		}},
		{"move, with an installer's service that is off", func(c *computer) (Plan, With) {
			c.offOfInstallers()
			p := upgrading(Move, c.samsByHand())
			p.Host, p.KeepUnit = p.Old.Host, true
			return p, c.with("3.1.0")
		}},
	}
}

// onMount is a kind with a disk mounted on the new HOPS's data folder.
func onMount(name string) bool { return strings.HasSuffix(name, ", mounted") }

func mounted() (all []kind) {
	for _, k := range kinds() {
		switch k.name {
		case "upgrade", "data", "other data in place":
			all = append(all, kind{k.name + ", mounted", k.make})
		case "move":
			all = append(all, kind{k.name + ", mounted", func(c *computer) (Plan, With) {
				must(c.t, os.Mkdir(c.layout.Data(), 0o755))
				return k.make(c)
			}})
		}
	}
	return all
}

// trial is one Run on a computer of its own.
type trial struct {
	*computer
	p      Plan
	with   With
	before map[string]string
	said   []string
	out    Outcome
	isCut  bool
}

func newTrial(t *testing.T, k kind) *trial {
	t.Helper()
	c := newComputer(t)
	r := &trial{computer: c}
	r.p, r.with = k.make(c)
	r.before = c.state()
	if len(c.breaches) > 0 {
		t.Fatalf("%s: %q", k.name, c.breaches)
	}
	return r
}

// doing runs f with every change numbered, until it ends or the power is cut.
func (r *trial) doing(mount bool, f func(ctx context.Context) Outcome) {
	wasRename := do.Rename
	if mount {
		do.Rename = asMount(r.layout.Data(), do.Rename)
	}
	unplug := r.plug()
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.n, r.points, r.hits = 0, nil, 0
	defer func() {
		cancel()
		unplug()
		do.Rename = wasRename
		if p := recover(); p != nil {
			if _, ok := p.(cut); !ok {
				panic(p)
			}
			r.isCut = true
		}
	}()
	r.isCut = false
	r.out = f(ctx)
	r.look("at the end")
}

func (r *trial) say(s string) { r.said = append(r.said, s) }

func (r *trial) run(mount bool) {
	r.doing(mount, func(ctx context.Context) Outcome { return Run(ctx, r, r.layout, r.p, r.with, r.say) })
}

// resume picks up what is in the record. answer is the admin's, nil when there may be no question.
func (r *trial) resume(mount bool, answer *bool) {
	r.t.Helper()
	rec, err := r.layout.ReadRecord()
	must(r.t, err)
	if rec == nil {
		r.t.Fatal("there is no record")
	}
	r.doing(mount, func(ctx context.Context) Outcome {
		return Resume(ctx, r, r.layout, *rec, r.with, func(q string) (bool, error) {
			if answer == nil {
				r.breach("it asked: %s", q)
				return false, errStep
			}
			return *answer, nil
		}, r.say)
	})
}

// asBefore says what isn't as it was.
func (r *trial) asBefore() string {
	now := r.state()
	if old := r.p.Old; old != nil && old.Kind == hopsfind.ByHand && strings.Contains(r.out.Text, "but it isn't running") { // only the admin can start it
		by := "running " + strconv.Itoa(old.PID)
		if now[by] != "" {
			return "it says that the old HOPS isn't running, and it is"
		}
		now[by] = r.before[by]
	}
	delete(now, "/opt/hops/failed-start.log")
	if r.before["/opt/hops"] == "" { // it is made for the log, which stays
		delete(now, "/opt")
		delete(now, "/opt/hops")
	}
	return difference(now, r.before, true)
}

// finished says what isn't as it has to be when the new HOPS is in place.
func (r *trial) finished() string {
	data := r.layout.Data()
	if r.p.Action != Move && r.p.Action != FreshInstall && r.p.Old != nil {
		data = r.p.Old.DataDir
	}
	p := r.runs[ourService]
	switch {
	case p == nil:
		return "the service hops doesn't run"
	case p.version != r.with.Version || p.DataDir != data:
		return fmt.Sprintf("it is HOPS %s on %s", p.version, p.DataDir)
	case !r.service(ourService).Boot:
		return "it doesn't start with the computer"
	case len(r.runs) != 1:
		return "another HOPS runs too"
	}
	if b, _ := os.ReadFile(filepath.Join(data, database)); r.p.Action != FreshInstall && !strings.HasPrefix(string(b), "data of "+r.with.Version+":dashboards") {
		return fmt.Sprintf("the database is %q", b)
	}
	var left []string
	for _, dir := range []string{"/opt", "/opt/hops", "/var/lib", "/srv", "/etc/systemd/system"} {
		all, _ := os.ReadDir(r.path(dir))
		for _, e := range all {
			if n := e.Name(); strings.HasSuffix(n, ".new") || strings.HasSuffix(n, ".incoming") || strings.HasSuffix(n, unneeded) || n == "install-record.json" {
				left = append(left, n)
			}
		}
	}
	if len(left) > 0 {
		return fmt.Sprintf("left over: %q", left)
	}
	return ""
}

func (r *trial) fails(what string) bool {
	r.t.Helper()
	bad := len(r.breaches) > 0
	for _, b := range r.breaches[:min(3, len(r.breaches))] {
		r.t.Errorf("%s: %s", what, b)
	}
	r.breaches = nil
	return bad
}

func TestRun_Works(t *testing.T) {
	for _, k := range slices.Concat(kinds(), mounted()) {
		t.Run(k.name, func(t *testing.T) {
			r := newTrial(t, k)
			r.run(onMount(k.name))
			r.fails("Run")
			if wrong := r.finished(); !r.out.OK || wrong != "" {
				t.Errorf("%s\n%s\n%q", wrong, r.out.Text, r.said)
			}
			if r.p.Action == Move { // the old one is as it was, but off
				now := r.state()
				for name, was := range r.before {
					if strings.HasPrefix(name, strings.TrimPrefix(r.p.Old.DataDir, r.layout.Root)) && now[name] != was {
						t.Errorf("%s of the old HOPS is %q, was %q", name, now[name], was)
					}
				}
			}
		})
	}
}

// enough is the least that a count of all changes can be: fewer means that this doesn't count them any more.
func enough(t *testing.T, points []string, least int) {
	t.Helper()
	calls := 0
	for _, p := range points {
		if p != "disk" {
			calls++
		}
	}
	if len(points) < least || calls < 25 {
		t.Fatalf("only %d changes, %d of them calls: %q", len(points), calls, points)
	}
	for _, name := range []string{"WriteRecord", "Account", "UnitHere", "PortHolder", "Own", "GiveBack", "Label", "WriteUnit", "SetBoot true", "Start", "Health"} {
		if !slices.Contains(points, name) {
			t.Fatalf("no call of %s: %q", name, points)
		}
	}
}

const leastChanges = 45

// Every call and every change to the disk fails once, on every kind of install; or the admin stops it there. Either HOPS is
// installed all the same, or everything is as it was, and the last lines say so.
func TestRun_EveryStageCanFail(t *testing.T) {
	quick(t)
	for _, k := range slices.Concat(kinds(), mounted()) {
		t.Run(k.name, func(t *testing.T) {
			count := newTrial(t, k)
			count.run(onMount(k.name))
			enough(t, count.points, leastChanges)
			undone := 0
			for at := 1; at <= count.n; at++ {
				for _, how := range []string{"before", "after", "half", "cancel"} {
					if name := count.points[at-1]; how == "after" && (name == "disk" || name == "CopyTree" || name == "Swap" || name == "Settle" ||
						name == "Owners" || name == "UnitHere" || name == "PortHolder" || name == "Running" || name == "Listens" || name == "Health") ||
						how == "cancel" && name == "disk" || how == "half" && !slices.Contains([]string{"Own", "GiveBack", "Private", "Account"}, name) {
						continue
					}
					what := fmt.Sprintf("%s: %d of %d (%s), %s", k.name, at, count.n, count.points[at-1], how)
					r := newTrial(t, k)
					r.at, r.how = at, how
					r.run(onMount(k.name))
					bad := r.fails(what)
					switch {
					case r.hits != 1:
						t.Errorf("%s: it happened %d times", what, r.hits)
						bad = true
					case r.out.OK:
						if wrong := r.finished(); wrong != "" && !strings.Contains(r.out.Text, "1 thing is left to do") && !strings.Contains(r.out.Text, "you can delete") && !strings.Contains(r.out.Text, "You can delete") {
							t.Errorf("%s: it says it worked, but %s\n%s", what, wrong, r.out.Text)
							bad = true
						}
					default:
						undone++
						if wrong := r.asBefore(); wrong != "" {
							t.Errorf("%s: not as before: %s\n%s\n%q", what, wrong, r.out.Text, r.said)
							bad = true
						}
						if wrong := r.saysWhy(how); wrong != "" {
							t.Errorf("%s: %s in:\n%s", what, wrong, r.out.Text)
							bad = true
						}
					}
					if bad {
						return
					}
				}
			}
			if undone < leastChanges {
				t.Errorf("only %d were undone", undone)
			}
		})
	}
}

// saysWhy is what the last lines don't say of an install that was undone.
func (r *trial) saysWhy(how string) string {
	text := flat(r.out.Text)
	says := []string{"wasn't installed", theLine}
	if how == "cancel" {
		says[0] = "Stopped, as you asked"
	}
	switch old := r.p.Old; {
	case strings.Contains(text, "Nothing was changed."): // it hadn't begun
	case r.p.Action == FreshInstall, old.Program == "":
	case old.Kind == hopsfind.ByHand:
		says = append(says, "with all your data")
	case old.PID == 0:
		says = append(says, "It wasn't running before, so it isn't running now")
	default:
		says = append(says, "back as it was, with all your data, and it is running")
	}
	for _, s := range says {
		if !strings.Contains(text, s) {
			return fmt.Sprintf("%q isn't", s)
		}
	}
	return ""
}

// The power goes at every call and every change to the disk. What starts by itself then can run, and running the command
// again finishes the install, or undoes it.
func TestRun_PowerCut(t *testing.T) {
	quick(t)
	for _, k := range slices.Concat(kinds(), mounted()) {
		t.Run(k.name, func(t *testing.T) {
			count := newTrial(t, k)
			count.run(onMount(k.name))
			enough(t, count.points, leastChanges)
			undone, done := 0, 0
			for at := 1; at <= count.n; at++ {
				for _, how := range []string{"cut", "cut after", "killed"} { // killed: only this program stops, and the computer goes on
					if how == "cut after" && count.points[at-1] == "disk" || how == "killed" && onMount(k.name) {
						continue
					}
					what := fmt.Sprintf("%s: %s at %d of %d (%s)", k.name, how, at, count.n, count.points[at-1])
					r := newTrial(t, k)
					r.at, r.how = at, how
					if how == "killed" {
						r.how = "cut"
					}
					r.run(onMount(k.name))
					if !r.isCut {
						if how == "cut after" {
							continue // a call that only looks
						}
						t.Fatalf("%s: it wasn't cut off", what)
					}
					r.look("after the power cut")
					if how != "killed" {
						r.reboot()
					}
					r.look("when the computer is on again")
					r.how = ""
					rec, err := r.layout.ReadRecord()
					must(t, err)
					if r.account && rec != nil && rec.Step == stepAccount && rec.Made == (Made{}) { // nothing says who made it: the next run uses it
						r.before["account"] = "true"
					}
					if rec == nil {
						r.fails(what)
						if r.finished() != "" {
							r.sameButOff(what, true)
						}
						continue
					}
					r.resume(onMount(k.name), nil)
					r.fails(what)
					switch {
					case r.out.OK:
						done++
						if wrong := r.finished(); wrong != "" {
							t.Errorf("%s: it says it worked, but %s\n%s", what, wrong, r.out.Text)
						}
					case rec.Stage.started():
						t.Errorf("%s: undone at stage %s\n%s", what, rec.Stage, r.out.Text)
					default:
						undone++
						if ended := r.p.Action == Move && r.p.Old.Kind == hopsfind.ByHand && len(r.runs) == 0; r.out.Again == ended {
							t.Errorf("%s: look again is %v\n%s", what, r.out.Again, r.out.Text)
						}
						r.sameButOff(what, false)
					}
					if t.Failed() {
						t.Fatalf("%s\n%q", r.out.Text, r.said)
					}
				}
			}
			if undone < 25 || done < 5 {
				t.Errorf("%d undone, %d finished", undone, done)
			}
		})
	}
}

// sameButOff: everything is as before, but for a HOPS that nobody started again. first: nothing had been done yet, so only
// the folder for the program can be there.
func (r *trial) sameButOff(what string, first bool) {
	r.t.Helper()
	now := r.state()
	was := maps.Clone(r.before)
	delete(now, "/opt/hops/failed-start.log")
	if first {
		delete(now, "/opt/hops/install-record.json.new")
	}
	for _, gone := range []string{"/opt", "/opt/hops"} {
		if was[gone] == "" {
			delete(now, gone)
		}
	}
	if r.p.Old != nil && r.p.Old.Kind == hopsfind.ByHand && len(r.runs) == 0 {
		delete(was, "running "+strconv.Itoa(r.p.Old.PID))
	}
	if r.p.Old != nil && r.p.Old.Kind == hopsfind.SystemService && r.p.Old.PID == 0 { // it starts with the computer
		for _, m := range []map[string]string{was, now} {
			delete(m, "running "+ourService)
			delete(m, "service "+ourService)
		}
	}
	if d := difference(now, was, true); d != "" {
		r.t.Errorf("%s: not as before: %s\n%s", what, d, r.out.Text)
	}
}
