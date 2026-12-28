//go:build !windows

package selfinstall

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// macSys is a Mac, where launchd has the services: each is one of its jobs. Whatever could change something outside the folders it is
// given goes through a field, which the tests replace. So all of this is tested on any computer, and only sys_darwin.go isn't.
//
// launchd reads the file of a job at "bootstrap", which starts it too, and forgets it at "bootout", which stops it. Whether a job may
// start at all is apart from that: "disable" keeps it from starting with the computer, and from a bootstrap, and leaves one that runs alone.
type macSys struct {
	tools
	layout  Layout
	look    func() (hopsfind.Result, error) // every HOPS that is running, and what starts it. It takes some seconds
	process func(pid int) (process, error)
	chown   owning
	health  func(host string, port int) (Health, error)
	now     func() time.Time
	sleep   func(time.Duration)

	files   map[string]string // the file of a job that was stopped, by its name, to start it again
	logFrom int64             // how long HOPS's log was before HOPS was started
	madeLog bool              // it wasn't there
}

// newMacSys is this Mac, with everything in l's places. search finds the HOPSes on it.
func newMacSys(l Layout, search hopsfind.Search, note func(string)) *macSys {
	return &macSys{tools: theTools(note), layout: l, look: func() (hopsfind.Result, error) { return lookOnMac(search) },
		process: openProcess, chown: (*os.Root).Lchown, health: askHealth, now: time.Now, sleep: time.Sleep, files: map[string]string{}}
}

func (s *macSys) Root() bool            { return os.Geteuid() == 0 }
func (s *macSys) Sudo() bool            { return true } // it is part of macOS
func (s *macSys) Now() time.Time        { return s.now() }
func (s *macSys) Sleep(d time.Duration) { s.sleep(d) }

func (s *macSys) Health(host string, port int) (Health, error) { return s.health(host, port) }

// ask is use, for tools that say what went wrong in their answer as well as on their error output.
func (s *macSys) ask(limit time.Duration, name string, args ...string) (string, error) {
	out, err := s.use(limit, name, args...)
	if tool := (*toolError)(nil); errors.As(err, &tool) {
		tool.said = strings.TrimPrefix(cmp.Or(tool.said, strings.Join(strings.Fields(out), " ")), "Bad request. ")
	}
	return out, err
}

// unexpected is an answer that can't be read. It is never taken for "no".
func unexpected(what, tool, answer string) error {
	return &problem{"couldn't " + what + ": the answer of " + tool + " was " + named(strings.TrimSpace(answer)), fs.ErrInvalid}
}

// macOwnAddress is this computer's address on its network: the one it would use to reach another. dial is net.Dial, which for UDP only
// picks the way there and sends nothing. "" when there is none.
func macOwnAddress(dial func(network, address string) (net.Conn, error)) string {
	c, err := dial("udp4", "192.0.2.1:9") // an address that is nobody's
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }() // nothing was sent
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP.IsGlobalUnicast() {
		return a.IP.String()
	}
	return ""
}

// ---- launchd's jobs ----

func jobAt(service string) string { return "system/" + service }

// job is what launchd says of a job now, nil when it hasn't got it: it isn't started, or was stopped.
func (s *macSys) job(service string) (map[string]string, error) {
	what := "find out whether the service " + named(service) + " is running"
	out, err := s.ask(askLimit, "launchctl", "print", jobAt(service))
	if tool := (*toolError)(nil); errors.As(err, &tool) && hopsfind.NotLoaded([]byte(tool.said)) {
		return nil, nil
	}
	if err != nil {
		return nil, failed(what, err)
	}
	now, err := hopsfind.JobNow([]byte(out))
	if err != nil {
		return nil, unexpected(what, "launchctl", out)
	}
	if pid := now["pid"]; pid == "" && now["state"] != "running" {
		return now, nil
	} else if n, err := strconv.Atoi(pid); err != nil || n <= 0 {
		return nil, unexpected(what, "launchctl", out)
	}
	return now, nil
}

// processOf is the number of a job's program, 0 when it doesn't run.
func processOf(job map[string]string) int {
	pid, _ := strconv.Atoi(job["pid"]) // job has seen to it that it is one
	return pid
}

func (s *macSys) Running(service string) (bool, error) {
	now, err := s.job(service)
	return now["state"] == "running", err
}

// isOff: launchd may not start a job. One that nobody turned off or on isn't.
func (s *macSys) isOff(service string) (bool, error) {
	what := "find out whether the service " + named(service) + " is turned off"
	out, err := s.ask(askLimit, "launchctl", "print-disabled", "system")
	if err != nil {
		return false, failed(what, err)
	}
	off, err := hopsfind.TurnedOff([]byte(out))
	if err != nil {
		return false, unexpected(what, "launchctl", out)
	}
	return off[service], nil
}

func (s *macSys) SetBoot(service string, on bool) error {
	what, verb, still := "stop the service "+named(service)+" from starting with the computer", "disable", "on"
	if on {
		what, verb, still = "make the service "+named(service)+" start with the computer", "enable", "off"
	}
	if _, err := s.ask(askLimit, "launchctl", verb, jobAt(service)); err != nil {
		return failed(what, err)
	}
	off, err := s.isOff(service)
	if err != nil {
		return err
	}
	if off == on {
		return &problem{"couldn't " + what + ": launchctl did as it was asked, but still says that it is turned " + still, fs.ErrInvalid}
	}
	return nil
}

// loadTries is how often launchd is asked to take a job: for a moment after it let go of one it refuses the same again.
const loadTries = 5

func (s *macSys) Start(service string) error {
	file := cmp.Or(s.files[service], inFolderOf(s.layout.Unit(), service+".plist"))
	if service == s.layout.Service() {
		file = s.layout.Unit()
		if err := s.readyLog(); err != nil {
			return err
		}
	}
	off, err := s.isOff(service)
	if err != nil {
		return err
	}
	if !off {
		return s.load(service, file)
	}
	// It may be started now, and still not with the computer: when everything is put back, that comes last.
	if err := s.SetBoot(service, true); err != nil {
		return err
	}
	err = s.load(service, file)
	again := s.SetBoot(service, false)
	if err != nil && again != nil {
		return also(err, again)
	}
	return cmp.Or(err, again)
}

// load has launchd take a job, and start it.
func (s *macSys) load(service, file string) error {
	what := "start the service " + named(service)
	for try := 1; ; try++ {
		now, err := s.job(service)
		if err != nil {
			return err
		}
		if now != nil {
			break
		}
		if _, err = s.ask(changeLimit, "launchctl", "bootstrap", "system", file); err == nil {
			break
		}
		if try == loadTries {
			return failed(what, err)
		}
		s.sleep(time.Second)
	}
	now, err := s.job(service)
	if err != nil || processOf(now) != 0 {
		return err
	}
	if _, err := s.ask(changeLimit, "launchctl", "kickstart", jobAt(service)); err != nil { // one whose file doesn't say that it starts at once
		if now, _ := s.job(service); processOf(now) == 0 {
			return failed(what, err)
		}
	}
	return nil
}

// stillLoaded is a job that launchd was told to stop, and still has. pid is its program, 0 if that isn't running.
type stillLoaded struct {
	service string
	pid     int
}

func (e *stillLoaded) Error() string {
	return "couldn't stop the service " + named(e.service) + ": launchd was asked to, but still has it"
}

// unload stops a job, and waits until its program has ended: launchctl doesn't.
func (s *macSys) unload(service string) error {
	now, err := s.job(service)
	if err != nil || now == nil {
		return err
	}
	pid := processOf(now)
	_, refused := s.ask(changeLimit, "launchctl", "bootout", jobAt(service))
	for until := s.now().Add(endLimit); ; s.sleep(time.Second) {
		if now, err = s.job(service); err != nil {
			return err
		}
		if now == nil {
			if ended, err := s.ended(pid); err != nil || ended {
				return err
			}
		} else if refused != nil && !strings.Contains(refused.Error(), "in progress") { // which is how it says that the job is ending
			return failed("stop the service "+named(service), refused)
		}
		if !s.now().Before(until) {
			return &stillLoaded{service, pid}
		}
	}
}

// MoveUnit and WriteUnit have launchd let go of HOPS's own job first: what it has read of a file that isn't there any more would stay.
func (s *macSys) MoveUnit(from, to string) error {
	if err := s.unload(s.layout.Service()); err != nil {
		return err
	}
	return moveUnitFiles(from, to)
}

func (s *macSys) WriteUnit(text string) error {
	if err := oursToReplace(s.layout.Unit()); err != nil {
		return err
	}
	if err := s.unload(s.layout.Service()); err != nil {
		return err
	}
	// The next start of the Mac starts every job in that folder that isn't turned off. This one waits until all of HOPS is there.
	if err := s.SetBoot(s.layout.Service(), false); err != nil {
		return err
	}
	if err := s.readyLog(); err != nil { // which that file names
		return err
	}
	return writeUnitFile(s.layout.Unit(), text)
}

func (s *macSys) UnitHere() (UnitOptions, error) {
	_, err := s.itsAccount()
	return UnitOptions{}, err
}

// Label: a Mac has nothing like SELinux's labels.
func (s *macSys) Label(path string) error {
	there, err := exists(path)
	if err == nil && !there {
		err = couldnt("find", path, fs.ErrNotExist)
	}
	return err
}

// ---- stopping and starting the old one ----

// lookOnMac finds the running HOPSes. hopsfind only has a line for a list of programs that couldn't be made, which here is an error: nobody
// could see then whether a HOPS uses the data.
func lookOnMac(search hopsfind.Search) (hopsfind.Result, error) {
	running := search.Running
	var failed error
	search.Running = func() ([]hopsfind.Proc, []string, error) {
		list, unread, err := running()
		if failed = err; err == nil && len(list) == 0 {
			failed = errors.New("the list came back empty")
		}
		return list, unread, err
	}
	res := search.Installs("")
	if failed != nil {
		return res, couldntDo("look at the running programs", failed)
	}
	res.Installs = slices.DeleteFunc(res.Installs, func(in hopsfind.Install) bool { return in.PID == 0 })
	return res, nil
}

func (s *macSys) Stop(old hopsfind.Install) error {
	if err := refuseStop(Mac, old, nil); err != nil {
		return err
	}
	before, err := s.look()
	if err != nil {
		return err
	}
	if err := refuseStop(Mac, old, before.Installs); err != nil {
		return err
	}
	if old.Kind == hopsfind.SystemService {
		s.remember(old)
		err = s.unload(old.Service)
		if still := (*stillLoaded)(nil); errors.As(err, &still) && still.pid != 0 {
			old.PID = still.pid
			return &StillRunning{On: Mac, HOPS: old}
		}
	} else if old.PID != 0 {
		err = s.end(old, before.Installs)
	}
	if err != nil {
		return err
	}
	return s.staysStopped(old, before)
}

func (s *macSys) remember(old hopsfind.Install) {
	if old.File != "" {
		s.files[old.Service] = old.File
	}
}

// staysStopped sees that after a while no HOPS uses the old one's data folder. Only then: looking takes a Mac too long to do it all the time.
func (s *macSys) staysStopped(old hopsfind.Install, before hopsfind.Result) error {
	s.sleep(watchFor)
	res, err := s.look()
	if err != nil {
		return err
	}
	for _, in := range res.Installs {
		if uses, unsure := usesData(in, old.DataDir); uses {
			return &StillRunning{On: Mac, HOPS: in, Again: true, Unsure: unsure}
		}
	}
	for _, line := range res.Blocked { // the ones from before were said when HOPS was looked for
		if !slices.Contains(before.Blocked, line) {
			return &problem{"couldn't make sure that HOPS stays stopped: " + line, fs.ErrPermission}
		}
	}
	return nil
}

// ended: no program has this number, or it is 0.
func (s *macSys) ended(pid int) (bool, error) {
	if pid == 0 {
		return true, nil
	}
	p, err := s.process(pid)
	if err == nil {
		err = p.Signal(syscall.Signal(0)) // which does nothing, but looks
		_ = p.Release()
	}
	if errors.Is(err, os.ErrProcessDone) {
		return true, nil
	}
	if err != nil {
		return false, couldntDo("find out whether process "+strconv.Itoa(pid)+" has ended", err)
	}
	return false, nil
}

// end asks a HOPS that was started by hand to end, and waits until it has. running is what was just seen to run: only the same HOPS gets
// the signal, and not another program that has its number now.
func (s *macSys) end(old hopsfind.Install, running []hopsfind.Install) error {
	number := "process " + strconv.Itoa(old.PID)
	if !slices.ContainsFunc(running, func(in hopsfind.Install) bool {
		return in.PID == old.PID && in.Kind == hopsfind.ByHand && in.StartedBy == "" && sameData(in.DataDir, old.DataDir)
	}) {
		if ended, err := s.ended(old.PID); err != nil || ended {
			return err
		}
		return &problem{number + " isn't the HOPS that was found any more: that has ended, and another program has its number now, which was left alone. " +
			"Run this command again, so that it looks for HOPS afresh", os.ErrProcessDone}
	}
	p, err := s.process(old.PID)
	if err == nil {
		err = p.Signal(syscall.SIGTERM)
		_ = p.Release()
	}
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return couldntDo("stop HOPS ("+number+")", err)
	}
	for until := s.now().Add(endLimit); ; s.sleep(time.Second) {
		if ended, err := s.ended(old.PID); err != nil || ended {
			return err
		}
		if !s.now().Before(until) {
			return &StillRunning{On: Mac, HOPS: old}
		}
	}
}

func (s *macSys) StartOld(old hopsfind.Install) (bool, error) {
	if err := stoppable(old); err != nil {
		return false, err
	}
	if old.Kind == hopsfind.ByHand {
		return true, nil
	}
	s.remember(old)
	return false, s.Start(old.Service)
}

// ---- HOPS's log ----

// readyLog makes the file that HOPS writes its log in, unless it is there: launchd opens it for HOPS, but its folder is root's.
func (s *macSys) readyLog() error {
	a, err := s.itsAccount()
	if err != nil {
		return err
	}
	file := s.layout.ServiceLog()
	if err := makeLogFolder(filepath.Dir(file)); err != nil {
		return couldnt("make the folder", filepath.Dir(file), err)
	}
	folder, err := os.OpenRoot(filepath.Dir(file)) // no link leads out of it
	if err != nil {
		return couldnt("open the folder", filepath.Dir(file), err)
	}
	defer func() { _ = folder.Close() }() // it was only looked in
	name := filepath.Base(file)
	info, err := folder.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		s.madeLog = true
	}
	if err == nil && !info.Mode().IsRegular() {
		return &problem{"HOPS can't write its log in " + named(file) + ": that isn't a file", fs.ErrExist}
	}
	f, err := folder.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return couldnt("make the file", file, err)
	}
	if info, err = f.Stat(); err == nil {
		s.logFrom = info.Size()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return couldnt("make the file", file, err)
	}
	if err := folder.Chmod(name, 0o640); err != nil {
		return couldnt("set the permissions of", file, err)
	}
	if err := s.chown(folder, name, a.uid, a.gid); err != nil {
		return couldnt("set the owner of", file, err)
	}
	return nil
}

func (s *macSys) Log(service string, _ time.Time) string {
	return s.jobNow(service) + "\n\n" + s.wrote(service)
}

// jobNow is how launchd says that a job is, in its own words.
func (s *macSys) jobNow(service string) string {
	now, err := s.job(service)
	switch {
	case err != nil:
		return "(" + err.Error() + ")"
	case now == nil:
		return "(launchd hasn't got the service " + named(service) + " now)"
	}
	said := service
	for _, key := range []string{"state", "pid", "runs", "last exit code"} {
		if now[key] != "" {
			said += "\n  " + key + " = " + now[key]
		}
	}
	return said
}

// wrote is the end of what HOPS wrote in its log since it was started.
func (s *macSys) wrote(service string) string {
	file := s.layout.ServiceLog()
	if service != s.layout.Service() {
		return "(where the service " + named(service) + " writes its log isn't known)"
	}
	f, err := os.Open(file) // #nosec G304 -- HOPS's own log, only read
	if err != nil {
		return "(" + couldnt("read", file, err).Error() + ")"
	}
	defer func() { _ = f.Close() }() // it was only read
	info, err := f.Stat()
	from := s.logFrom
	if err == nil {
		if from > info.Size() { // HOPS has emptied it since, as it was long
			from = 0
		}
		from = max(from, info.Size()-mostOfLog)
	}
	b, err := io.ReadAll(io.NewSectionReader(f, from, mostOfLog))
	if err != nil {
		return "(" + couldnt("read", file, err).Error() + ")"
	}
	out := strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
	if out == "" {
		return "(HOPS wrote nothing in its log, " + named(file) + ")"
	}
	if lines := strings.Split(out, "\n"); from > s.logFrom || len(lines) > logLines {
		return "(only the end)\n" + strings.Join(lines[max(0, len(lines)-logLines):], "\n")
	}
	return out
}

// ---- the account ----

// macAccount is what the Mac knows of the account _hops: what isn't known is "", or -1 for a number.
type macAccount struct {
	uid, gid    int
	shell, home string
}

// The numbers of accounts of the system's own that this command picks from. The Mac shows people from firstMacPerson on, in its sign-in window.
const (
	firstOwnNumber = 300
	firstMacPerson = 500
)

// person: the account looks like one that somebody signs in with, by its number or its shell.
func (a *macAccount) person() bool {
	shell := filepath.Base(a.shell)
	return a.uid >= firstMacPerson || a.shell != "" && shell != "false" && shell != "nologin"
}

// whole: HOPS can run as it. One that isn't was being made when the power went.
func (a *macAccount) whole() bool { return a.uid >= 0 && a.gid >= 0 && a.shell != "" && a.home != "" }

// record is what the Mac's own list of accounts and groups has under a name, nil when it isn't there.
func (s *macSys) record(what, at string, keys ...string) (map[string]string, error) {
	out, err := s.ask(askLimit, "dscl", append([]string{".", "-read", at}, keys...)...)
	if tool := (*toolError)(nil); errors.As(err, &tool) && strings.Contains(tool.said, "eDSRecordNotFound") {
		return nil, nil
	}
	if err != nil {
		return nil, failed(what, err)
	}
	has, read := map[string]string{}, false
	for line := range strings.Lines(out) { // "UniqueID: 400", or "No such key: UserShell"
		key, value, _ := strings.Cut(line, ":")
		if read = read || key == "No such key"; slices.Contains(keys, key) {
			has[key] = strings.TrimSpace(value)
		}
	}
	if len(has) == 0 && !read {
		return nil, unexpected(what, "dscl", out)
	}
	return has, nil
}

func (s *macSys) userAt() string  { return "/Users/" + s.layout.Account() }
func (s *macSys) groupAt() string { return "/Groups/" + s.layout.Account() }

// number is a value that has to be one, -1 when it isn't there.
func number(what, value string) (int, error) {
	if value == "" {
		return -1, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return -1, unexpected(what, "dscl", value)
	}
	return n, nil
}

// account is nil when there is none.
func (s *macSys) account() (*macAccount, error) {
	what := "look for the account " + named(s.layout.Account())
	has, err := s.record(what, s.userAt(), "UniqueID", "PrimaryGroupID", "UserShell", "NFSHomeDirectory")
	if err != nil || has == nil {
		return nil, err
	}
	a := &macAccount{shell: has["UserShell"], home: has["NFSHomeDirectory"]}
	if a.uid, err = number(what, has["UniqueID"]); err != nil {
		return nil, err
	}
	if a.gid, err = number(what, has["PrimaryGroupID"]); err != nil {
		return nil, err
	}
	return a, nil
}

// itsAccount is the account that HOPS runs as, when a file can be given to it: to a chown, a number that isn't known is "leave it".
func (s *macSys) itsAccount() (*macAccount, error) {
	a, err := s.account()
	if err != nil {
		return nil, err
	}
	name := named(s.layout.Account())
	if a == nil {
		return nil, &problem{"there is no account " + name + " on this computer", fs.ErrNotExist}
	}
	if a.uid < 0 || a.gid < 0 {
		return nil, &problem{"the account " + name + " on this computer isn't complete: it has no number, or no group", fs.ErrInvalid}
	}
	return a, nil
}

// macGroup is a group of the Mac's.
type macGroup struct {
	id      int // -1 when it has none
	members string
}

// group is the group _hops, nil when there is none.
func (s *macSys) group() (*macGroup, error) {
	what := "look for the group " + named(s.layout.Account())
	has, err := s.record(what, s.groupAt(), "PrimaryGroupID", "GroupMembership")
	if err != nil || has == nil {
		return nil, err
	}
	id, err := number(what, has["PrimaryGroupID"])
	return &macGroup{id, has["GroupMembership"]}, err
}

// all is 1 value of every account, or of every group.
func (s *macSys) all(what, at, key string) (map[string]string, error) {
	out, err := s.ask(askLimit, "dscl", ".", "-list", at, key)
	if err != nil {
		return nil, failed(what, err)
	}
	has := map[string]string{}
	for line := range strings.Lines(out) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		has[name] = strings.TrimSpace(value)
	}
	if len(has) == 0 {
		return nil, unexpected(what, "dscl", out)
	}
	return has, nil
}

func (s *macSys) Homes() ([]string, error) {
	const what = "look for the home folders of this computer's accounts"
	numbers, err := s.all(what, "/Users", "UniqueID")
	if err != nil {
		return nil, err
	}
	folders, err := s.all(what, "/Users", "NFSHomeDirectory")
	if err != nil {
		return nil, err
	}
	var homes []string
	for name, id := range numbers {
		n, err := strconv.Atoi(id)
		if err != nil || n != 0 && n < firstMacPerson {
			continue
		}
		for _, home := range strings.Split(strings.ReplaceAll(folders[name], " /", "\n/"), "\n") { // root has 2
			if filepath.IsAbs(home) {
				homes = append(homes, home)
			}
		}
	}
	if len(homes) == 0 {
		return nil, &problem{"couldn't " + what + ": there is none in this computer's answer", fs.ErrInvalid}
	}
	slices.Sort(homes)
	return homes, nil
}

// freeNumber is one that no account and no group has.
func (s *macSys) freeNumber(what string) (int, error) {
	taken := map[string]bool{}
	for at, key := range map[string]string{"/Users": "UniqueID", "/Groups": "PrimaryGroupID"} {
		all, err := s.all(what, at, key)
		if err != nil {
			return 0, err
		}
		for _, n := range all {
			taken[n] = true
		}
	}
	for n := firstOwnNumber; n < firstMacPerson; n++ {
		if !taken[strconv.Itoa(n)] {
			return n, nil
		}
	}
	return 0, &problem{"couldn't " + what + ": this Mac has no number left for it between " + strconv.Itoa(firstOwnNumber) + " and " + strconv.Itoa(firstMacPerson-1), fs.ErrExist}
}

func (s *macSys) Account() (made Made, warning string, err error) {
	name := named(s.layout.Account())
	a, err := s.account()
	if err != nil {
		return Made{}, "", err
	}
	if a != nil && a.person() {
		return Made{}, "The account " + name + " was already on this computer, and it looks like one that a person signs in with (its number is " +
			strconv.Itoa(a.uid) + " and its shell is " + named(a.shell) + "). HOPS will run as that account, so whoever signs in with it can read and change HOPS's data. If that is all right, there is nothing to do.", nil
	}
	if a != nil && a.whole() {
		return Made{}, "", nil
	}
	g, err := s.group()
	if err != nil {
		return Made{}, "", err
	}
	what := "make the account " + name + " that HOPS runs as"
	// A cut can have left the group, with a number of this command's and nobody in it. Whoever is in another could read HOPS's data.
	if a == nil && g != nil && (g.members != "" || g.id < firstOwnNumber || g.id >= firstMacPerson) {
		return Made{}, "", &problem{"couldn't " + what + ": this computer has no such account, but it does have the group " + name +
			", and HOPS needs that name for a group of its own. If nothing uses that group, type " +
			string(sudo("dseditgroup", "-o", "delete", s.layout.Account())) + " to remove it, then run this command again", fs.ErrExist}
	}
	made, err = s.makeAccount(what, a, g)
	if err != nil {
		return made, "", err
	}
	if a, err = s.account(); err == nil && (a == nil || !a.whole()) {
		err = &problem{"the account " + name + " was made, but this computer doesn't know it", fs.ErrNotExist}
	}
	return made, "", err
}

// makeAccount makes the group and the account, or what isn't there of them: no home folder, no way to sign in, and in no list of people.
// There is no 1 command for it, so after an error a part may be there.
func (s *macSys) makeAccount(what string, a *macAccount, g *macGroup) (made Made, err error) {
	id := -1
	if a != nil {
		id = max(a.uid, a.gid)
	}
	if id < 0 && g != nil {
		id = g.id
	}
	if id < 0 {
		if id, err = s.freeNumber(what); err != nil {
			return Made{}, err
		}
	}
	do := func(tool string, args ...string) error {
		if _, err := s.ask(askLimit, tool, args...); err != nil {
			return failed(what, err)
		}
		return nil
	}
	if g == nil {
		made.Group = true
		if err := do("dseditgroup", "-o", "create", "-i", strconv.Itoa(id), s.layout.Account()); err != nil {
			return made, err
		}
	}
	if a == nil {
		made.Account = true
		if err := do("dscl", ".", "-create", s.userAt()); err != nil {
			return made, err
		}
	}
	for _, one := range [][2]string{{"IsHidden", "1"}, {"RealName", "HOPS"}, {"Password", "*"}, {"UserShell", "/usr/bin/false"}, {"PrimaryGroupID", strconv.Itoa(id)},
		{"UniqueID", strconv.Itoa(id)}, {"NFSHomeDirectory", "/var/empty"}} {
		if err := do("dscl", ".", "-create", s.userAt(), one[0], one[1]); err != nil {
			return made, err
		}
	}
	return made, nil
}

func (s *macSys) RemoveAccount(made Made) error {
	name := named(s.layout.Account())
	if made.Account {
		a, err := s.account()
		if err != nil {
			return err
		}
		if a != nil && a.person() {
			return &problem{"the account " + name + " wasn't removed: it looks like one that a person signs in with", fs.ErrPermission}
		}
		if s.madeLog { // it was that account's, and only this run wrote in it
			if err := do.RemoveAll(s.layout.ServiceLog()); err != nil {
				return couldnt("remove", s.layout.ServiceLog(), err)
			}
			s.madeLog = false
		}
		if a != nil {
			if _, err := s.ask(askLimit, "dscl", ".", "-delete", s.userAt()); err != nil {
				return failed("remove the account "+name, err)
			}
		}
	}
	if !made.Group {
		return nil
	}
	g, err := s.group()
	if err != nil || g == nil {
		return err
	}
	if _, err := s.ask(askLimit, "dseditgroup", "-o", "delete", s.layout.Account()); err != nil {
		return failed("remove the group "+name, err)
	}
	return nil
}

func (s *macSys) Own(dir string) error {
	a, err := s.itsAccount()
	if err != nil {
		return err
	}
	return s.chown.toAccount(dir, a.uid, a.gid, inPlaceAsItIs)
}

func (s *macSys) Private(dir string) error                      { return s.chown.toRoot(dir) }
func (s *macSys) Owners(dir string, alone bool) (Owners, error) { return ownersOf(dir, alone) }
func (s *macSys) GiveBack(dir string, was Owners) error {
	return s.chown.giveBack(dir, was, inPlaceAsItIs)
}

// inPlaceAsItIs: a folder needs nothing for the place that it is in.
func inPlaceAsItIs(string) error { return nil }

// ---- the port ----

// macListener is a program that listens on a port.
type macListener struct {
	pid  int
	name string
}

func (s *macSys) listeners(port int) ([]macListener, error) {
	what := "find out what uses port " + strconv.Itoa(port)
	out, err := s.ask(askLimit, "lsof", "-w", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpc")
	var all []macListener
	for line := range strings.Lines(out) { // p and a number for each program, then c and its name
		value := strings.TrimSpace(line[1:])
		switch line[0] {
		case 'p':
			pid, bad := strconv.Atoi(value)
			if bad != nil {
				return nil, unexpected(what, "lsof", out)
			}
			all = append(all, macListener{pid: pid})
		case 'c':
			if len(all) > 0 {
				all[len(all)-1].name = value
			}
		}
	}
	tool := (*toolError)(nil)
	switch {
	case len(all) > 0:
		return all, nil
	case errors.As(err, &tool) && tool.code == 1 && tool.said == "": // its way to say that there is none
		return nil, nil
	case err != nil:
		return nil, failed(what, err)
	case strings.TrimSpace(out) != "":
		return nil, unexpected(what, "lsof", out)
	}
	return nil, nil
}

func (s *macSys) PortHolder(port int) (string, error) {
	all, err := s.listeners(port)
	if err != nil || len(all) == 0 {
		return "", err
	}
	name := "a program that couldn't be told"
	if all[0].name != "" {
		name = named(all[0].name)
	}
	return name + " (process " + strconv.Itoa(all[0].pid) + ")", nil
}

func (s *macSys) Holds(pid, port int) (bool, error) {
	all, err := s.listeners(port)
	return slices.ContainsFunc(all, func(l macListener) bool { return l.pid == pid }), err
}

// Listens goes by the job's own program: a HOPS that a script of a job starts isn't one that this command stops or starts.
func (s *macSys) Listens(service string, port int) (bool, error) {
	now, err := s.job(service)
	if err != nil {
		return false, err
	}
	if pid := processOf(now); pid != 0 {
		return s.Holds(pid, port)
	}
	return false, nil
}
