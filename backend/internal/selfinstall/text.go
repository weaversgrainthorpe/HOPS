package selfinstall

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Every word of `hops install` that says what was found, what will happen, or why nothing does. A screen says what was
// found, how much it matters, what was or wasn't changed, and exactly what to type next.

// releases is where install.sh is fetched from.
const releases = "https://github.com/weaversgrainthorpe/HOPS/releases/"

// guide is the guide to installing and upgrading HOPS.
const guide = "https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY.md"

// guideLinuxFirewall is where it has the line that lets HOPS through the firewall of a Linux computer.
const guideLinuxFirewall = guideDetails + "#linuxs-firewall"

// guideDetails is the second document, guideDocker where it has the steps to upgrade a HOPS that runs in Docker, and
// guideGoingBack where it has the ones to go back to the HOPS from before.
const (
	guideDetails   = "https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md"
	guideDocker    = guideDetails + "#upgrade-with-docker"
	guideGoingBack = guideDetails + "#going-back"
)

// aFolder and anAddress stand in a line for what only the admin can fill in.
const (
	aFolder   = "<data_folder>"
	anAddress = "<address>"
)

// line is a line to type that runs this command, with its options.
type line struct {
	on                       System
	url, version, host, from string
	yes                      bool
}

func (l line) String() string { return l.on.words().command(l) }

// again is the line with what was typed this time. --port isn't repeated: HOPS has its own.
func (d *decider) again() line {
	return line{on: d.Layout.On, url: d.o.URL, version: d.o.Version, host: d.o.Host, from: d.o.From, yes: d.o.Yes}
}

// sys is what is typed and named otherwise on each system.
func (d *decider) sys() systemWords { return d.Layout.On.words() }

// from is the line for the data in folder, which is in's. That may be all that is found then, so the line has in's --host.
func (d *decider) from(folder string, in *hopsfind.Install) line {
	l := d.again()
	l.from, l.host = folder, cmp.Or(l.host, in.Host)
	return l
}

// ---- how a screen is made ----

// prose is text that is already as it should be shown, and may be broken over lines.
type prose string

// heldSpace stands for a space where a line mustn't end: in the name of a folder, say.
const heldSpace = "\x00"

// words is fmt.Sprintf for a screen: a string is a name that came from this computer, so it is put through
// hopsfind.Shown and stays on one line; prose is put in as it is.
func words(format string, a ...any) prose {
	for i, v := range a {
		switch v := v.(type) {
		case string:
			a[i] = strings.ReplaceAll(hopsfind.Shown(v), " ", heldSpace)
		case error:
			a[i] = hopsfind.Shown(v.Error())
		}
	}
	return prose(fmt.Sprintf(format, a...))
}

// widest is how long a line gets before it goes on on the next.
const widest = 90

// wide is how much of a line a text takes. The tests don't count the temporary folder that they work in.
var wide = utf8.RuneCountInString

// page is a screen under way.
type page struct{ strings.Builder }

// gap leaves a line empty, unless the screen starts here.
func (p *page) gap() {
	if p.Len() > 0 {
		p.WriteString("\n")
	}
}

// put writes text with first before its first line and as many spaces before the others.
func (p *page) put(first string, text prose) {
	line, empty := first, true
	for _, word := range strings.Fields(string(text)) {
		word = strings.ReplaceAll(word, heldSpace, " ")
		if !empty && wide(line)+1+wide(word) > widest {
			p.WriteString(line + "\n")
			line, empty = strings.Repeat(" ", utf8.RuneCountInString(first)), true
		}
		if !empty {
			line += " "
		}
		line, empty = line+word, false
	}
	p.WriteString(line + "\n")
}

func (p *page) say(format string, a ...any) { p.put("", words(format, a...)) }

// under is a line that belongs to the one before it.
func (p *page) under(format string, a ...any) { p.put("  ", words(format, a...)) }

// run is a line to type.
func (p *page) run(command string) { p.WriteString("  " + command + "\n") }

func (p *page) runLines(lines ...typed) {
	for _, l := range lines {
		p.run(string(l))
	}
}

// whyHost is why the line for in, right above it, has a --host that the admin didn't type, "" if it has none.
func (d *decider) whyHost(in *hopsfind.Install) prose {
	if in.Host == "" || d.o.Host != "" {
		return ""
	}
	return words("The line has --host %s because your old HOPS is started with that. So the new one %s.", in.Host, answersOn(in.Host, "keeps answering"))
}

func (d *decider) hostKept(p *page, in *hopsfind.Install) {
	if why := d.whyHost(in); why != "" {
		p.gap()
		p.put("", why)
	}
}

// answersOn is "answers only on that address", in the words for doing it.
func answersOn(host, answers string) prose {
	if slices.Contains([]string{"0.0.0.0", "::", "[::]"}, host) {
		return prose(answers + " on every address of this computer")
	}
	return prose(answers + " only on that address")
}

// step is one thing for the admin to do: text, and lines to type (typed) between it.
type step []any

type typed string

// steps numbers the steps. A single one has no number.
func (p *page) steps(steps ...step) {
	text, line := "     ", "       "
	if len(steps) == 1 {
		text, line = "  ", "    "
	}
	for i, s := range steps {
		first := text
		if len(steps) > 1 {
			first = fmt.Sprintf("  %d. ", i+1)
		}
		for n, part := range s {
			switch part := part.(type) {
			case prose:
				p.put(first, part)
			case typed:
				if n > 0 {
					first = line
				}
				p.WriteString(first + string(part) + "\n")
			}
			first = text
		}
	}
}

// done is the screen, its last line ended.
func (p *page) done() string { return p.String() }

// list is "a", "a and b", "a, b and c".
func list(parts []prose) prose {
	all := prose("")
	for i, part := range parts {
		switch {
		case i == 0:
		case i == len(parts)-1:
			all += " and "
		default:
			all += ", "
		}
		all += part
	}
	return all
}

// ---- the words for a moment, a size, a HOPS ----

// day is "27 December 2026", in this computer's time zone (hopstime's, before a HOPS has set its own).
func day(t time.Time) prose {
	t = t.In(hopstime.Zone())
	return words("%d %s %d", t.Day(), t.Month().String(), t.Year())
}

// moment is "27 December 2026 at 14:05". It says so when this computer's zone isn't known and the time is UTC.
func moment(t time.Time) prose {
	zone := prose("")
	if hopstime.Current().Computer == "" {
		zone = " UTC"
	}
	return words("%s at %s%s", day(t), hopstime.Clock(t), zone)
}

// sizeWords is a size in whole MB, as HOPS's own pages count them, rounded up.
func sizeWords(n int64) prose { return megabytes((n + settings.MB - 1) / settings.MB) }

// freeWords is a size rounded down: what is free is never said to be more than it is.
func freeWords(n int64) prose { return megabytes(n / settings.MB) }

func megabytes(n int64) prose { return prose(counted.Text(int(n)) + " MB") }

// takesMinutes: copying this much can take several minutes. A Raspberry Pi Zero 2 W needs about 1 minute
// for 250 MB.
func takesMinutes(size int64) bool { return size >= 250*settings.MB }

// copying says how much is copied, when that is known, and that much of it takes a while.
func copying(size int64) prose {
	switch {
	case size == 0:
		return "Copying your data."
	case takesMinutes(size):
		return words("Copying your data (%s). This can take several minutes.", sizeWords(size))
	}
	return words("Copying your data (%s).", sizeWords(size))
}

func folderOf(in *hopsfind.Install) string { return filepath.Dir(in.Program) }

// accountOf is who runs a HOPS.
func accountOf(in *hopsfind.Install) prose {
	if in.User == "" {
		return "the account that starts it"
	}
	return words("the account %s", in.User)
}

// called is a HOPS with its version, if that is known.
func (d *decider) called(in *hopsfind.Install) prose {
	if v := d.Versions[in.DataDir]; v != "" && in.DataDir != "" {
		return words("HOPS %s", v)
	}
	return "HOPS"
}

// how says how a HOPS is started: "It runs as the service hops".
func (d *decider) how(in *hopsfind.Install) prose {
	switch {
	case in.Kind == hopsfind.UserService && d.offForGood(in):
		return words("It is the service %s of %s, which is turned off", d.Layout.On.bareName(in.Service), accountOf(in))
	case in.Kind == hopsfind.UserService && in.PID == 0:
		return words("It is the service %s of %s, which isn't running", d.Layout.On.bareName(in.Service), accountOf(in))
	case in.Kind == hopsfind.UserService:
		return words("It runs as the service %s of %s", d.Layout.On.bareName(in.Service), accountOf(in))
	case isCron(in.StartedBy):
		return "It was started by cron"
	case isTask(in.StartedBy):
		return "It was started by " + taskScheduler
	case in.StartedByUserService:
		return words("It was started from the service %s of %s", d.Layout.On.bareName(in.StartedBy), accountOf(in))
	case in.StartedBy != "":
		return words("It was started by the service %s", d.Layout.On.bareName(in.StartedBy))
	case in.Kind == hopsfind.ByHand:
		return "It was started by hand"
	case in.PID == 0:
		return words("It is the service %s, which isn't running", d.serviceFound(in))
	}
	return words("It runs as the service %s", d.serviceFound(in))
}

// serviceFound is what a service is called. Windows shows its own one by another name than the one to type.
func (d *decider) serviceFound(in *hopsfind.Install) string {
	if l := d.Layout; l.On == Windows && strings.EqualFold(in.Service, l.Service()) {
		return named(l.ServiceShown()) + " (" + in.Service + ")"
	}
	return d.Layout.On.bareName(in.Service)
}

// noVersion says why a HOPS was found without its version, "" when it is known, or its data folder isn't either.
func (d *decider) noVersion(in *hopsfind.Install) prose {
	switch {
	case in.DataDir == "" || d.Versions[in.DataDir] != "":
		return ""
	case in.PID == 0:
		return ". Its version can't be read until it runs."
	}
	return ". Its version couldn't be read."
}

// whyNoVersion is the line under it, "" for none.
func (d *decider) whyNoVersion(in *hopsfind.Install) prose {
	if in.PID == 0 || d.noVersion(in) == "" {
		return ""
	}
	return words("%s", cmp.Or(d.NoVersion[in.DataDir], "It isn't answering."))
}

// found is what begins every screen about a HOPS that was found.
func (d *decider) found(in *hopsfind.Install) string {
	var p page
	if in.Program == "" {
		p.say("Found HOPS data in %s, the folder given with --from", in.DataDir)
		p.under("No HOPS that uses it was found here, so its version isn't known")
		return p.done()
	}
	p.say("Found %s in %s%s", d.called(in), folderOf(in), d.noVersion(in))
	if why := d.whyNoVersion(in); why != "" {
		p.under("%s", why)
	}
	if in.DataDir == "" {
		p.under("%s, and its data folder couldn't be told", d.how(in))
	} else {
		p.under("%s, and its data is in %s", d.how(in), in.DataDir)
	}
	return p.done()
}

// ---- what will happen ----

// notAtStart comes before the line for bootOn.
const notAtStart prose = "It doesn't start with this computer. If you want it to, type:"

func (d *decider) nothing(in *hopsfind.Install) string {
	var p page
	p.say("HOPS %s is already installed and running, so nothing was changed.", d.Self)
	if !in.Enabled {
		p.gap()
		p.put("", notAtStart)
		p.runLines(d.sys().service(bootOn, d.Layout.itsService()))
	}
	d.alsoFound(&p, in, Nothing)
	if len(d.others(in)) == 0 { // one that is started by hand is only found while it runs, and it can't while this one has its port
		l := d.again()
		l.from = aFolder
		p.gap()
		p.say("Are the dashboards of an older version of HOPS missing here? To bring them in, in place of the dashboards in this HOPS, type this with that version's data folder "+
			"in place of %s. That is the folder with the file hops.db in it. Keep the quotes. The command then says what has to be done first:", prose(aFolder))
		p.run(l.String())
	}
	return p.done()
}

func (d *decider) noneFound(asks bool) string {
	var p page
	switch {
	case len(d.Found.Blocked) > 0:
		p.say("No HOPS was found in the places that could be looked at, so this installs a new one.")
	case asks:
		p.say("No HOPS was found on this computer, so this installs a new one. If you do have one here, answer n, start it, " +
			"and run this command again.")
	default:
		p.say("No HOPS was found on this computer, so this installs a new one.")
	}
	return p.done()
}

// onlyProgram: a program is in the standard place, and no HOPS was found that it could be of.
func (d *decider) onlyProgram(in *hopsfind.Install) bool {
	return d.ProgramThere && len(d.others(in)) == 0
}

func (d *decider) onlyData(in *hopsfind.Install, size Tree) string {
	var p page
	no := prose(", but no HOPS program")
	switch {
	case d.onlyProgram(in):
		no = words(", and a HOPS program in %s, but no service that starts it", d.Layout.ProgramDir())
	case len(d.others(in)) > 0:
		no = ", but no HOPS that uses it"
	}
	when := prose("")
	if !size.Newest.IsZero() {
		when = words(", last changed on %s", day(size.Newest))
	}
	p.say("Found your HOPS data in %s%s%s. This installs HOPS %s and uses that data.", d.Layout.Data(), when, no, d.Self)
	return p.done()
}

// willDo is the numbered list, and what becomes of what was there. in is nil when there was no HOPS.
func (d *decider) willDo(a Action, in *hopsfind.Install, data string, size Tree) string {
	var steps []prose
	if a == Move && d.DataInPlace != nil {
		when := prose("")
		if !d.DataInPlace.Newest.IsZero() {
			when = words(", last changed on %s", moment(d.DataInPlace.Newest))
		}
		what := prose("the other HOPS data that is")
		if !d.HasDatabase[data] {
			what = "what is"
		}
		steps = append(steps, words("Set aside %s in %s now%s. It is kept, in a new folder beside it.", what, data, when))
	}
	kept := Previous(data)
	switch a {
	case Move:
		steps = append(steps, words("Copy your data to %s (%s)", data, sizeWords(size.Room)))
	case UpgradeInPlace, UseDataInPlace:
		steps = append(steps, words("Copy your data to %s (%s)", kept, sizeWords(size.Room)))
	}
	start := prose("Start HOPS, now and whenever this computer starts")
	if in != nil && in.Kind != hopsfind.SystemService && in.Program != "" {
		start = "Start HOPS as a service, now and whenever this computer starts. You no longer start it yourself."
	}
	switch a {
	case FreshInstall:
		steps = append(steps, words("Put HOPS %s in %s, and its data in %s", d.Self, d.Layout.ProgramDir(), data))
	case Repair:
		steps = append(steps, words("Put HOPS %s and its service in place again", d.Self))
	default:
		steps = append(steps, words("Put HOPS %s in %s", d.Self, d.Layout.ProgramDir()))
	}
	steps = append(steps, start, "Check that it opens")
	if in != nil && in.PID != 0 {
		steps = slices.Insert(steps, 0, d.sys().willStop(in, len(steps)+1))
	}

	var p page
	if a == Repair {
		p.say("That is the version this command installs, but %s.", d.wrong(in))
		p.gap()
	}
	p.say("This will:")
	for i, s := range steps {
		p.put(fmt.Sprintf("  %d. ", i+1), s)
	}
	switch {
	case a == Repair:
		p.say("Your data isn't changed.")
	case a == Move && in.Program == "":
		p.say("Your old data stays where it is. If a HOPS that uses it still starts by itself somewhere, turn that one off, " +
			"or you'll have 2.")
	case a == Move && in.Program == d.Layout.Program():
		p.say("Your old data stays where it is, and your old HOPS is kept in %s, so you can go back.", d.Layout.Kept())
	case a == Move:
		p.say("Your old HOPS and its data stay where they are, so you can go back.")
	case a == UpgradeInPlace:
		p.say("The HOPS you have now is kept, with that copy of its data, so you can go back. If one is kept from an earlier " +
			"upgrade, it is deleted once the new one works.")
	case a == UseDataInPlace:
		p.say("The copy is your data as it is now, in case you need it. If a copy is kept there from an earlier upgrade, it is " +
			"deleted once the new HOPS works.")
	}
	return p.done()
}

// wrong is what is wrong with a HOPS of this version.
func (d *decider) wrong(in *hopsfind.Install) prose {
	switch {
	case in.PID == 0:
		return "it isn't running"
	case !d.Healthy:
		return "it isn't answering as it should"
	case d.otherHost(in):
		return words("it isn't started with --host %s", d.o.Host)
	}
	return words("it isn't run by the service %s", d.Layout.ServiceShown())
}

// notes are what else the admin should know before answering, each with an empty line before it. with is the data folder of
// the old HOPS, "" if there is none.
func (d *decider) notes(plan Plan, in *hopsfind.Install, with string, size Tree, lost []lostLine, unknown []need) string {
	var p page
	a := plan.Action
	d.aboutHost(&p, in)
	if _, known := d.Ports[with]; !known && with != "" {
		p.WriteString("\n")
		p.say("Couldn't find out which port your HOPS is set to, so this can't check that no other program uses it. If one does, the new " +
			"HOPS can't open, and this puts everything back as it was.")
		p.whyNot(d.NoPort[with])
	}
	if in != nil {
		d.aboutStart(&p, in, lost)
	}
	if a == UseDataInPlace && d.onlyProgram(in) {
		p.WriteString("\n")
		p.say("The HOPS program that is in %s now is kept in %s.", d.Layout.ProgramDir(), d.Layout.Kept())
	}
	if plan.KeepUnit && !d.unitGone() { // programGone says it of that one
		d.aboutKeptUnit(&p, in)
	}
	for _, left := range size.LeftOut {
		if a == Repair {
			break
		}
		p.WriteString("\n")
		p.say("%s isn't copied: that folder is the disk's own, not HOPS's. It stays where it is.", left)
	}
	for _, n := range unknown {
		p.WriteString("\n")
		p.say("Couldn't find out how much room is free on the disk that holds %s. This needs %s there. If there is less, "+
			"it stops partway and puts everything back as it was.", n.folder, sizeWords(n.bytes))
		p.whyNot(d.NoRoom[n.folder])
	}
	d.alsoFound(&p, in, a)
	return p.done()
}

// whyNot puts the reason under a line that says that something couldn't be found out, if there is more to say.
func (p *page) whyNot(reason string) {
	if reason != "" {
		p.under("%s", reason)
	}
}

// aboutHost is where the new HOPS answers, when it isn't everywhere by itself.
func (d *decider) aboutHost(p *page, in *hopsfind.Install) {
	old := ""
	if in != nil {
		old = in.Host
	}
	switch {
	case d.o.Host != "":
		p.WriteString("\n")
		until := prose("")
		if old != "" && d.otherHost(in) {
			until = words(" Until now it was --host %s.", old)
		}
		p.say("The new HOPS is started with --host %s, as you asked, so it %s.%s", d.o.Host, answersOn(d.o.Host, "answers"), until)
	case old != "":
		p.WriteString("\n")
		p.say("Your HOPS is started with --host %s, so it %s. The new one does too.", old, answersOn(old, "answers"))
	}
}

// aboutKeptUnit is what becomes of a service hops that isn't that of the HOPS to upgrade, and is off.
func (d *decider) aboutKeptUnit(p *page, in *hopsfind.Install) {
	p.WriteString("\n")
	old := d.oldService(in)
	if d.OtherService != nil && d.OtherService.FileOnly {
		p.say("%s is left from a HOPS that was here before. There is no service of it any more. The file is kept in %s.", d.Layout.Unit(), d.Layout.Kept())
		return
	}
	if d.OtherService != nil || old == nil {
		p.say("There is already a service called %s here, which is off%s. The new HOPS takes that name. The old service's %s in %s.",
			d.Layout.ServiceShown(), d.whatItStarts(), d.fileIsKept(), d.Layout.Kept())
		return
	}
	data := prose("")
	switch {
	case old.DataDir == "":
		data = words(" Where that one keeps its data couldn't be told%s.", d.whyUnknown(old))
	case in == nil || !d.sameFolder(old.DataDir, in.DataDir):
		data = words(" That one is set to keep its data in %s, which the new one doesn't use.", old.DataDir)
	}
	p.say("The new HOPS takes the place of the service %s, which is off.%s The old service's %s in %s.", d.Layout.ServiceShown(), data, d.fileIsKept(), d.Layout.Kept())
}

// fileIsKept is what is kept of the service hops that is there.
func (d *decider) fileIsKept() prose {
	if slices.ContainsFunc(readUnitLines(d.Units[d.Layout.Service()]), func(l unitLine) bool { return l.dropIn }) {
		return "file and the changes made to it are kept"
	}
	return "file is kept"
}

// whatItStarts is " and starts /home/sam/start.sh", of OtherService.
func (d *decider) whatItStarts() prose {
	if d.OtherService == nil || d.OtherService.Starts == "" {
		return ""
	}
	return words(" and starts %s", withoutSecret("ExecStart", d.OtherService.Starts))
}

// aboutStart is what changes in how HOPS is started.
func (d *decider) aboutStart(p *page, in *hopsfind.Install, lost []lostLine) {
	if in.Kind == hopsfind.SystemService {
		d.sys().oldService(p, d.Layout, in, lost, d.Units[in.Service] != "")
		return
	}
	if in.Program != "" && !(in.Kind == hopsfind.UserService && d.offForGood(in)) { // what started that one is turned off
		p.WriteString("\n")
		p.say("If something starts that HOPS for you, such as %s, take that out before you go ahead. Otherwise 2 of "+
			"them will run.", d.sys().starts())
	}
	p.lostOptions(lost)
}

// lostOptions are the words of HOPS's own command that the new one isn't started with.
func (p *page) lostOptions(lost []lostLine) {
	first := true
	for _, l := range lost {
		if l.section != "" {
			continue
		}
		if first {
			p.WriteString("\n")
			p.say("Your HOPS is started with these words too. The new one isn't, and works without them:")
			first = false
		}
		p.WriteString("    " + hopsfind.Shown(l.text) + "\n")
	}
}

// staysOff is what a Mac and Windows say of the old service. Its file or its settings aren't read for what else they set.
func (p *page) staysOff(l Layout, in *hopsfind.Install, lost []lostLine) {
	if !l.isService(in) {
		p.WriteString("\n")
		p.say("The new service is called %s. The old one, %s, stays where it is, turned off. Anything else that it set, such as a log file or "+
			"another account, isn't carried over. HOPS works without it.", l.ServiceShown(), in.Service)
	}
	p.lostOptions(lost)
}

// alsoFound names every other HOPS that was found. What a new one writes over is no other's: inTheWay has seen to that.
func (d *decider) alsoFound(p *page, in *hopsfind.Install, a Action) {
	for _, other := range d.others(in) {
		if other.Program == "" || in != nil && d.itsOldService(in, other, d.o.From != "") {
			continue
		}
		p.WriteString("\n")
		switch {
		case a != Nothing && in != nil && in.Program == other.Program && other.Program == d.Layout.Program():
			p.say("Also found: another HOPS that uses the same program, with its data in %s. %s. It is upgraded too, the next time it "+
				"starts.", cmp.Or(other.DataDir, "a folder that couldn't be told"), d.how(other))
		case a != Nothing && in != nil && !d.sameFolder(in.DataDir, other.DataDir) && len(d.writesOver(in, other)) > 0:
			p.say("Also found: the service %s, which is off, and is set to use %s. The new HOPS needs that too. Leave it off, or you would have 2 copies of HOPS.",
				d.Layout.On.bareName(other.Service), list(d.writesOver(in, other)))
		case in != nil && d.sameFolder(in.DataDir, other.DataDir):
			p.say("Also found: the service %s, which is off, and is set to use the same data. Leave it off, or you would have 2 copies of HOPS.",
				d.Layout.On.bareName(other.Service))
		default:
			p.say("Also found, and left alone: %s in %s.", d.called(other), folderOf(other))
			if version := d.Versions[other.DataDir]; a == Nothing && other.DataDir != "" && other.Program != in.Program && version != d.Self && !d.newerThanThis(version) {
				p.say("To bring that one's dashboards in, in place of the dashboards in this HOPS, type this. The command then says what has to be done first:")
				p.run(d.from(other.DataDir, other).String())
				d.hostKept(p, other)
			}
		}
	}
	d.inContainers(p, in)
}

func (d *decider) inContainers(p *page, in *hopsfind.Install) {
	if d.containers == 0 {
		return
	}
	p.WriteString("\n")
	if in != nil && in.Program == "" {
		p.say("HOPS also runs in a container on this computer. If that one uses %s, stop it before you go ahead: the data mustn't "+
			"change while it is copied.", in.DataDir)
		return
	}
	p.say("HOPS also runs in a container on this computer. That one is left alone.")
}

// couldntLook lists the places where a HOPS could be that wasn't found. first is how to stop at the question that follows
// ("answer n, "), "" if there is none.
func (d *decider) couldntLook(first prose) string {
	var p page
	p.say("Couldn't look everywhere, so a HOPS could have been missed here:")
	for _, place := range d.Found.Blocked {
		p.under("%s", prose(place))
	}
	if d.HasTerminal {
		p.say("If you have a HOPS there, %sstart it, and run this command again.", first)
	}
	return p.done()
}

// programGone lists the services called hops whose program isn't there.
func (d *decider) programGone() string {
	var p page
	p.say("This may be a HOPS on a disk that isn't connected:")
	for _, line := range d.gone {
		p.under("%s", prose(line))
	}
	if d.HasTerminal {
		p.say("If it is, answer n, connect the disk, and run this command again. If you deleted that HOPS, answer y.")
	}
	if d.unitGone() && d.Layout.On == Windows && d.Units[d.Layout.Service()] == "" { // a service there needs no file
		p.say("The new HOPS takes the place of the service %s.", d.Layout.ServiceShown())
	} else if d.unitGone() {
		p.say("The new HOPS takes the place of the service %s. The old service's %s in %s.", d.Layout.ServiceShown(), d.fileIsKept(), d.Layout.Kept())
	}
	return p.done()
}

// toChooseFrom is the HOPS there are to choose from.
func (d *decider) toChooseFrom() string {
	var p page
	p.say("Found %s of HOPS on this computer:", prose(counted.Words(len(d.hops), "copy", "copies")))
	for i, in := range d.hops {
		p.gap()
		p.put(fmt.Sprintf("  %d. ", i+1), words("%s in %s%s", d.called(in), folderOf(in), d.noVersion(in)))
		if why := d.whyNoVersion(in); why != "" {
			p.put("     ", why)
		}
		p.put("     ", d.how(in))
		if in.DataDir == "" {
			p.put("     ", "Its data folder couldn't be told")
			continue
		}
		when := prose("")
		if size := d.Sizes[in.DataDir]; !size.Newest.IsZero() {
			when = words(", last changed on %s", moment(size.Newest))
		}
		p.put("     ", words("Its data is in %s%s", in.DataDir, when))
	}
	p.gap()
	if len(d.hops) == 2 {
		p.say("Only the one you choose is upgraded. The other is left alone.")
	} else {
		p.say("Only the one you choose is upgraded. The others are left alone.")
	}
	d.inContainers(&p, nil)
	return p.done()
}

func (d *decider) whichOne() string {
	if d.o.Pick < 0 {
		return fmt.Sprintf("That isn't a number in the list. Type a number from 1 to %d, or q to stop.", len(d.hops))
	}
	if d.o.Pick != 0 {
		return fmt.Sprintf("There is no number %d in the list. Type a number from 1 to %d, or q to stop.", d.o.Pick, len(d.hops))
	}
	return "Which one do you want to upgrade? Type its number, or q to stop."
}

// neverFinishedCopy is for a data folder that an earlier run was writing when it was cut off.
func neverFinishedCopy(folder string) string {
	var p page
	p.say("An earlier run of this command was cut off while it was putting data in %s, so what is there now isn't complete.", folder)
	p.gap()
	p.say("This first makes it complete: it finishes that step, or undoes it. HOPS is off meanwhile. Then it looks again at what is on this computer, and says what " +
		"it will do about it.")
	return p.done()
}

// ---- why nothing happens ----

// oldOne is the HOPS to upgrade, in a step.
const oldOne prose = "your old HOPS"

// turnOff is how the admin stops a HOPS that this command can't, or mustn't, stop by itself, and keeps it from starting
// again. which is what a step calls it. None if it is off.
func turnOff(on System, in *hopsfind.Install, which prose) []step {
	w := on.words()
	stop := "Stop " + which
	off := stop + ", and keep it from starting again"
	switch {
	case in.Kind == hopsfind.UserService:
		return []step{{words("%s. In a terminal, signed in as %s and without sudo, type:", off, accountOf(in)), w.service(bootOffNow, serviceIn(in))}}
	case isCron(in.StartedBy):
		return cronOff(in, stop)
	case isTask(in.StartedBy):
		return taskOff(in, stop)
	case in.StartedByUserService:
		return []step{{words("%s. If it was started in a terminal window, press Ctrl+C in that window. If not, in a terminal, "+
			"signed in as %s and without sudo, type:", off, accountOf(in)), w.service(bootOffNow, aService{name: in.StartedBy, own: true})}}
	case in.StartedBy != "":
		return []step{{words("%s. If the service %s does nothing but start HOPS, type:", off, on.bareName(in.StartedBy)), w.service(bootOffNow, aService{name: in.StartedBy}),
			words("If it does other things too, that would stop them as well. Take HOPS out of what it starts instead, and then type:"), w.kill(in.PID)}}
	case in.Kind == hopsfind.SystemService && active(in):
		return []step{{off + ":", w.service(bootOffNow, serviceIn(in))}}
	case in.PID != 0:
		return []step{w.stopByHand(stop, in.PID)}
	}
	return nil
}

// upgradeFrom is the last step: this command, for the data in folder, which is in's.
func (d *decider) upgradeFrom(folder string, in *hopsfind.Install) step {
	return step{prose("Upgrade it:"), typed(d.from(folder, in).String())}
}

func (d *decider) isNewer(in *hopsfind.Install, version string) string {
	var p page
	p.say("This computer has HOPS %s, which is newer than HOPS %s, the one this command installs. Nothing was changed, and "+
		"there is nothing you need to do.", version, d.Self)
	p.under("It is in %s, and its data is in %s", folderOf(in), in.DataDir)
	return p.done()
}

// portSetting is where HOPS's port is changed.
const portSetting prose = "Settings › Global settings › Server › Port HOPS answers on"

// listenSetting is where it is chosen whether other computers can open HOPS.
const listenSetting prose = "Settings › Global settings › Server › Listen on"

// otherPort refuses a --port that isn't HOPS's own. data is its data folder, "" for a new HOPS, and port its own, if that is
// known.
func (d *decider) otherPort(data string, port int, known bool) string {
	var p page
	const change = "open HOPS and go to %s. Type the new port there, and click Restart HOPS at the top of that page."
	switch {
	case data == "":
		p.say("You asked for port %d, but a new HOPS always starts on %d. Nothing was changed.", d.o.Port, port)
		p.gap()
		p.say("Install it first:")
		p.run(d.again().String())
		p.gap()
		p.say("Then "+change, portSetting)
		return p.done()
	case !known:
		p.say("You asked for port %d, but this command doesn't change HOPS's port, and it couldn't find out which one HOPS is set to. Nothing was changed.", d.o.Port)
		p.whyNot(d.NoPort[data])
	default:
		p.say("You asked for port %d, but HOPS is set to %d, and this command doesn't change that. Nothing was changed.", d.o.Port, port)
	}
	p.gap()
	p.say("To change its port, "+change, portSetting)
	p.gap()
	if known {
		p.say("To upgrade HOPS and keep it on %d, type:", port)
	} else {
		p.say("HOPS keeps its port when it is upgraded. To upgrade it, type:")
	}
	p.run(d.again().String())
	return p.done()
}

// badHost refuses a --host that HOPS couldn't be started with; in is the HOPS that has it, nil when it was typed.
func (d *decider) badHost(in *hopsfind.Install) string {
	var p page
	l := d.again()
	if in == nil || d.o.Host != "" {
		p.say("You asked for --host %s, but that isn't an address or a name of a computer. Nothing was changed.", d.o.Host)
	} else {
		p.say("That HOPS is started with --host %s, which isn't an address or a name of a computer, so the new one can't be started with it. "+
			"Nothing was changed.", in.Host)
		l = d.from(in.DataDir, in)
	}
	p.gap()
	p.say("To have HOPS answer on 1 address of this computer only, change %s to it, such as 192.168.1.20, and type:", prose(anAddress))
	l.host = anAddress
	p.run(l.String())
	p.say("To see the addresses of this computer, type:")
	see, _ := d.sys().addresses()
	p.runLines(see)
	p.gap()
	p.say("To have it answer on every address of this computer, type:")
	l.host = "0.0.0.0"
	p.run(l.String())
	return p.done()
}

func (d *decider) portTaken(data, holder string) string {
	var p page
	port := d.Ports[data]
	if data == "" {
		p.say("A new HOPS starts on port %d, but another program is using that port: %s. Nothing was changed.", newHOPSPort, holder)
		p.gap()
		p.say("Stop that program, and then type:")
		p.run(d.again().String())
		p.gap()
		p.say("To use both: once HOPS is open, give it another port, in %s, and click Restart HOPS on that page. Then start the "+
			"other program again.", portSetting)
		return p.done()
	}
	on := prose("the port that HOPS is set to")
	if port != 0 {
		on = words("port %d, the one HOPS is set to", port)
	}
	p.say("Another program is using %s: %s. HOPS can't open until that port is free. Nothing was changed.", on, holder)
	p.gap()
	p.say("Stop that program, or give it another port, and then type:")
	p.run(d.again().String())
	return p.done()
}

func (d *decider) noRoom(n need) string {
	var p page
	free := d.Free[n.folder]
	p.say("There isn't enough room on the disk that holds %s. This needs %s there, for %s. Only %s is free. Nothing was changed.",
		n.folder, sizeWords(n.bytes), n.what, freeWords(free))
	p.gap()
	p.say("Free at least another %s, and then type:", sizeWords(n.bytes-free))
	p.run(d.again().String())
	if disk := d.Disks[n.folder]; disk != "" {
		p.gap()
		d.sys().aboutRoom(&p, disk)
	}
	return p.done()
}

// startedByAnother refuses a HOPS that something other than a service of its own starts.
func (d *decider) startedByAnother(in *hopsfind.Install) string {
	var p page
	p.say("This command can't turn that one off by itself. Nothing was changed.")
	p.gap()
	p.say("These steps upgrade it:")
	p.steps(append(turnOff(d.Layout.On, in, oldOne), d.upgradeFrom(in.DataDir, in))...)
	d.hostKept(&p, in)
	return p.done()
}

// findFolder is how to find a data folder.
func (d *decider) findFolder() step {
	kept := Previous(d.Layout.Data())
	return step{prose("Find its data folder. This looks through the whole computer, so it can take a few minutes:"),
		d.sys().findData(kept),
		words("Each line it lists is a data folder, with when it last changed before it. If there is more than 1, take the one that changed when you last " +
			"changed something in that HOPS. If it lists nothing, the data is on a disk or another computer that isn't connected now: connect it, and type that line again.")}
}

// somethingFirst is above a line that is refused as things are now.
const somethingFirst prose = "(Something has to be done first. This line says what.)"

// upgradeFromFound is the step after findFolder, for in, nil if that isn't known.
func (d *decider) upgradeFromFound(in *hopsfind.Install) step {
	l := d.again()
	l.from = aFolder
	if in != nil {
		l = d.from(aFolder, in)
	}
	s := step{words("Change %s to that folder, such as %s. Keep the quotes, and type:", prose(aFolder), d.sys().folder()), typed(l.String())}
	if d.needsMoreFirst(in) {
		return append(step{somethingFirst}, s...)
	}
	return s
}

func (d *decider) dataFolderUnknown(in *hopsfind.Install) string {
	var p page
	p.say("This command couldn't tell where that one keeps its data%s. Nothing was changed.", d.whyUnknown(in))
	p.gap()
	p.say("These steps upgrade it:")
	p.steps(slices.Concat([]step{d.findFolder()}, turnOff(d.Layout.On, in, oldOne), []step{d.upgradeFromFound(in)})...)
	d.hostKept(&p, in)
	return p.done()
}

// whyUnknown is why a HOPS's data folder couldn't be told, after a colon, "" if there is no more to say.
func (d *decider) whyUnknown(in *hopsfind.Install) prose {
	for _, looked := range d.Found.Looked {
		if len(in.How) == 0 {
			break
		}
		if _, reason, ok := strings.Cut(looked, in.How[0]+": couldn't tell its data folder: "); ok {
			return prose(": " + reason)
		}
	}
	return ""
}

func (d *decider) fromNotFound() string {
	var p page
	for _, line := range d.Found.Blocked {
		if strings.Contains(line, "("+hopsfind.FromFolder+")") {
			p.say("The folder given with --from couldn't be looked at. Nothing was changed.")
			p.under("%s", prose(line))
			p.gap()
			p.unreadable(d.Found.FromError, "Once it can be read again, type:", d.again())
			return p.done()
		}
	}
	p.say("There is no HOPS data in %s, the folder given with --from: the file hops.db isn't in it. Nothing was changed.", d.o.From)
	p.gap()
	for _, in := range d.hops {
		if d.wouldGoAhead(in) {
			p.say("To upgrade the HOPS in %s, which has its data in %s, type:", folderOf(in), in.DataDir)
			p.run(d.from(in.DataDir, in).String())
			d.hostKept(&p, in)
			p.gap()
		}
	}
	p.say("To upgrade HOPS with the data in another folder:")
	p.steps(d.findFolder(), d.upgradeFromFound(nil))
	return p.done()
}

// fromKeptCopy refuses the copy that the next upgrade deletes.
func (d *decider) fromKeptCopy(in *hopsfind.Install) string {
	var p page
	p.say("%s is the copy of your data that is kept for going back, and the next upgrade replaces it. So this command doesn't start from "+
		"it. Nothing was changed.", in.DataDir)
	p.gap()
	out := d.Layout.OldData()
	p.say("To have a HOPS with that data:")
	p.steps(step{words("Make a copy of it that stays. If it says that the folder is there already, that one is from before: "+
		"use another name in place of %s, each time, here and in step 2:", out), d.sys().copyOf(in.DataDir, out)},
		step{prose("Use that copy:"), typed(d.from(out, in).String())})
	return p.done()
}

// runningFolderUnknown refuses to go on while a HOPS runs whose data folder isn't known: the data mustn't change while it is
// copied.
func (d *decider) runningFolderUnknown(in, other *hopsfind.Install) string {
	var p page
	is := prose("is on")
	if other.PID != 0 {
		is = words("is running (process %d)", other.PID)
	}
	p.say("Another HOPS %s: %s. %s. This command couldn't tell where that one keeps its data%s. It may be using the same data, which "+
		"mustn't change while it is copied. Nothing was changed.", is, other.Program, d.how(other), d.whyUnknown(other))
	p.gap()
	p.say("These steps upgrade HOPS:")
	p.steps(append(turnOff(d.Layout.On, other, words("the HOPS in %s", folderOf(other))), d.upgradeFrom(in.DataDir, in))...)
	d.hostKept(&p, in)
	if other.Kind == hopsfind.SystemService && !d.Layout.isService(other) {
		p.gap()
		p.say("If that one does have its data in another folder, you can turn it on again afterwards:")
		p.runLines(d.sys().service(bootOnNow, serviceIn(other)))
	}
	return p.done()
}

// anotherInTheWay refuses to write over what others use: a service, a program or a data folder.
func (d *decider) anotherInTheWay(in *hopsfind.Install, others []*hopsfind.Install) string {
	var p page
	var steps []step
	for i, other := range others {
		why := prose("It uses the same data, so you would have 2 copies of HOPS.")
		if !d.sameFolder(in.DataDir, other.DataDir) || !active(other) {
			why = words("The new HOPS needs %s, which that one uses.", list(d.inTheWay(in, other, d.o.From != "")))
		}
		if i == len(others)-1 {
			why += " Nothing was changed."
		}
		p.gap()
		p.say("Another HOPS is in the way: %s in %s. %s. %s", d.called(other), folderOf(other), d.how(other), why)
		which := words("the HOPS in %s", folderOf(other))
		steps = append(steps, turnOff(d.Layout.On, other, which)...)
		off := *other
		off.PID, off.Enabled = 0, false
		if other.Kind == hopsfind.SystemService && len(d.inTheWay(in, &off, true)) > 0 {
			steps = append(steps, d.putServiceAway(other, which))
		}
	}
	if other := others[0]; len(others) == 1 && !d.sameFolder(in.DataDir, other.DataDir) && d.Versions[other.DataDir] != d.Self && d.wouldGoAhead(other) {
		p.gap()
		p.say("To upgrade that one instead, type:")
		p.run(d.from(other.DataDir, other).String())
		d.hostKept(&p, other)
	}
	p.gap()
	it := folderOf(in)
	if in.Program == "" {
		it = in.DataDir
	}
	p.say("To upgrade the one in %s:", it)
	p.steps(append(steps, d.upgradeFrom(in.DataDir, in))...)
	d.hostKept(&p, in)
	return p.done()
}

// putServiceAway takes a HOPS's service out of the system's sight. Its program and data stay.
func (d *decider) putServiceAway(other *hopsfind.Install, which prose) step {
	replaced := prose("")
	if other.Program == d.Layout.Program() {
		replaced = ", and its program is replaced"
	}
	lines, typeThem := d.sys().putAway(d.Layout, other, d.Units[other.Service]), prose("Type these lines, one at a time:")
	if len(lines) == 1 {
		typeThem = "Type this line:"
	}
	s := step{words("Put the service of %s away. That one then no longer starts%s, but its data stays.%s %s", which, replaced, closeFirst(d.sys(), "."), typeThem)}
	for _, line := range lines {
		s = append(s, line)
	}
	return s
}

// otherServiceInTheWay refuses to write over a service hops that is on and isn't known to be a HOPS's; in is the HOPS to
// upgrade, nil if there is none.
func (d *decider) otherServiceInTheWay(in *hopsfind.Install) string {
	var p page
	starts := d.whatItStarts()
	p.say("There is already a service called %s on this computer, which is on%s. The new HOPS needs that name. Nothing was changed.", d.Layout.ServiceShown(), starts)
	p.gap()
	first, lines, then := d.sys().freeName(d.Layout)
	p.say("If you don't need that service, or it is what starts your old HOPS, %s", first)
	p.runLines(lines...)
	p.say("%s", then)
	l := d.again()
	if in != nil {
		l = d.from(in.DataDir, in)
	}
	p.run(l.String())
	if in != nil {
		d.hostKept(&p, in)
	}
	return p.done()
}

func (d *decider) insideStandard(in *hopsfind.Install) string {
	var p page
	data := d.Layout.Data()
	out := d.Layout.OldData()
	p.say("The new HOPS keeps its data in %s itself, and your data is in a folder inside that, so it can't be copied there. "+
		"Nothing was changed.", data)
	p.gap()
	p.say("These steps move it out of the way and upgrade HOPS:")
	p.steps(slices.Concat(turnOff(d.Layout.On, in, oldOne), []step{
		{words("Move your data to %s:", out), d.sys().move(in.DataDir, out)},
		d.upgradeFrom(out, in)})...)
	d.hostKept(&p, in)
	p.gap()
	p.say("If you want your old HOPS again after that, move the data back first:")
	p.runLines(d.sys().move(out, in.DataDir))
	return p.done()
}

// hopsFiles are what a HOPS of before has in its data folder.
var hopsFiles = []string{database, database + "-wal", database + "-shm", "backgrounds.json", "backgrounds", "icons", "backups", "attic"}

// withOtherThings refuses a data folder that isn't HOPS's alone: all of it would be copied, and called HOPS's at the end.
func (d *decider) withOtherThings(in *hopsfind.Install) string {
	var p page
	out := d.Layout.OldData()
	files := func(folder string) (all []string) {
		for _, name := range hopsFiles {
			all = append(all, filepath.Join(folder, name))
		}
		return all
	}
	p.say("Your HOPS data is in %s itself, and that folder holds other things too. This command copies the whole folder, so HOPS's files need a folder of their own first. "+
		"Nothing was changed.", in.DataDir)
	p.gap()
	p.say("These steps give them one and upgrade HOPS:")
	p.steps(slices.Concat(turnOff(d.Layout.On, in, oldOne), []step{
		{words("Move the file hops.db, and what HOPS made beside it, to %s. It is 1 line. If it says that there is no such file for some of them, that is all right:", out),
			d.sys().intoNew(out, files(in.DataDir))},
		d.upgradeFrom(out, in)})...)
	d.hostKept(&p, in)
	p.gap()
	p.say("If you want your old HOPS again after that, move them back first:")
	p.runLines(d.sys().into(in.DataDir, files(out)))
	return p.done()
}

// noDatabase refuses a HOPS whose data folder has no data in it: the new one would start as if it were new.
func (d *decider) noDatabase(in *hopsfind.Install) string {
	var p page
	p.say("HOPS is set to keep its data in %s, but there is none there: the file hops.db isn't in it. Nothing was changed.", in.DataDir)
	p.gap()
	p.say("If your data is on a disk or another computer:")
	start := step{prose("Start HOPS again, and see that your dashboards are there.")}
	if in.Kind == hopsfind.SystemService {
		start = step{prose("Start HOPS again, and see that your dashboards are there:"), d.sys().service(restartNow, serviceIn(in))}
	}
	p.steps(step{prose("Connect it. This then shows the file hops.db:"), d.sys().list(filepath.Join(in.DataDir, "hops.db"))},
		start, step{prose("Upgrade it:"), typed(d.again().String())})
	p.say("If you have no old data to keep, skip step 1: HOPS then starts as a new one.")
	p.gap()
	p.say("If your data is in another folder now:")
	p.steps(slices.Concat([]step{d.findFolder()}, turnOff(d.Layout.On, in, oldOne), []step{d.upgradeFromFound(in)})...)
	d.hostKept(&p, in)
	return p.done()
}

// filesInPlace refuses a standard data folder that has something else in it than HOPS's data, or, not told, may have.
func (d *decider) filesInPlace(told bool) string {
	var p page
	data := d.Layout.Data()
	out := d.Layout.OldData()
	if told {
		p.say("There are files in %s, where HOPS keeps its data, but the file hops.db, which has your dashboards in it, isn't there. Nothing was changed.", data)
	} else {
		p.say("There are files in %s, where HOPS keeps its data, but it couldn't be told whether your dashboards are among them. Nothing was changed.", data)
	}
	p.gap()
	p.say("If your data is on a disk or another computer, connect it, and type:")
	p.run(d.again().String())
	p.gap()
	p.say("To install a new HOPS without those files:")
	p.steps(step{prose("Move them out of the way:"), d.sys().move(data, out)},
		step{prose("Install HOPS:"), typed(d.again().String())})
	return p.done()
}

// copyInPlace is the step that puts a copy of what a link leads to in the place of the link, which is called a link or a junction. Typed again
// after a copy that stopped partway, its line does nothing, and what is left of that copy is deleted first.
func (d *decider) copyInPlace(called prose, link, target string) step {
	return step{words("Put a copy in the place of the %s. If it says there is no such file, the disk that it is on isn't connected: connect that first.", called),
		d.sys().inPlaceOf(link, target),
		prose("If it says that there is already something there, that is a copy that wasn't finished. This deletes it, and then you type the line above again:"),
		d.sys().removeCopy(link)}
}

// unfit refuses data that can't be copied; why is Measure's reason, nil when there is none.
func (d *decider) unfit(in *hopsfind.Install, why error) string {
	var p page
	if why == nil {
		p.say("This command couldn't look in %s, where that HOPS keeps its data. Nothing was changed.", in.DataDir)
	} else {
		p.say("Your data can't be copied, for the reason below. Nothing was changed.")
		p.under("%s", why)
	}
	p.gap()
	link, called, leads := (*LinkOut)(nil), prose("link"), prose("points to")
	if j := (*Junction)(nil); errors.As(why, &j) && j.Target != "" {
		link, called, leads = &LinkOut{Link: j.Path, Target: j.Target}, "junction", "leads to"
	}
	if link != nil || errors.As(why, &link) {
		p.say("The new HOPS can only use what is in its own data folder. These steps put what the %s %s in there, and "+
			"upgrade HOPS:", called, leads)
		var steps []step
		if in.PID != 0 && in.Kind == hopsfind.SystemService {
			steps = append(steps, step{prose("Stop HOPS:"), d.sys().service(stopNow, serviceIn(in))})
		} else if in.PID != 0 {
			steps = append(steps, d.sys().stopByHand("Stop HOPS", in.PID))
		}
		p.steps(append(steps,
			d.copyInPlace(called, link.Link, link.Target),
			d.upgradeFrom(in.DataDir, in))...)
		p.gap()
		p.say("If there is another %s like it, the line in the last step names that one, and you do the same again.", called)
		d.hostKept(&p, in)
		p.gap()
		p.say("If you don't need what the %s %s any more, delete the %s instead. This deletes only the %s, not what it %s. "+
			"Then type the command again:", called, leads, called, called, leads)
		p.runLines(d.sys().remove(link.Link))
		p.run(d.again().String())
		return p.done()
	}
	p.unreadable(why, "Once HOPS opens with everything in it, type:", d.again())
	return p.done()
}

// unreadable is what to do about something that couldn't be read, by the reason why, nil if there is none; and then to type.
func (p *page) unreadable(why error, then prose, l line) {
	other, junction := (*NotAFile)(nil), (*Junction)(nil)
	switch {
	case errors.As(why, &junction):
		p.aboutJunction(junction)
		then = "Then type:"
	case errors.As(why, &other):
		p.say("HOPS doesn't make such a thing: another program did. There is no data in it, so nothing is lost when you remove it:")
		p.runLines(l.on.words().remove(other.Path))
		p.say("If it comes back, find out which program makes it, and have that keep it somewhere else.")
		then = "Then type:"
	case errors.Is(why, errChanged):
		p.say("Wait until nobody is changing anything in HOPS, and no other program is writing to that folder.")
		then = "Then type:"
	case errors.Is(why, fs.ErrPermission):
		p.put("", l.on.words().refused())
	default:
		about, see := l.on.words().disks()
		p.put("", about)
		p.runLines(see)
	}
	p.gap()
	p.put("", then)
	p.run(l.String())
}

// dataInPlaceUnfit refuses to go on when what is in the standard data folder can't be copied, or not even looked at: it could
// be a HOPS's. why is nil when that isn't known.
func (d *decider) dataInPlaceUnfit(why error) string {
	var p page
	if why == nil {
		p.say("This command couldn't look in %s, where HOPS keeps its data, so your dashboards may be in there. Nothing was changed.", d.Layout.Data())
		p.gap()
		p.unreadable(nil, "Once it can be read again, type:", d.again())
		return p.done()
	}
	p.say("There is something in %s, where HOPS keeps its data. It may be your HOPS data, and this command can't make a copy of it, for the "+
		"reason below. Nothing was changed.", d.Layout.Data())
	p.under("%s", why)
	p.gap()
	if link := (*LinkOut)(nil); errors.As(why, &link) {
		out := d.Layout.OldData()
		p.say("These steps keep it, in another folder, and go on without it:")
		p.steps(step{prose("Move it out of the way:"), d.sys().move(d.Layout.Data(), out)},
			step{prose("Run this command again:"), typed(d.again().String())})
		return p.done()
	}
	if j := (*Junction)(nil); errors.As(why, &j) && j.Target != "" {
		d.junctionInPlace(&p, j)
		return p.done()
	}
	p.unreadable(why, "Once it can be read again, type:", d.again())
	return p.done()
}

// lineOf is a step with the line for in, and why it has a --host.
func (d *decider) lineOf(l line, in *hopsfind.Install, first ...any) step {
	s := append(step(first), typed(l.String()))
	if why := d.whyHost(in); why != "" {
		s = append(s, why)
	}
	return s
}

func (d *decider) nobodyToAsk() string {
	var p page
	p.say("Nothing was changed. As you may have a HOPS that wasn't found, this command has to ask before it goes on, and there is "+
		"nobody here to answer. %s and type:", capital(d.sys().window()))
	p.run(d.again().String())
	return p.done()
}

func (d *decider) moveNeedsYes() string {
	var p page
	p.say("Nothing was changed. Moving HOPS needs a yes, and there is nobody here to give it. If the list above is what you want, type:")
	l := d.again()
	l.yes = true
	p.run(l.String())
	return p.done()
}

// chooseByLine has the line for each HOPS found. One that can't be upgraded as it is needs something done first, and its line
// says what.
func (d *decider) chooseByLine() string {
	var p page
	p.say("Nothing was changed. You have to choose which one to upgrade, and there is nobody here to ask. Type the line of the one you want:")
	var steps []step
	unknown := false
	for _, in := range d.hops {
		if in.DataDir == "" {
			unknown = true
			steps = append(steps, step{prose("(Its data folder has to be found first.)")})
			continue
		}
		l := d.from(in.DataDir, in)
		l.yes = true
		if !d.wouldGoAhead(in) {
			steps = append(steps, d.lineOf(l, in, somethingFirst))
			continue
		}
		steps = append(steps, d.lineOf(l, in))
	}
	p.steps(steps...)
	if unknown {
		p.gap()
		p.say("To upgrade one whose data folder couldn't be told, %s and "+
			"type this. It then says what to do:", d.sys().window())
		p.run(d.again().String())
	}
	return p.done()
}
