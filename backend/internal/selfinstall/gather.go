package selfinstall

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Gather finds out everything that Decide goes by, and changes nothing. s.Exe is this program, and self its version. What
// can't be found out is absent from the facts, with the reason in Unknown; it is an error only when nothing could be decided
// without it, or when a HOPS is busy with something that mustn't be stopped halfway. HasTerminal is the caller's to say.
func Gather(sys Sys, s hopsfind.Search, l Layout, o Options, self string) (Facts, error) {
	f := Facts{Layout: l, Self: self, Versions: map[string]string{}, HasDatabase: map[string]bool{}, Real: map[string]string{}, Sizes: map[string]Tree{},
		Unfit: map[string]error{}, Units: map[string]string{}, Free: map[string]int64{}, Disks: map[string]string{}, Fixed: map[string]bool{},
		Ports: map[string]int{}, PortHolder: map[string]string{}, PortHOPS: map[string]int{}, NoVersion: map[string]string{}, NoPort: map[string]string{}, NoRoom: map[string]string{}}
	info, err := os.Stat(s.Exe)
	if err != nil {
		return f, couldnt("look at this program", s.Exe, err)
	}
	f.SelfSize = info.Size()
	g := &gatherer{Facts: &f, sys: sys, search: s, upToDate: map[string]bool{}}
	f.Found = s.Installs(o.From)
	g.folders(o.From)
	g.homes()
	if f.ProgramThere, err = exists(l.Program()); err != nil {
		return f, err
	}
	if err := g.services(); err != nil {
		return f, err
	}
	if err := g.ports(); err != nil {
		return f, err
	}
	g.disks()
	return f, nil
}

// gatherer is one Gather under way.
type gatherer struct {
	*Facts
	sys      Sys
	search   hopsfind.Search
	data     []string        // every data folder there is something to say of
	upToDate map[string]bool // those with their data in today's form, which this version doesn't have to change
}

// unknown notes why something couldn't be found out.
func (g *gatherer) unknown(err error) {
	if text := err.Error(); !slices.Contains(g.Unknown, text) {
		g.Unknown = append(g.Unknown, text)
	}
}

// ---- the data folders ----

func (g *gatherer) folders(from string) {
	standard := g.Layout.Data()
	g.data = []string{standard}
	for _, in := range g.Found.Installs {
		g.data = append(g.data, in.DataDir)
	}
	if from != "" {
		g.data = append(g.data, from)
	}
	slices.Sort(g.data)
	g.data = slices.DeleteFunc(slices.Compact(g.data), func(dir string) bool { return dir == "" })
	for _, dir := range g.data {
		g.folder(dir)
	}
	if size, ok := g.Sizes[standard]; ok {
		if in, err := contents(standard); err != nil {
			g.Unfit[standard] = couldnt("read the folder", standard, err)
		} else if len(in) > 0 {
			g.DataInPlace = &size
		}
	}
}

// homes finds out where people have more than HOPS's data.
func (g *gatherer) homes() {
	homes, err := g.sys.Homes()
	if err != nil {
		g.unknown(err)
		return
	}
	for _, home := range homes {
		if real, err := filepath.EvalSymlinks(home); err == nil { // most often, one that isn't there
			home = real
		}
		g.Homes = append(g.Homes, home)
	}
}

// folder finds out what a data folder holds.
func (g *gatherer) folder(dir string) {
	if !g.real(dir) {
		switch there, err := exists(dir); {
		case err != nil:
			g.Unfit[dir] = err
		case there:
			g.Unfit[dir] = &problem{named(dir) + " is a link to a folder that isn't there", fs.ErrNotExist}
		default:
			g.HasDatabase[dir] = false
		}
		return
	}
	size, err := Measure(dir)
	if err != nil {
		g.Unfit[dir] = err
	} else {
		g.Sizes[dir] = size
	}
	if errors.Is(err, ErrUnfinished) || errors.Is(err, fs.ErrInvalid) {
		return // what is in it now says nothing
	}
	g.hasDatabase(dir)
}

// real finds the folder that dir really is. false: that isn't there.
func (g *gatherer) real(dir string) bool {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		g.unknown(couldnt("find out where this folder really is:", dir, err))
		return true // what is wrong with it is seen when it is read
	}
	g.Real[dir] = real
	return true
}

func (g *gatherer) hasDatabase(dir string) {
	there, err := exists(filepath.Join(dir, database))
	if err != nil {
		g.unknown(err)
		if g.Unfit[dir] == nil {
			g.Unfit[dir] = err
		}
		return
	}
	g.HasDatabase[dir] = there
}

// ---- the service hops, and the files of the others ----

func (g *gatherer) services() error {
	if g.Layout.On != Linux {
		return g.ownService()
	}
	if g.search.Systemctl == nil {
		return ErrNoSystemd
	}
	for _, in := range g.Found.Installs {
		if in.Kind == hopsfind.SystemService {
			g.unit(in.Service)
		}
	}
	const asking = "find out whether this computer has a service hops"
	out, err := g.search.Systemctl("show", "--property=LoadState", "--property=ActiveState", "--property=UnitFileState", "--property=FragmentPath", "--", serviceFile)
	if err != nil {
		return &problem{"couldn't " + asking + ": " + why(err), err}
	}
	said := map[string]string{}
	for line := range strings.Lines(string(out)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		said[name] = value
	}
	if said["LoadState"] == "" || said["ActiveState"] == "" {
		return &problem{"couldn't " + asking + ": systemd's answer was " + named(strings.TrimSpace(string(out))), fs.ErrInvalid}
	}
	inItsPlace, err := exists(g.Layout.Unit())
	if err != nil {
		return err
	}
	if !inItsPlace && said["LoadState"] == "not-found" {
		return nil
	}
	g.unit(serviceFile)
	boot := strings.HasPrefix(said["UnitFileState"], "enabled")
	if !inItsPlace { // the usual folder comes before the others, so a file, or a link, in it is the one that counts
		g.UnitElsewhere = &UnitElsewhere{File: cmp.Or(said["FragmentPath"], g.unitFile()), Boot: boot}
	}
	if g.isHOPSs(serviceFile) {
		return nil
	}
	g.OtherService = &OtherService{On: boot || !slices.Contains([]string{"inactive", "failed"}, said["ActiveState"])}
	for _, l := range readUnitLines(g.Units[serviceFile]) {
		if l.key == "ExecStart" {
			g.OtherService.Starts = l.value
		}
	}
	return nil
}

// ownService is services for a Mac and Windows: there, only the file of HOPS's own service says something.
func (g *gatherer) ownService() error {
	service := g.Layout.Service()
	text, there, err := readUnit(g.Layout.Unit())
	if err != nil || !there {
		return err
	}
	g.Units[service] = text
	if g.isHOPSs(service) {
		return nil
	}
	if windows, ok := g.sys.(interface {
		hasService(service string) (bool, error)
	}); ok { // there, the file is only HOPS's own note
		if there, err := windows.hasService(service); err != nil {
			return err
		} else if !there {
			g.OtherService = &OtherService{FileOnly: true}
			return nil
		}
	}
	runs, err := g.sys.Running(service)
	if err != nil {
		return err
	}
	// One that HOPS didn't write may start with the computer, which its file doesn't say.
	g.OtherService = &OtherService{On: runs || !isInstallers(text)}
	return nil
}

// isHOPSs reports whether a service starts a HOPS that was found, or one whose program is gone.
func (g *gatherer) isHOPSs(service string) bool {
	return slices.ContainsFunc(g.Found.Installs, func(in hopsfind.Install) bool {
		return in.Kind == hopsfind.SystemService && in.Service == service || in.StartedBy == service && !in.StartedByUserService
	}) || slices.ContainsFunc(g.Found.Looked, func(line string) bool {
		return g.Layout.aboutService(line) && strings.Contains(line, programNotThere)
	})
}

func (g *gatherer) unit(service string) {
	if _, known := g.Units[service]; known {
		return
	}
	text, err := g.search.Systemctl("cat", "--", service)
	if err != nil {
		g.unknown(&problem{"couldn't read the service " + named(service) + ": " + why(err), err})
		return
	}
	g.Units[service] = string(text)
}

// unitFile is the file of the service hops, for a systemd that doesn't say which.
func (g *gatherer) unitFile() string {
	for _, dir := range g.search.UnitDirs {
		if file := filepath.Join(dir, serviceFile); isThere(file) {
			return file
		}
	}
	return ""
}

// ---- ports and versions ----

func (g *gatherer) ports() error {
	for _, dir := range g.data {
		if !g.HasDatabase[dir] {
			continue
		}
		port, now, err := savedPort(dir)
		if err != nil {
			g.NoPort[dir] = "Its settings couldn't be read: " + why(err) + "."
			g.unknown(&problem{"couldn't find out which port the HOPS with its data in " + named(dir) + " is set to: " + why(err), err})
		} else {
			g.Ports[dir], g.upToDate[dir] = port, now
		}
		var its []hopsfind.Install
		for _, in := range g.Found.Installs {
			if in.DataDir == dir && in.PID != 0 {
				its = append(its, in)
			}
		}
		has := false // its own HOPS has the port it is set to
		for _, in := range its {
			held, err := g.version(in)
			if err != nil {
				return err
			}
			has = has || slices.Contains(held, port)
		}
		if g.Ports[dir] == 0 || has {
			continue
		}
		if err := g.holder(dir, port); err != nil {
			return err
		}
	}
	for _, in := range g.Found.Installs {
		g.unheard(in)
	}
	return g.holder("", newHOPSPort)
}

func (g *gatherer) holder(dir string, port int) error {
	holder, err := g.sys.PortHolder(port)
	if err != nil {
		return err
	}
	if holder == "" {
		return nil
	}
	g.PortHolder[dir] = holder
	for _, in := range g.Found.Installs {
		if dir == "" || in.PID == 0 || in.Kind == hopsfind.InContainer {
			continue
		}
		if its, err := g.sys.Holds(in.PID, port); err != nil {
			g.unknown(err)
		} else if its {
			g.PortHOPS[dir] = in.PID
		}
	}
	return nil
}

// portsOf is where the HOPS with its data in dir may answer: the port in its settings first, then the one it had last.
func (f Facts) portsOf(dir string) []int {
	var ports []int
	if port := f.Ports[dir]; port != 0 {
		ports = append(ports, port)
	}
	if there, err := exists(filepath.Join(dir, safemode.LastPortFile)); err != nil || !there {
		return ports
	}
	if last, err := lastPort(dir); err == nil && !slices.Contains(ports, last) {
		ports = append(ports, last)
	}
	return ports
}

// version asks a running HOPS what it is, at the ports it may have. held are those that it has: an answer from any other
// port is another program's, another HOPS's even.
func (g *gatherer) version(in hopsfind.Install) (held []int, err error) {
	asked := g.portsOf(in.DataDir)
	if len(asked) == 0 {
		asked = []int{newHOPSPort}
	}
	what := "the version of the HOPS in " + named(folderOf(&in)) + " (process " + strconv.Itoa(in.PID) + ") couldn't be read: "
	plain := func(text string) {
		if g.NoVersion[in.DataDir] == "" { // the port it is set to comes first
			g.NoVersion[in.DataDir] = text
		}
	}
	for _, port := range asked {
		at := "port " + strconv.Itoa(port)
		its, err := g.sys.Holds(in.PID, port)
		if err != nil {
			plain("It couldn't be told whether it is listening on " + at + ".")
			g.unknown(&problem{what + err.Error(), err})
			continue
		}
		if !its {
			if port == g.Ports[in.DataDir] {
				at += ", which it is set to"
			}
			plain("It isn't listening on " + at + ".")
			g.unknown(&problem{what + "it doesn't have " + at, fs.ErrNotExist})
			continue
		}
		held = append(held, port)
		h, err := g.sys.Health(in.Host, port)
		switch {
		case err != nil:
			plain("It didn't answer on " + at + ".")
			g.unknown(&problem{what + err.Error(), err})
		case h.Status == "updating":
			return nil, &updating{folderOf(&in)}
		case h.Status == "" || h.Version == "":
			plain("Its answer on " + at + " has no version in it.")
			g.unknown(&problem{what + "its answer at " + at + " doesn't say", fs.ErrInvalid})
		default:
			g.Versions[in.DataDir] = h.Version
			g.Healthy = g.Healthy || h.Status == "ok" && h.Version == g.Self && g.inPlace(in)
		}
	}
	return held, nil
}

// updating is a HOPS that is changing its data for a new version now. Stopping it would make it begin again.
type updating struct{ folder string }

func (u *updating) Error() string {
	return "the HOPS in " + named(u.folder) + " is updating its data now"
}

func (g *gatherer) inPlace(in hopsfind.Install) bool {
	return in.Program == g.Layout.Program() || g.Real[in.DataDir] != "" && g.Real[in.DataDir] == g.Real[g.Layout.Data()]
}

// unheard is for a HOPS in the standard place that can't say its version, as it doesn't run, or doesn't answer. When its program
// is this very one, and its data is already in the form that this version has, putting it right changes no data.
func (g *gatherer) unheard(in hopsfind.Install) {
	if g.Versions[in.DataDir] != "" || !g.upToDate[in.DataDir] || in.Kind == hopsfind.InContainer || !g.inPlace(in) || in.Program == "" {
		return
	}
	same, err := sameFile(in.Program, g.search.Exe)
	if err != nil {
		g.unknown(&problem{"couldn't compare " + named(in.Program) + " with this program: " + why(err), err})
		return
	}
	if same {
		g.Versions[in.DataDir] = g.Self
	}
}

func sameFile(a, b string) (bool, error) {
	x, err := os.Open(a) // #nosec G304 -- the program of a HOPS that was found
	if err != nil {
		return false, err
	}
	defer x.Close()
	y, err := os.Open(b) // #nosec G304 -- this program
	if err != nil {
		return false, err
	}
	defer y.Close()
	p, q := make([]byte, 256<<10), make([]byte, 256<<10)
	for {
		n, errA := io.ReadFull(x, p)
		m, errB := io.ReadFull(y, q)
		for _, err := range []error{errA, errB} {
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return false, err
			}
		}
		if !bytes.Equal(p[:n], q[:m]) {
			return false, nil
		}
		if errA != nil { // both have ended: they gave as much
			return true, nil
		}
	}
}

// savedPort is readPort; a test has data that isn't a real database.
var savedPort = readPort

// readPort is the port in the settings of the HOPS with its data in dir. They are read from a private copy, as reading a
// database can make files beside it. now: the data is in the form that this version has.
func readPort(dir string) (port int, now bool, err error) {
	read := func() error {
		return safemode.WithPrivateCopy(filepath.Join(dir, database), func(db *sql.DB) error {
			form, err := store.FindForm(context.Background(), db)
			if err != nil {
				return err
			}
			now = form == store.FormNew
			port, _, err = store.SavedListen(context.Background(), db)
			return err
		})
	}
	if err = read(); err != nil {
		err = read() // a HOPS that runs may have written to it just then
	}
	return port, now, err
}

// ---- disks ----

func (g *gatherer) disks() {
	mounts, err := g.mounts()
	if err != nil {
		g.unknown(err)
	}
	folders := []string{g.Layout.ProgramDir()}
	for _, dir := range g.data {
		folders = append(folders, dir, filepath.Dir(dir))
	}
	slices.Sort(folders)
	for _, dir := range slices.Compact(folders) {
		if free, err := FreeSpace(dir); err != nil {
			g.unknown(err)
			g.NoRoom[dir] = plainText(reason(err))
		} else {
			g.Free[dir] = free
		}
		real, err := resolve(dir)
		if err != nil {
			g.unknown(couldnt("find", dir, err))
			continue
		}
		at := mountOf(mounts, real)
		if g.Layout.On == Windows { // its drive; a disk that is mounted in a folder isn't looked for
			at = filepath.VolumeName(real) + string(filepath.Separator)
		}
		if at != "" {
			g.Disks[dir] = at
		}
	}
	for _, dir := range g.data {
		info, err := os.Lstat(dir)
		g.Fixed[dir] = err == nil && info.Mode()&fs.ModeSymlink != 0 || g.Real[dir] != "" && g.Disks[dir] == g.Real[dir]
	}
}

// mounts are the folders that something is mounted on. On Windows the name of a folder says its drive.
func (g *gatherer) mounts() ([]string, error) {
	switch g.Layout.On {
	case Mac:
		return macMounts()
	case Windows:
		return nil, nil
	}
	return mountsIn(g.search.ProcDir)
}

// mountsIn are the folders that something is mounted on, by the computer's /proc.
func mountsIn(proc string) ([]string, error) {
	file := filepath.Join(proc, "self", "mountinfo")
	b, err := os.ReadFile(file) // #nosec G304 -- a /proc entry
	if err != nil {
		return nil, couldnt("find out which disk is mounted where, in", file, err)
	}
	var all []string
	for line := range strings.Lines(string(b)) {
		const mountPoint = 4
		if f := strings.Fields(line); len(f) > mountPoint {
			all = append(all, mountName.Replace(f[mountPoint]))
		}
	}
	return all, nil
}

// mountName turns a name in mountinfo back into what it is.
var mountName = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// mountOf is the mount that a folder is in, "" if it isn't known.
func mountOf(mounts []string, dir string) string {
	at := ""
	for _, m := range mounts {
		if len(m) > len(at) && inside(m, dir) {
			at = m
		}
	}
	return at
}
