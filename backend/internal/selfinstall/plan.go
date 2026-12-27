package selfinstall

import (
	"cmp"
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
	Nothing            Action = "nothing"
	FreshInstall       Action = "fresh install"
	UseDataInPlace     Action = "use the data in place" // data in the standard place, but no HOPS
	UpgradeInPlace     Action = "upgrade in place"
	Move               Action = "move"   // a HOPS elsewhere: its data is copied to the standard place
	Repair             Action = "repair" // this version is in the standard place, but isn't working
	Choose             Action = "choose" // Question asks which HOPS; Decide is called again with Options.Pick
	Refuse             Action = "refuse"
	ContinueUnfinished Action = "continue unfinished"
)

// installs are the actions that change this computer, so a Record can be of one.
var installs = []Action{FreshInstall, UseDataInPlace, UpgradeInPlace, Move, Repair}

// Facts is all that Decide goes by. What couldn't be found out is absent from its map, or in Unfit or RecordProblem with
// the reason, never left out. "By data folder" is Install.DataDir as it was found.
type Facts struct {
	Layout   Layout
	Found    hopsfind.Result
	Versions map[string]string // by data folder: what /api/health said; absent = couldn't be read
	// DataInPlace is the data in the standard place, whichever HOPS uses it, nil = none. Data that couldn't be
	// measured is in Unfit instead.
	DataInPlace *Tree
	Sizes       map[string]Tree   // by data folder
	Unfit       map[string]error  // by data folder: Measure's reason why it can't be copied
	Units       map[string]string // by service: what "systemctl cat" says; absent = couldn't be read
	Free        map[string]int64  // by folder: FreeSpace of each data folder, the folder each is in, and the program folder
	Disks       map[string]string // by folder, as Free: the folder its disk is mounted on ("/"); absent = not known
	Fixed       map[string]bool   // by data folder: a disk is mounted there, or it is a link, so Swap can't rename it
	// Ports and PortHolder are by data folder, "" for a new HOPS: the port that HOPS listens on (or last did), and the
	// program that is on that port, if it isn't that HOPS itself.
	Ports      map[string]int
	PortHolder map[string]string
	Healthy    bool   // the HOPS in the standard place answers and is this version
	Self       string // this program's version
	SelfSize   int64  // the size of its file
	Record     *Record
	// RecordProblem is ReadRecord's error.
	RecordProblem error
	HasTerminal   bool
}

// Options is what the admin asked for. Pick is the number typed at Choose, 0 = not asked yet.
type Options struct {
	Yes  bool
	From string
	Port int
	Pick int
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
	Host       string   // the --host the new HOPS is started with, "" for none
	NotCarried []string // what the old HOPS is started with that the new one won't be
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
}

// Decide says what to do about what was found. It only looks at its arguments.
func Decide(f Facts, o Options) Plan {
	if f.RecordProblem != nil {
		return refuse("", recordDamaged(f))
	}
	if f.Record != nil {
		p := Plan{Action: ContinueUnfinished, Screen: pickingUp(*f.Record)}
		if f.Record.Old.DataDir != "" {
			p.Old = &f.Record.Old
		}
		return p
	}
	d := &decider{Facts: f, o: o}
	d.sort()
	data := f.Layout.Data()
	switch old, stop := d.choose(); {
	case stop != nil:
		return *stop
	case old != nil:
		return d.upgrade(old)
	case d.containers > 0:
		return refuse("", d.inContainer())
	case f.Unfit[data] != nil:
		return refuse("", d.dataInPlaceUnfit(f.Unfit[data]))
	case f.DataInPlace != nil:
		return d.useDataInPlace()
	}
	return d.fresh()
}

func refuse(screen, why string) Plan { return Plan{Action: Refuse, Screen: screen, Refusal: why} }

// sort fills in hops, twins, containers and std.
func (d *decider) sort() {
	byData := map[string]int{}
	for i := range d.Found.Installs {
		in := &d.Found.Installs[i]
		if in.Kind == hopsfind.InContainer {
			d.containers++
			continue
		}
		if at, ok := byData[in.DataDir]; ok && in.DataDir != "" {
			if better(in, d.hops[at]) {
				in, d.hops[at] = d.hops[at], in
			}
			d.twins = append(d.twins, in)
			continue
		}
		byData[in.DataDir] = len(d.hops)
		d.hops = append(d.hops, in)
	}
	var place []*hopsfind.Install
	for _, in := range d.hops {
		if d.inPlace(in) {
			place = append(place, in)
		}
	}
	for _, in := range place {
		if in.Service == serviceFile {
			d.std = in
			return
		}
	}
	if len(place) == 1 {
		d.std = place[0]
	}
}

// better reports whether a, rather than b, is the HOPS that really uses the data both are set to use.
func better(a, b *hopsfind.Install) bool {
	if running := cmp.Compare(min(a.PID, 1), min(b.PID, 1)); running != 0 {
		return running > 0
	}
	return a.Enabled && !b.Enabled
}

// serviceFile is the service of the HOPS in the standard place.
const (
	serviceFile = "hops.service"
	serviceName = "hops"
)

// inPlace reports whether a HOPS is in the standard place: its program is the standard one, or it uses the standard data
// folder. The one of the guide for 2.2.1 has its data in the program folder, so it is moved like any other.
func (d *decider) inPlace(in *hopsfind.Install) bool {
	return in.DataDir == d.Layout.Data() ||
		in.Program == d.Layout.Program() && (in.DataDir == "" || !inside(d.Layout.ProgramDir(), in.DataDir))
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
	if d.std != nil {
		return d.std, nil
	}
	switch {
	case len(d.hops) == 0:
		return nil, nil
	case len(d.hops) == 1:
		return d.hops[0], nil
	case !d.HasTerminal:
		p := refuse(d.list(), d.chooseByLine())
		return nil, &p
	case d.o.Pick >= 1 && d.o.Pick <= len(d.hops):
		return d.hops[d.o.Pick-1], nil
	}
	screen := d.list()
	if len(d.Found.Blocked) > 0 {
		screen += "\n" + d.couldntLook()
	}
	return nil, &Plan{Action: Choose, Screen: screen, Question: d.whichOne()}
}

// active reports whether a HOPS runs, or may start again by itself.
func active(in *hopsfind.Install) bool { return in.PID != 0 || in.Enabled || in.StartedBy != "" }

// newHOPSPort is the port every new HOPS starts on.
const newHOPSPort = 8080

// upgrade is the plan for a HOPS that was found.
func (d *decider) upgrade(in *hopsfind.Install) Plan {
	found := d.found(in)
	no := func(why string) Plan { return refuse(found, why) }
	inPlace := in == d.std || d.std == nil && d.inPlace(in)
	version, known := d.Versions[in.DataDir]
	known = known && in.DataDir != ""
	newer, comparable := Newer(version, d.Self)
	if known && newer {
		return refuse("", d.isNewer(in, version, inPlace))
	}
	if port, ok := d.Ports[in.DataDir]; d.o.Port != 0 && (!ok || port != d.o.Port) {
		return no(d.otherPort(in.DataDir, port))
	}
	older, _ := Newer(d.Self, version)
	same := inPlace && known && comparable && !older
	proper := in.Kind == hopsfind.SystemService && in.Service == serviceFile && in.Program == d.Layout.Program()
	if same && d.Healthy && proper {
		return Plan{Action: Nothing, Old: in, Screen: d.nothing(in), Host: in.Host}
	}
	if in.DataDir == "" {
		return no(d.dataFolderUnknown(in))
	}
	if in.Kind == hopsfind.UserService || in.StartedBy != "" {
		return no(d.startedByAnother(in))
	}
	for _, other := range d.twins {
		if other.DataDir == in.DataDir && active(other) {
			return no(d.sameData(in, other))
		}
	}
	for _, other := range d.hops {
		if in.Program == "" && other.DataDir == "" && active(other) {
			return no(d.mayBeUsing(in, other))
		}
		if !inPlace && other != in && d.inPlace(other) && (active(other) || other.Program == d.Layout.Program()) {
			return no(d.placeTaken(in, other))
		}
		if other != in && other.Kind == hopsfind.SystemService && other.Service == serviceFile { // the new one gets that name
			return no(d.nameTaken(in, other))
		}
	}
	data := d.Layout.Data()
	if in.DataDir != data && inside(data, in.DataDir) {
		return no(d.insideStandard(in))
	}

	p := Plan{Action: Move, Old: in, Host: in.Host}
	switch {
	case same:
		p.Action = Repair
	case inPlace:
		p.Action = UpgradeInPlace
		data = in.DataDir
	}
	size, measured := d.Sizes[in.DataDir]
	if why := d.Unfit[in.DataDir]; p.Action != Repair && (why != nil || !measured) {
		return no(d.unfit(in, why))
	}
	if why := d.Unfit[data]; p.Action == Move && why != nil {
		return no(d.dataInPlaceUnfit(why))
	}
	if holder := d.PortHolder[in.DataDir]; holder != "" {
		return no(d.portTaken(in.DataDir, holder))
	}
	needs := d.needs(p.Action, data, size.Room)
	p.NeedBytes = needs[0].bytes
	unknown, short := d.room(needs)
	if short != nil {
		return no(d.noRoom(*short, size.Room > 0 && p.Action != Repair))
	}
	lost := d.notCarried(in, inPlace)
	for _, l := range lost {
		p.NotCarried = append(p.NotCarried, l.text)
	}
	p.Screen = found + "\n" + d.willDo(p.Action, in, data, size, same) + d.notes(in, p.Action, size, lost, unknown)
	return d.ask(p, nil)
}

func (d *decider) useDataInPlace() Plan {
	data := d.Layout.Data()
	return d.withoutHOPS(Plan{Action: UseDataInPlace}, data, *d.DataInPlace, nil)
}

// fresh is the plan when no HOPS and no data were found. A service that is called hops and whose program is gone (its
// disk isn't connected, say) may be one all the same.
func (d *decider) fresh() Plan {
	var gone []string
	for _, line := range d.Found.Looked {
		if strings.HasPrefix(line, "service hops") && strings.Contains(line, ": its program isn't there (") {
			gone = append(gone, line)
		}
	}
	return d.withoutHOPS(Plan{Action: FreshInstall}, "", Tree{}, gone)
}

// withoutHOPS is the plan for a new HOPS; with is the data it starts with, "" for none, and gone as for ask.
func (d *decider) withoutHOPS(p Plan, with string, size Tree, gone []string) Plan {
	if port := cmp.Or(d.Ports[with], newHOPSPort); d.o.Port != 0 && d.o.Port != port {
		return refuse("", d.otherPort(with, port))
	}
	if holder := d.PortHolder[with]; holder != "" {
		return refuse("", d.portTaken(with, holder))
	}
	needs := d.needs(p.Action, d.Layout.Data(), size.Room)
	p.NeedBytes = needs[0].bytes
	unknown, short := d.room(needs)
	if short != nil {
		return refuse("", d.noRoom(*short, size.Room > 0))
	}
	if p.Action == FreshInstall {
		p.Screen = d.noneFound(d.HasTerminal && !d.o.Yes && len(gone) == 0)
	} else {
		p.Screen = d.onlyData(size)
	}
	p.Screen += "\n" + d.willDo(p.Action, nil, d.Layout.Data(), size, false) + d.notes(nil, p.Action, size, nil, unknown)
	return d.ask(p, gone)
}

// ask adds the question to a plan, or refuses it when it needs an answer that nobody is there to give. gone has a line for
// each service that may be a HOPS whose program isn't there. --yes was said without knowing of that, or of a place that
// couldn't be looked at, so it doesn't answer for them.
func (d *decider) ask(p Plan, gone []string) Plan {
	if len(d.Found.Blocked) > 0 {
		p.Screen += "\n" + d.couldntLook()
	}
	if len(gone) > 0 {
		p.Screen += "\n" + d.programGone(gone)
	}
	switch {
	case len(d.Found.Blocked)+len(gone) > 0 && !d.HasTerminal:
		return refuse(p.Screen, d.nobodyToAsk())
	case len(d.Found.Blocked)+len(gone) > 0:
		p.Question = "Go ahead anyway? [y/N]"
	case d.o.Yes:
	case d.HasTerminal:
		p.Question = "Go ahead? [y/N]"
	case p.Action == Move:
		return refuse(p.Screen, d.moveNeedsYes())
	}
	return p
}

// ---- room on the disks ----

// need is the free space needed in a folder.
type need struct {
	folder string
	bytes  int64
}

// needs is the free space each folder needs, the one with the new HOPS's data in it first. size is the data to copy, and
// target where the new HOPS keeps it. HOPS makes a safety backup as it updates the data, which is why it counts twice.
func (d *decider) needs(a Action, target string, size int64) []need {
	program := need{d.Layout.ProgramDir(), d.SelfSize + spare}
	if a == Repair {
		return []need{program}
	}
	most := 2*size + program.bytes
	beside := filepath.Dir(target)
	if !d.Fixed[target] {
		return []need{{beside, most}, program}
	}
	// What is there now stays until what takes its place is whole, and both are copied by way of the folder beside it.
	extra := int64(0)
	switch {
	case a != Move:
		extra = 2 * size
	case d.DataInPlace != nil:
		extra = size + d.DataInPlace.Room
	}
	if extra == 0 {
		return []need{{target, most}, program}
	}
	if one := d.Disks[target]; one == "" || d.Disks[beside] == "" || one == d.Disks[beside] {
		return []need{{target, most + extra}, program}
	}
	return []need{{target, most}, {beside, extra}, program}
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

// ownUnitMark begins the first line of every service file that a HOPS installer wrote.
const ownUnitMark = "# Written by HOPS"

// notCarried lists what isn't ordinary in how a HOPS is started. --data and --host are carried over, and --frontend was
// HOPS 2's own. The changes made to HOPS's own service with "systemctl edit" stay.
func (d *decider) notCarried(in *hopsfind.Install, inPlace bool) []lostLine {
	unit := d.Units[in.Service]
	ours := inPlace && in.Service == serviceFile && strings.Contains(unit, ownUnitMark)
	var lost []lostLine
	if !ours {
		for _, option := range otherOptions(in.Args) {
			lost = append(lost, lostLine{"", option})
		}
	}
	if in.Kind != hopsfind.SystemService {
		return lost
	}
	for _, l := range readUnitLines(unit) {
		if (l.dropIn && ours) || l.ordinary(in, d.Layout.Data()) {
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

// secretName is a name whose value isn't shown: a password or a key could be in it.
var secretName = regexp.MustCompile(`(?i)pass|secret|token|key|credential|auth`)

// withoutSecret is text, or as much of it as can be shown when it, or its name, is one of a password or a key.
func withoutSecret(name, text string) string {
	if !secretName.MatchString(name + " " + text) {
		return text
	}
	if shown, _, ok := strings.Cut(text, "="); ok {
		return shown + "=(not shown here)"
	}
	return "(not shown here)"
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
	case "ExecStart": // its options are looked at on their own; a script does more than start HOPS
		words := strings.Fields(strings.NewReplacer(`"`, "", "'", "").Replace(l.value))
		return in.Program == "" || strings.Contains(l.value, in.Program) ||
			len(words) > 0 && filepath.Base(words[0]) == filepath.Base(in.Program)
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
