package selfinstall

import (
	"cmp"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Action is what this command will do.
type Action string

// The things it can do.
const (
	Nothing        Action = "nothing"
	FreshInstall   Action = "fresh install"
	UseDataInPlace Action = "use the data in place" // data in the standard place, but no HOPS
	UpgradeInPlace Action = "upgrade in place"
	Move           Action = "move"   // a HOPS elsewhere: its data is copied to the standard place
	Repair         Action = "repair" // this version is in the standard place, but isn't working
	Choose         Action = "choose" // Question asks which HOPS; Decide is called again with Options.Pick
	Refuse         Action = "refuse"
	FinishCopy     Action = "finish a copy" // that a power cut stopped, into the data folder Plan.Settle; then look again
)

// installs are the actions that put a HOPS in place.
var installs = []Action{FreshInstall, UseDataInPlace, UpgradeInPlace, Move, Repair}

// Facts is all that Decide goes by. What couldn't be found out is absent from its map, or in Unfit with the
// reason, never left out. "By data folder" is Install.DataDir as it was found.
type Facts struct {
	Layout   Layout
	Found    hopsfind.Result
	Versions map[string]string // by data folder: what /api/health said; absent = couldn't be read
	// DataInPlace is the data in the standard place, whichever HOPS uses it, nil = none. Data that couldn't be
	// measured is in Unfit instead.
	DataInPlace *Tree
	// HasDatabase is by data folder, the standard one too: whether hops.db is in it. absent = that couldn't be told.
	HasDatabase  map[string]bool
	ProgramThere bool // something is in the place of the program of HOPS, which is kept when a new one takes it
	// Real is by data folder, the standard one and the --from one too: the folder it really is, with every link followed.
	// absent = it isn't there, or that couldn't be told, and it is taken for what it is called.
	Real  map[string]string
	Sizes map[string]Tree  // by data folder
	Unfit map[string]error // by data folder, the standard one too: Measure's reason why it can't be copied
	// Units is by service: what "systemctl cat" says, of the service hops too whenever that is there, whatever it starts.
	// absent = couldn't be read. On a Mac and on Windows it is only the text of the file of HOPS's own service.
	Units map[string]string
	Free  map[string]int64  // by folder: FreeSpace of each data folder, the folder each is in, and the program folder
	Disks map[string]string // by folder, as Free: the folder its disk is mounted on ("/"); absent = not known
	Fixed map[string]bool   // by data folder: a disk is mounted there, or it is a link, so Swap can't rename it
	// Ports and PortHolder are by data folder, "" for a new HOPS: the port that HOPS listens on (or last did), and the
	// program that is on that port, if it isn't that HOPS itself.
	Ports      map[string]int
	PortHolder map[string]string
	PortHOPS   map[string]int // by data folder: the process of PortHolder, when that is a HOPS that was found
	// OtherService is the service hops when it is there and starts none of Found: a script, say. nil = there is none.
	OtherService *OtherService
	// UnitElsewhere is the file of the service hops when that isn't where this command can replace it. nil = it is, or there is
	// no such service.
	UnitElsewhere *UnitElsewhere
	Healthy       bool   // the HOPS in the standard place answers and is this version
	Self          string // this program's version
	SelfSize      int64  // the size of its file
	HasTerminal   bool
	// Homes are the folders that are a person's home, with every link followed. nil = that couldn't be read.
	Homes []string
	// Unknown is why something couldn't be found out, in full, for the log. The screen has it in 1 plain line, under the one that
	// says "couldn't": NoVersion and NoPort by data folder, NoRoom by the folders in Free.
	Unknown                   []string
	NoVersion, NoPort, NoRoom map[string]string
}

// OtherService is a service that isn't a HOPS that was found.
type OtherService struct {
	Starts   string // its ExecStart, "" if that couldn't be read
	On       bool   // it runs, or starts with the computer
	FileOnly bool   // on Windows: there is no such service, only its service.txt
}

// UnitElsewhere is a service file outside /etc/systemd/system.
type UnitElsewhere struct {
	File string
	Boot bool // it starts with the computer
}

// Options is what the admin asked for. URL, Version and Host are as typed, "" = not given. Pick is the number typed at
// Choose, 0 = not asked yet.
type Options struct {
	URL     string // where install.sh and the program were fetched from
	Version string // the release that was asked for
	Host    string // the address the new HOPS answers on; it wins over the old one's
	Yes     bool
	From    string
	Port    int
	Pick    int
}

// Plan is what will be done, and what the admin reads first: Screen (what was found, and what will happen), then either
// Question, which has to be answered, or Refusal, why nothing happens and what to do. With neither, it goes ahead.
type Plan struct {
	Action     Action
	Old        *hopsfind.Install // the HOPS to upgrade, nil if there is none
	Screen     string
	Question   string
	Refusal    string
	NeedBytes  int64    // free space needed on the disk of the new HOPS's data
	DataSize   int64    // the Room of the data there is, 0 when that isn't known
	Host       string   // the --host the new HOPS is started with, "" for none
	NotCarried []string // what the old HOPS is started with that the new one won't be
	// KeepUnit: the service hops that is there now, which is off, isn't Old's: its file and drop-ins go to the folder for
	// going back before the new one is written.
	KeepUnit bool
	// Another: a HOPS besides Old was found. It may have been stopped a moment ago, to make way.
	Another bool
	// OnlyHOPS: the folder with Old's data is known not to be a person's home folder, the program folder or one around those.
	OnlyHOPS bool
	// Settle is only for a FinishCopy: the data folder that a copy was never finished in.
	Settle string
}

// spare is room to work in, on top of what is known to be needed.
const spare = 200 * settings.MB

// decider is one Decide under way.
type decider struct {
	Facts
	o          Options
	hops       []*hopsfind.Install // every HOPS found that isn't in a container, one for each data folder
	twins      []*hopsfind.Install // the others with the same data folder as one of hops
	containers int
	std        *hopsfind.Install // the one in the standard place, nil if there is none
	gone       []string          // a line for each service that may be a HOPS, and whose program isn't there
	trying     bool              // this is only wouldGoAhead
}

// Decide says what to do about what was found. It only looks at its arguments.
func Decide(f Facts, o Options) Plan {
	d := &decider{Facts: f, o: o}
	if o.Host != "" {
		if _, err := listenHost(o.Host); err != nil {
			return refuse("", d.badHost(nil))
		}
	}
	d.sort()
	data := f.Layout.Data()
	switch old, stop := d.choose(); {
	case stop != nil:
		return *stop
	case old != nil:
		return d.upgrade(old)
	case d.containers > 0:
		return refuse("", d.inContainer())
	case errors.Is(f.Unfit[data], ErrUnfinished):
		return d.settle(data, nil)
	case f.Unfit[data] != nil:
		return refuse("", d.dataInPlaceUnfit(f.Unfit[data]))
	case f.DataInPlace != nil:
		return d.useDataInPlace(nil)
	}
	if there, told := f.HasDatabase[data]; there || !told {
		return refuse("", d.dataInPlaceUnfit(nil))
	}
	return d.withoutHOPS(Plan{Action: FreshInstall}, nil, "", Tree{})
}

func refuse(screen, why string) Plan { return Plan{Action: Refuse, Screen: screen, Refusal: why} }

func (d *decider) newerThanThis(version string) bool {
	newer, _ := Newer(version, d.Self)
	return newer
}

// sameFolder reports whether 2 data folders are one, whatever each is called. One that isn't known is no other's.
func (d *decider) sameFolder(a, b string) bool { return a != "" && b != "" && d.real(a) == d.real(b) }

func (d *decider) real(folder string) string {
	return cmp.Or(d.Real[folder], filepath.Clean(folder))
}

// sort fills in hops, twins, containers, std and gone.
func (d *decider) sort() {
	for i := range d.Found.Installs {
		in := &d.Found.Installs[i]
		if in.Kind == hopsfind.InContainer {
			d.containers++
			continue
		}
		if signedIn(in) {
			byHand := *in
			byHand.StartedBy, byHand.StartedByEnabled = "", false
			in = &byHand
		}
		at := slices.IndexFunc(d.hops, func(other *hopsfind.Install) bool { return d.sameFolder(in.DataDir, other.DataDir) })
		if at < 0 {
			d.hops = append(d.hops, in)
			continue
		}
		if better(in, d.hops[at]) {
			in, d.hops[at] = d.hops[at], in
		}
		d.twins = append(d.twins, in)
	}
	var place []*hopsfind.Install
	for _, in := range d.hops {
		if d.inPlace(in) {
			place = append(place, in)
		}
	}
	if at := slices.IndexFunc(place, d.Layout.isService); at >= 0 {
		d.std = place[at]
	} else if len(place) == 1 {
		d.std = place[0]
	}

	// With a HOPS to upgrade, only the service hops matters: the new one takes its name. The installed HOPS's own service,
	// without its program, is what this command puts right.
	about := d.maybeHOPS
	if len(d.hops) > 0 {
		about = d.Layout.aboutService
	}
	program, data := startOf(d.Units[d.Layout.Service()])
	itsOwn := d.HasDatabase[d.Layout.Data()] && d.fits(program, data, d.Layout.Data())
	for _, line := range d.Found.Looked {
		if about(line) && strings.Contains(line, programNotThere) &&
			!(itsOwn && line == d.Layout.lineOfService()+" its program isn't there ("+d.Layout.Program()+")") {
			d.gone = append(d.gone, line)
		}
	}
}

// programNotThere is in hopsfind's line about a service whose program is gone, before the program's name.
const programNotThere = ": its program isn't there ("

// lineOfService is what hopsfind's line about HOPS's own service begins with.
func (l Layout) lineOfService() string { return "service " + l.Service() + ":" }

// aboutService reports whether a line of hopsfind's is about HOPS's own service.
func (l Layout) aboutService(line string) bool { return strings.HasPrefix(line, l.lineOfService()) }

// maybeHOPS reports whether a line of hopsfind's is about a service that may be a HOPS: on Linux by its name, hops, or hops-kids. On a Mac
// and on Windows people name them as they like, and hopsfind says which may be one.
func (d *decider) maybeHOPS(line string) bool {
	if d.Layout.On == Linux {
		return strings.HasPrefix(line, "service hops")
	}
	return slices.ContainsFunc(d.Found.Gone, func(j hopsfind.Job) bool { return strings.HasPrefix(line, "service "+j.Name+programNotThere) })
}

// signedIn reports whether a HOPS was started by hand by someone who had signed in, over SSH or at the screen, on a system
// where that makes it part of the service that let them in. That service doesn't start it again.
func signedIn(in *hopsfind.Install) bool {
	name, _, _ := strings.Cut(Linux.bareName(in.StartedBy), "@")
	return in.Kind == hopsfind.ByHand && !in.StartedByUserService &&
		slices.Contains([]string{"ssh", "sshd", "dropbear", "getty", "serial-getty", "console-getty", "container-getty"}, name)
}

// better reports whether a, rather than b, is the HOPS that really uses the data both are set to use.
func better(a, b *hopsfind.Install) bool {
	if running := cmp.Compare(min(a.PID, 1), min(b.PID, 1)); running != 0 {
		return running > 0
	}
	return a.Enabled && !b.Enabled
}

// serviceFile is the service of the HOPS in the standard place on Linux. What isn't only about Linux asks the Layout.
const (
	serviceFile = "hops.service"
	serviceName = "hops"
)

// inPlace reports whether a HOPS is in the standard place: its program is the standard one, or it uses the standard data
// folder. The one of the guide for 2.2.1 has its data in the program folder, so it is moved like any other, and so is one with its
// data in somebody's home folder.
func (d *decider) inPlace(in *hopsfind.Install) bool {
	return d.sameFolder(in.DataDir, d.Layout.Data()) ||
		in.Program == d.Layout.Program() && (in.DataDir == "" || !inside(d.Layout.ProgramDir(), d.real(in.DataDir)) && !d.closedToService(in.DataDir))
}

// closedToService reports whether the new service couldn't see a folder: on Linux it has ProtectHome=true, which closes these to it.
func (d *decider) closedToService(folder string) bool {
	return d.Layout.On == Linux && slices.ContainsFunc([]string{"/home", "/root"}, func(home string) bool {
		return inside(d.Layout.at(home), folder) || inside(d.Layout.at(home), d.real(folder))
	})
}

// choose is the HOPS to upgrade, nil if there is none, or a Plan that stops here.
func (d *decider) choose() (*hopsfind.Install, *Plan) {
	if d.o.From != "" {
		for _, in := range d.hops {
			if slices.Contains(in.How, hopsfind.FromFolder) {
				return in, nil
			}
		}
		p := refuse("", d.fromNotFound())
		return nil, &p
	}
	if d.std != nil && (d.std.PID != 0 || d.PortHOPS[d.std.DataDir] == 0) { // off, while another HOPS has its port: either may be meant
		return d.std, nil
	}
	switch {
	case len(d.hops) == 0:
		return nil, nil
	case len(d.hops) == 1:
		return d.hops[0], nil
	case d.HasTerminal && d.o.Pick >= 1 && d.o.Pick <= len(d.hops):
		return d.hops[d.o.Pick-1], nil
	}
	screen := d.toChooseFrom()
	if len(d.Found.Blocked) > 0 {
		screen += "\n" + d.couldntLook("type q, ")
	}
	switch {
	case d.HasTerminal:
		return nil, &Plan{Action: Choose, Screen: screen, Question: d.whichOne()}
	case len(d.Found.Blocked) > 0:
		p := refuse(screen, d.nobodyToAsk())
		return nil, &p
	}
	p := refuse(screen, d.chooseByLine())
	return nil, &p
}

// active reports whether a HOPS runs, or may start again by itself.
func active(in *hopsfind.Install) bool { return in.PID != 0 || in.Enabled || in.StartedBy != "" }

// newHOPSPort is the port every new HOPS starts on.
const newHOPSPort = 8080

// upgrade is the plan for a HOPS that was found.
func (d *decider) upgrade(in *hopsfind.Install) Plan {
	found := d.found(in)
	no := func(why string) Plan { return refuse(found, why) }
	if in.DataDir == "" {
		return no(d.dataFolderUnknown(in))
	}
	inPlace := in == d.std || d.std == nil && d.inPlace(in)
	version, known := d.Versions[in.DataDir]
	if known && d.newerThanThis(version) {
		return refuse("", d.isNewer(in, version))
	}
	if port, ok := d.Ports[in.DataDir]; d.o.Port != 0 && (!ok || port != d.o.Port) {
		return no(d.otherPort(in.DataDir, port, ok))
	}
	older, comparable := Newer(d.Self, version)
	same := inPlace && known && comparable && !older
	proper := d.Layout.isService(in) && in.Program == d.Layout.Program()
	// One that works from a home folder has been let in there (systemctl edit, ProtectHome=false), so it is left alone too.
	if (same || known && comparable && !older && d.closedToService(in.DataDir)) && d.Healthy && proper && !d.otherHost(in) {
		return Plan{Action: Nothing, Old: in, Screen: d.nothing(in), Host: in.Host}
	}
	host := cmp.Or(d.o.Host, in.Host)
	if host != "" {
		if _, err := listenHost(host); err != nil {
			return no(d.badHost(in))
		}
	}

	// Its data has to be known to be there: a HOPS on an empty folder starts as a new one.
	why := d.Unfit[in.DataDir]
	switch there, told := d.HasDatabase[in.DataDir]; {
	case errors.Is(why, ErrUnfinished):
		return d.settle(in.DataDir, in)
	case told && !there:
		return no(d.noDatabase(in))
	case !told:
		return no(d.unfit(in, why))
	}
	if d.isKeptCopy(in) {
		return refuse("", d.fromKeptCopy(in))
	}
	if d.holdsMore(in.DataDir) {
		return no(d.withOtherThings(in))
	}
	if other := d.mayUseTheData(in); other != nil {
		return no(d.runningFolderUnknown(in, other))
	}
	if others := d.allInTheWay(in); len(others) > 0 {
		return no(d.anotherInTheWay(in, others))
	}
	if in.StartedBy != "" || in.Kind == hopsfind.UserService && !d.offForGood(in) {
		return no(d.startedByAnother(in))
	}
	if d.serviceTaken() {
		return no(d.otherServiceInTheWay(in))
	}
	data := d.Layout.Data()
	switch standard := d.sameFolder(in.DataDir, data); {
	case standard && in.Program == "" && why != nil:
		return no(d.unfit(in, why))
	case standard && in.Program == "":
		return d.useDataInPlace(in)
	case !standard && inside(d.real(data), d.real(in.DataDir)):
		return no(d.insideStandard(in))
	case !standard && inPlace:
		data = in.DataDir
	}

	p := Plan{Action: Move, Old: withoutService(in), Host: host, KeepUnit: d.keepsUnit(in, data), Another: d.another(in), OnlyHOPS: d.Homes != nil}
	switch {
	case same:
		p.Action = Repair
	case inPlace:
		p.Action = UpgradeInPlace
	}
	size, measured := d.Sizes[in.DataDir]
	if p.Action != Repair && (why != nil || !measured) {
		return no(d.unfit(in, why))
	}
	if there := d.Unfit[data]; p.Action == Move && errors.Is(there, ErrUnfinished) {
		return d.settle(data, nil)
	} else if p.Action == Move && there != nil {
		return no(d.dataInPlaceUnfit(there))
	}
	if holder := d.PortHolder[in.DataDir]; holder != "" {
		return no(d.portTaken(in.DataDir, holder))
	}
	needs := d.needs(p.Action, data, size)
	p.NeedBytes, p.DataSize = needs[0].bytes, size.Room
	unknown, short := d.room(needs)
	if short != nil {
		return no(d.noRoom(*short))
	}
	lost := d.notCarried(in, inPlace)
	for _, l := range lost {
		p.NotCarried = append(p.NotCarried, l.text)
	}
	p.Screen = found + "\n" + d.willDo(p.Action, in, data, size) + d.notes(p, in, in.DataDir, size, lost, unknown)
	return d.ask(p)
}

// offForGood reports whether an account's own service doesn't run, and won't by itself: whoever it is of has turned it off. Linux doesn't tell.
func (d *decider) offForGood(in *hopsfind.Install) bool {
	return d.Layout.On != Linux && in.PID == 0 && !in.Enabled
}

// withoutService is a HOPS for Plan.Old. Of one that an account's own service ran, which is off, only the program and the data are left to
// do something with. Its File tells the last screen that it was one.
func withoutService(in *hopsfind.Install) *hopsfind.Install {
	if in.Kind != hopsfind.UserService {
		return in
	}
	itself := *in
	itself.Kind, itself.Service = hopsfind.ByHand, ""
	return &itself
}

// holdsMore reports whether a data folder is known to hold other things than HOPS's: a person's home folder, the program
// folder, or one around those. The standard one is HOPS's own, whoever has it as a home.
func (d *decider) holdsMore(folder string) bool {
	return !d.sameFolder(folder, d.Layout.Data()) &&
		slices.ContainsFunc(append([]string{d.Layout.ProgramDir()}, d.Homes...), func(other string) bool { return inside(d.real(folder), other) })
}

// otherHost reports whether another --host was asked for than a HOPS is started with.
func (d *decider) otherHost(in *hopsfind.Install) bool {
	return d.o.Host != "" && strings.Trim(d.o.Host, "[]") != strings.Trim(in.Host, "[]")
}

// useDataInPlace is the plan for HOPS data in the standard place without a HOPS; in is what that folder was found as, nil if
// it wasn't asked for with --from.
func (d *decider) useDataInPlace(in *hopsfind.Install) Plan {
	name := d.Layout.Data()
	if in != nil {
		name = in.DataDir
	}
	size, ok := d.Sizes[name]
	if !ok && d.DataInPlace != nil {
		size = *d.DataInPlace
	}
	if there, told := d.HasDatabase[name]; !there {
		return refuse("", d.filesInPlace(told))
	}
	return d.withoutHOPS(Plan{Action: UseDataInPlace}, in, name, size)
}

// withoutHOPS is the plan for a new HOPS; with is the data it starts with, "" for none, and in what that was found as.
func (d *decider) withoutHOPS(p Plan, in *hopsfind.Install, with string, size Tree) Plan {
	port, known := d.Ports[with]
	if with == "" {
		port, known = newHOPSPort, true
	}
	if d.o.Port != 0 && (!known || d.o.Port != port) {
		return refuse("", d.otherPort(with, port, known))
	}
	if d.serviceTaken() {
		return refuse("", d.otherServiceInTheWay(nil))
	}
	if holder := d.PortHolder[with]; holder != "" {
		return refuse("", d.portTaken(with, holder))
	}
	needs := d.needs(p.Action, d.Layout.Data(), size)
	p.NeedBytes, p.DataSize = needs[0].bytes, size.Room
	unknown, short := d.room(needs)
	if short != nil {
		return refuse("", d.noRoom(*short))
	}
	p.Host, p.KeepUnit, p.Another = d.o.Host, d.keepsUnit(in, d.Layout.Data()), d.another(in)
	if p.Action == FreshInstall {
		p.Screen = d.noneFound(d.HasTerminal && !d.o.Yes && len(d.gone) == 0)
	} else {
		p.Screen = d.onlyData(in, size)
	}
	p.Screen += "\n" + d.willDo(p.Action, nil, d.Layout.Data(), size) + d.notes(p, in, with, size, nil, unknown)
	return d.ask(p)
}

// settle is the plan to first make a data folder complete that a copy was never finished in, and then look again; in is the
// HOPS that uses it, nil if there is none.
func (d *decider) settle(folder string, in *hopsfind.Install) Plan {
	if d.std != nil && in == nil {
		in = d.std
	}
	return Plan{Action: FinishCopy, Old: in, Settle: folder, Screen: neverFinishedCopy(folder)}
}

// ask adds the question to a plan, or refuses it when it needs an answer that nobody is there to give. --yes was said
// without knowing of a service whose program is gone, or of a place that couldn't be looked at, so it doesn't answer for
// them.
func (d *decider) ask(p Plan) Plan {
	if d.UnitElsewhere != nil {
		found := ""
		if p.Old != nil {
			found = d.found(p.Old)
		}
		return refuse(found, d.unitElsewhere())
	}
	if len(d.Found.Blocked) > 0 {
		p.Screen += "\n" + d.couldntLook("answer n, ")
	}
	if len(d.gone) > 0 {
		p.Screen += "\n" + d.programGone()
	}
	switch {
	case len(d.Found.Blocked)+len(d.gone) > 0 && !d.HasTerminal:
		return refuse(p.Screen, d.nobodyToAsk())
	case len(d.Found.Blocked)+len(d.gone) > 0:
		p.Question = "Go ahead anyway? [y/N]"
	case d.o.Yes:
	case d.HasTerminal:
		p.Question = "Go ahead? [y/N]"
	case p.Action == Move:
		return refuse(p.Screen, d.moveNeedsYes())
	}
	return p
}

// ---- the other HOPSes, and what a new one writes over ----

// others are all but in.
func (d *decider) others(in *hopsfind.Install) []*hopsfind.Install {
	return slices.DeleteFunc(slices.Concat(d.hops, d.twins), func(other *hopsfind.Install) bool { return other == in })
}

// another reports whether a HOPS was found besides in, and not only a folder with data.
func (d *decider) another(in *hopsfind.Install) bool {
	return slices.ContainsFunc(d.others(in), func(other *hopsfind.Install) bool { return other.Program != "" })
}

// mayUseTheData is a HOPS whose data folder couldn't be told, and that so may be using in's: any that runs, and for a
// folder that was given with --from also one that may start by itself. nil is none.
func (d *decider) mayUseTheData(in *hopsfind.Install) *hopsfind.Install {
	for _, other := range d.others(in) {
		if other.DataDir == "" && (other.PID != 0 || in.Program == "" && active(other)) {
			return other
		}
	}
	return nil
}

// itsOldService reports whether other is only how in was started before: the service hops, which is off, set to the same
// data, or, when in's was given with --from, to a folder that couldn't be told or has no data in it. It is kept for going
// back.
func (d *decider) itsOldService(in, other *hopsfind.Install, from bool) bool {
	there, told := d.HasDatabase[other.DataDir]
	return d.Layout.isService(other) && !active(other) &&
		(d.sameFolder(in.DataDir, other.DataDir) || from && (other.DataDir == "" || told && !there))
}

// inTheWay is what upgrading in writes over that is another HOPS's, nil if nothing is. It is the only check of that. One of
// the services made from a template (hops@kids) is only in the way while it is on: its file is that of the others too, so it
// can't be put away.
func (d *decider) inTheWay(in, other *hopsfind.Install, from bool) []prose {
	if d.itsOldService(in, other, from) || !active(other) && strings.Contains(other.Service, "@") {
		return nil
	}
	return d.writesOver(in, other)
}

func (d *decider) writesOver(in, other *hopsfind.Install) []prose {
	var parts []prose
	if !d.Layout.isService(in) && (d.Layout.isService(other) || other.StartedBy == d.Layout.Service() && !other.StartedByUserService) {
		parts = append(parts, words("the service name %s", d.Layout.ServiceShown()))
	}
	if other.Program == d.Layout.Program() && in.Program != other.Program {
		parts = append(parts, words("the program %s", other.Program))
	}
	switch same := d.sameFolder(in.DataDir, other.DataDir); {
	case same && active(other), !same && !d.inPlace(in) && d.sameFolder(other.DataDir, d.Layout.Data()):
		parts = append(parts, words("the data folder %s", other.DataDir))
	}
	if len(parts) == 0 && in.PID == 0 && other.PID != 0 && in.DataDir != "" && d.PortHOPS[in.DataDir] == other.PID {
		parts = append(parts, words("port %d", d.Ports[in.DataDir]))
	}
	return parts
}

func (d *decider) allInTheWay(in *hopsfind.Install) []*hopsfind.Install {
	return slices.DeleteFunc(d.others(in), func(other *hopsfind.Install) bool { return len(d.inTheWay(in, other, d.o.From != "")) == 0 })
}

// wouldGoAhead reports whether upgrading in, when it is asked for with --from, isn't refused.
func (d *decider) wouldGoAhead(in *hopsfind.Install) bool {
	if d.trying || in.DataDir == "" {
		return false
	}
	then := *d
	then.trying, then.o.Yes, then.o.From = true, true, in.DataDir
	return then.upgrade(in).Action != Refuse
}

// needsMoreFirst reports whether --from another folder is refused too, though in, nil if there is none, has been turned off:
// something else is in the way. Its own screen then says what to do.
func (d *decider) needsMoreFirst(in *hopsfind.Install) bool {
	elsewhere := &hopsfind.Install{Kind: hopsfind.ByHand}
	if in != nil {
		off := *in
		off.PID, off.Enabled = 0, false
		if len(d.inTheWay(elsewhere, &off, true)) > 0 {
			return true
		}
	}
	return d.serviceTaken() || slices.ContainsFunc(d.others(in), func(other *hopsfind.Install) bool {
		return other.DataDir == "" && active(other) || len(d.inTheWay(elsewhere, other, true)) > 0
	})
}

// serviceTaken reports whether a service hops that is on starts something else than a HOPS that was found. One whose
// program isn't there is asked about instead.
func (d *decider) serviceTaken() bool {
	return d.OtherService != nil && d.OtherService.On && !d.unitGone()
}

// unitGone reports whether the program of the service hops isn't there.
func (d *decider) unitGone() bool {
	return slices.ContainsFunc(d.gone, d.Layout.aboutService)
}

// oldService is the HOPS of the service hops, when that isn't in's own; nil if there is none.
func (d *decider) oldService(in *hopsfind.Install) *hopsfind.Install {
	if in != nil && d.Layout.isService(in) {
		return nil
	}
	for _, other := range d.others(in) {
		if d.Layout.isService(other) {
			return other
		}
	}
	return nil
}

// keepsUnit reports whether the service hops that is there has to be put away for going back, though it isn't in's own. Left
// in place, its drop-ins would decide how the new HOPS starts, so only one that fits stays. data is the new one's folder.
func (d *decider) keepsUnit(in *hopsfind.Install, data string) bool {
	if d.OtherService != nil || d.unitGone() {
		return true
	}
	old := d.oldService(in)
	return old != nil && !d.fits(old.Program, old.DataDir, data)
}

// fits reports whether the service hops, which starts program with its data in folder, is already the new HOPS's: an
// installer wrote it, and with its drop-ins it starts the standard program with the new one's data folder.
func (d *decider) fits(program, folder, data string) bool {
	return isInstallers(d.Units[d.Layout.Service()]) && program == d.Layout.Program() && d.sameFolder(folder, data)
}

// startOf is the program that a service starts, and the --data it gives it: "" for one that isn't there, or that only systemd
// can fill in.
func startOf(unit string) (program, data string) {
	for _, l := range readUnitLines(unit) {
		if l.key != "ExecStart" {
			continue
		}
		words := quotedWord.FindAllString(strings.TrimLeft(l.value, "-@:+!"), -1)
		for i := range words {
			words[i] = strings.Trim(words[i], `"'`)
		}
		if len(words) == 0 {
			continue
		}
		program, data = words[0], ""
		for i, word := range words {
			name, value, joined := strings.Cut(strings.TrimLeft(word, "-"), "=")
			if !strings.HasPrefix(word, "-") || name != "data" {
				continue
			}
			if !joined && i+1 < len(words) {
				value = words[i+1]
			}
			if data = strings.Trim(value, `"'`); strings.ContainsAny(value, `%$\`) {
				data = ""
			}
		}
	}
	return program, data
}

// isKeptCopy reports whether in is only the copy of the data that is kept for going back, which the next upgrade deletes.
func (d *decider) isKeptCopy(in *hopsfind.Install) bool {
	return in.Program == "" && (d.sameFolder(in.DataDir, Previous(d.Layout.Data())) || d.std != nil && d.sameFolder(in.DataDir, Previous(d.std.DataDir)))
}

// ---- room on the disks ----

// need is the free space needed in a folder, and what for.
type need struct {
	folder string
	bytes  int64
	what   prose
}

// needs is the free space each folder needs, the one with the new HOPS's data in it first. tree is the data to copy, and
// target where the new HOPS keeps it. It counts twice, as HOPS makes a safety backup and writes the data anew when it updates
// it; but not the old backups, which HOPS only works on one at a time.
func (d *decider) needs(a Action, target string, tree Tree) []need {
	size := tree.Room
	program := need{d.Layout.ProgramDir(), d.SelfSize + spare, "the new program and some room to work in"}
	if a == Repair {
		return []need{program}
	}
	data := need{target, size + (size - tree.Backups) + program.bytes, "a copy of your data, the safety backup that HOPS makes when it updates your data, and some room to work in"}
	if a == FreshInstall {
		data.what = "the new HOPS's data and some room to work in"
	}
	beside := filepath.Dir(target)
	if !d.Fixed[target] {
		data.folder = beside
		return []need{data, program}
	}
	// What is there now stays until what takes its place is whole, and both are copied by way of the folder beside it: whole
	// copies, with the backups.
	extra := need{beside, 0, "the copies of your data that it makes on the way"}
	switch {
	case a != Move:
		extra.bytes = 2 * size
	case d.DataInPlace != nil:
		extra.bytes = size + d.DataInPlace.Room
	default:
		extra.bytes = size
	}
	if extra.bytes == 0 {
		return []need{data, program}
	}
	if one := d.Disks[target]; one == "" || d.Disks[beside] == "" || one == d.Disks[beside] {
		data.bytes += extra.bytes
		return []need{data, program}
	}
	return []need{data, extra, program}
}

// room compares each need with what is free: short is the first that isn't met, and unknown those that couldn't be told.
func (d *decider) room(needs []need) (unknown []need, short *need) {
	for _, n := range needs {
		if free, ok := d.Free[n.folder]; !ok {
			unknown = append(unknown, n)
		} else if free < n.bytes {
			return nil, &n
		}
	}
	return unknown, nil
}

// ---- what the old HOPS is started with ----

// lostLine is something the old HOPS is started with that the new one won't be: a line of its service, with the section
// it is in, or a word of its command ("" for section).
type lostLine struct{ section, text string }

// notCarried lists what isn't ordinary in how a HOPS is started. --data and --host are carried over, and --frontend was
// HOPS 2's own. The changes made to HOPS's own service with "systemctl edit" stay.
func (d *decider) notCarried(in *hopsfind.Install, inPlace bool) []lostLine {
	unit := d.Units[in.Service]
	own := inPlace && d.Layout.isService(in) && isInstallers(unit)
	var lost []lostLine
	if !own {
		for _, option := range otherOptions(in.Args) {
			lost = append(lost, lostLine{"", option})
		}
	}
	if in.Kind != hopsfind.SystemService || d.Layout.On != Linux { // only systemd's lines are read
		return lost
	}
	for _, l := range readUnitLines(unit) {
		if (l.dropIn && own) || l.ordinary(in, d.Layout.Data()) {
			continue
		}
		lost = append(lost, lostLine{l.section, l.key + "=" + withoutSecret(l.key, l.value)})
	}
	return lost
}

// otherOptions is what is left of HOPS's own command without the options that are known. --port 8080 is in the guides
// for HOPS 1, and is the port HOPS starts on anyway.
func otherOptions(args []string) []string {
	var other []string
	for i := 0; i < len(args); i++ {
		option := args[i]
		name, value, joined := strings.Cut(strings.TrimLeft(option, "-"), "=")
		if strings.HasPrefix(option, "-") && !joined && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			value = args[i]
			option += " " + value
		}
		known := slices.Contains([]string{"data", "host", "frontend"}, name) || name == "port" && value == strconv.Itoa(newHOPSPort)
		if strings.HasPrefix(option, "-") && known {
			continue
		}
		other = append(other, withoutSecret(name, option))
	}
	return other
}

var (
	// secretWord is a word after which nothing is shown: a password or a key could be in it.
	secretWord = regexp.MustCompile(`(?i)(pass|pwd|secret|token|key|credential|auth)[\w-]*[= ]?`)
	// signIn is the name and the password in an address: http://sam:pw@192.0.2.1.
	signIn = regexp.MustCompile(`//\S*@`)
	// runs is a setting of a service that runs a program.
	runs        = regexp.MustCompile(`^Exec(Condition|Start|Stop|Reload)`)
	settingName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// quotedWord is a word of a service's line, as systemd takes them: a part in quotes can have spaces in it.
	quotedWord = regexp.MustCompile(`(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\\.|[^\s"'\\])+|\S+`)
)

const notShown = "(not shown here)"

// withoutSecret is text, or as much of it as can be shown when a password or a key may be in it. Of what goes into the
// environment only the names are shown, and of what is run only the program, as any of the rest could be one.
func withoutSecret(name, text string) string {
	if program := quotedWord.FindString(text); runs.MatchString(name) && program != "" {
		if strings.TrimSpace(text) == program {
			return program
		}
		return program + " " + notShown
	}
	if name == "Environment" {
		var shown []string
		for _, word := range quotedWord.FindAllString(text, -1) {
			setting, _, ok := strings.Cut(strings.Trim(word, `"'`), "=")
			if !ok || !settingName.MatchString(setting) {
				shown = append(shown, notShown)
				continue
			}
			shown = append(shown, setting+"="+notShown)
		}
		return strings.Join(shown, " ")
	}
	text = signIn.ReplaceAllString(text, "//"+notShown+"@")
	if at := secretWord.FindStringIndex(text); at != nil {
		return text[:at[1]] + notShown
	}
	if secretWord.MatchString(name) {
		return notShown
	}
	return text
}

// unitLine is one setting of a service.
type unitLine struct {
	section, key, value string
	dropIn              bool // made with "systemctl edit", not in the service's own file
}

// readUnitLines reads what "systemctl cat" shows of a service: each file after a line with its name. An empty setting
// drops those with the same name before it, as systemd does.
func readUnitLines(text string) []unitLine {
	var lines []unitLine
	section, before := "", ""
	dropIn := false
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if file, ok := strings.CutPrefix(line, "# /"); ok {
			dropIn = strings.Contains(file, ".service.d/")
		}
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if part, ok := strings.CutSuffix(line, `\`); ok {
			before += strings.TrimSpace(part) + " "
			continue
		}
		line, before = before+line, ""
		if line[0] == '[' {
			section = line
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		l := unitLine{section, strings.TrimSpace(key), strings.TrimSpace(value), dropIn}
		if l.value == "" {
			lines = slices.DeleteFunc(lines, func(was unitLine) bool { return was.section == l.section && was.key == l.key })
			continue
		}
		lines = append(lines, l)
	}
	return lines
}

// ordinary reports whether a line is one that HOPS's own guides and installers wrote, so that nothing is lost with it.
func (l unitLine) ordinary(in *hopsfind.Install, standard string) bool {
	switch l.key {
	case "Description", "Documentation", "User", "Group", "WorkingDirectory", "RestartSec":
		return true
	case "After", "Wants":
		return !slices.ContainsFunc(strings.Fields(l.value), func(unit string) bool {
			return unit != "network.target" && unit != "network-online.target"
		})
	case "ExecStart": // its options are looked at on their own; a script, or a shell, does more than start HOPS
		program := strings.Trim(quotedWord.FindString(strings.TrimLeft(l.value, "-@:+!")), `"'`)
		return in.Program == "" || filepath.Base(program) == filepath.Base(in.Program)
	case "ReadWritePaths":
		return l.value == in.DataDir || l.value == standard
	}
	return slices.Contains(ordinaryLines, l.key+"="+l.value)
}

// ordinaryLines are the other lines of the released guides, scripts/install-service.sh and packaging/install.sh.
var ordinaryLines = []string{
	"Type=simple", "Restart=always", "Restart=on-failure", "WantedBy=multi-user.target", "UMask=0027",
	"NoNewPrivileges=true", "ProtectSystem=strict", "ProtectHome=true", "PrivateTmp=true", "RestrictSUIDSGID=true",
	"RestrictRealtime=true", "RestrictNamespaces=true", "LockPersonality=true",
	"RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK",
	"CapabilityBoundingSet=CAP_NET_BIND_SERVICE", "AmbientCapabilities=CAP_NET_BIND_SERVICE",
	"PrivateDevices=true", "ProtectKernelTunables=true", "ProtectKernelModules=true", "ProtectKernelLogs=true",
	"ProtectControlGroups=true", "ProtectClock=true", "ProtectHostname=true", "SystemCallArchitectures=native",
}

// ---- versions ----

// Newer reports whether version a is newer than b: 3.2.0-dev.9 < 3.2.0-rc1 < 3.2.0 < 3.2.1. known is false, and newer
// too, when either isn't a version.
func Newer(a, b string) (newer, known bool) {
	x, okX := versionParts(a)
	y, okY := versionParts(b)
	if !okX || !okY {
		return false, false
	}
	return slices.CompareFunc(x, y, versionPart.compare) > 0, true
}

// versionPart is a number, or the letters of a pre-release (rc1 is "rc", then 1).
type versionPart struct {
	number int
	word   string
}

func (a versionPart) compare(b versionPart) int {
	return cmp.Or(cmp.Compare(a.word, b.word), cmp.Compare(a.number, b.number))
}

var (
	versionShape = regexp.MustCompile(`^v?(\d{1,9})\.(\d{1,9})\.(\d{1,9})(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	versionPiece = regexp.MustCompile(`\d{1,9}|[A-Za-z]+`)
)

func versionParts(s string) ([]versionPart, bool) {
	m := versionShape.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil, false
	}
	var parts []versionPart
	for _, n := range m[1:4] {
		number, _ := strconv.Atoi(n) // versionShape has only digits there
		parts = append(parts, versionPart{number: number})
	}
	if m[4] == "" { // the release itself comes after every pre-release of it
		return append(parts, versionPart{number: 1}), true
	}
	parts = append(parts, versionPart{number: 0})
	for _, piece := range versionPiece.FindAllString(m[4], -1) {
		if number, err := strconv.Atoi(piece); err == nil {
			parts = append(parts, versionPart{number: number})
		} else {
			parts = append(parts, versionPart{word: piece})
		}
	}
	return parts, true
}
