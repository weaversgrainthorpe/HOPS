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

// aFolder and anAddress stand in a line for what only the admin can fill in.
const (
	aFolder   = "<data_folder>"
	anAddress = "<address>"
)

// line is a line to type that runs this command, with its options.
type line struct {
	url, version, host, from string
	yes                      bool
}

func (l line) String() string { return "curl -fsSL " + l.script() + " | sudo bash" + l.options() }

// asRoot is the line without sudo, which a container may not have.
func (l line) asRoot() string { return "curl -fsSL " + l.script() + " | bash" + l.options() }

func (l line) script() string {
	switch {
	case l.url != "":
		return hopsfind.ShellQuote(strings.TrimRight(l.url, "/") + "/install.sh")
	case l.version != "":
		return hopsfind.ShellQuote(releases + "download/v" + strings.TrimPrefix(l.version, "v") + "/install.sh")
	}
	return releases + "latest/download/install.sh"
}

// options are each quoted where the shell needs it.
func (l line) options() string {
	all := ""
	add := func(name, value, toFillIn string) {
		switch value {
		case "":
			return
		case aFolder: // a folder can have a space in its name
			value = `"` + value + `"`
		case toFillIn:
		default:
			value = hopsfind.ShellQuote(value)
		}
		all += " " + name + " " + value
	}
	add("--url", l.url, "")
	add("--version", l.version, "")
	add("--host", l.host, anAddress)
	add("--from", l.from, aFolder)
	if l.yes {
		all += " --yes"
	}
	if all == "" {
		return ""
	}
	return " -s --" + all
}

// again is the line with what was typed this time. --port isn't repeated: HOPS has its own.
func (d *decider) again() line {
	return line{url: d.o.URL, version: d.o.Version, host: d.o.Host, from: d.o.From, yes: d.o.Yes}
}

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

// steps numbers the steps.
func (p *page) steps(steps ...step) {
	for i, s := range steps {
		first := fmt.Sprintf("  %d. ", i+1)
		for n, part := range s {
			switch part := part.(type) {
			case prose:
				p.put(first, part)
			case typed:
				if n > 0 {
					first = "       "
				}
				p.WriteString(first + string(part) + "\n")
			}
			first = "     "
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

// bareName is a service's name as it is typed.
func bareName(service string) string { return strings.TrimSuffix(service, ".service") }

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
func how(in *hopsfind.Install) prose {
	switch {
	case in.Kind == hopsfind.UserService:
		return words("It runs as the service %s of %s", bareName(in.Service), accountOf(in))
	case isCron(in.StartedBy):
		return "It was started by cron"
	case in.StartedByUserService:
		return words("It was started from the service %s of %s", bareName(in.StartedBy), accountOf(in))
	case in.StartedBy != "":
		return words("It was started by the service %s", bareName(in.StartedBy))
	case in.Kind == hopsfind.ByHand:
		return "It was started by hand"
	case in.PID == 0:
		return words("It is the service %s, which isn't running", bareName(in.Service))
	}
	return words("It runs as the service %s", bareName(in.Service))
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
		p.under("%s, and its data folder couldn't be told", how(in))
	} else {
		p.under("%s, and its data is in %s", how(in), in.DataDir)
	}
	return p.done()
}

// ---- what will happen ----

func (d *decider) nothing(in *hopsfind.Install) string {
	var p page
	p.say("HOPS %s is already installed and running. Nothing to do.", d.Self)
	if !in.Enabled {
		p.gap()
		p.say("It doesn't start with this computer. If you want it to, type:")
		p.run("sudo systemctl enable " + serviceName)
	}
	d.alsoFound(&p, in, Nothing)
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

func (d *decider) onlyData(in *hopsfind.Install, size Tree) string {
	var p page
	no := prose("no HOPS program")
	if len(d.others(in)) > 0 {
		no = "no HOPS that uses it"
	}
	when := prose("")
	if !size.Newest.IsZero() {
		when = words(", last changed on %s", day(size.Newest))
	}
	p.say("Found your HOPS data in %s%s, but %s. This installs HOPS %s and uses that data.", d.Layout.Data(), when, no, d.Self)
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
		steps = slices.Insert(steps, 0, words("Stop HOPS. Your dashboards can't be opened until step %d is done.", len(steps)+1))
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
	return words("it isn't run by the service %s", serviceName)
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
		p.aboutStart(in, lost, d.Units[in.Service] != "")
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
	if d.OtherService != nil || old == nil {
		p.say("There is already a service called %s here, which is off%s. The new HOPS takes that name. The old service's %s in %s.",
			serviceName, d.whatItStarts(), d.fileIsKept(), d.Layout.Kept())
		return
	}
	data := prose("")
	switch {
	case old.DataDir == "":
		data = words(" Where that one keeps its data couldn't be told%s.", d.whyUnknown(old))
	case in == nil || !d.sameFolder(old.DataDir, in.DataDir):
		data = words(" That one is set to keep its data in %s, which the new one doesn't use.", old.DataDir)
	}
	p.say("The new HOPS takes the place of the service %s, which is off.%s The old service's %s in %s.", serviceName, data, d.fileIsKept(), d.Layout.Kept())
}

// fileIsKept is what is kept of the service hops that is there.
func (d *decider) fileIsKept() prose {
	if slices.ContainsFunc(readUnitLines(d.Units[serviceFile]), func(l unitLine) bool { return l.dropIn }) {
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
func (p *page) aboutStart(in *hopsfind.Install, lost []lostLine, unitKnown bool) {
	if in.Kind == hopsfind.ByHand && in.Program != "" {
		p.WriteString("\n")
		p.say("If something starts that HOPS for you, such as a line in cron, take that out before you go ahead. Otherwise 2 of " +
			"them will run.")
	}
	if in.Kind == hopsfind.SystemService && in.Service != serviceFile {
		p.WriteString("\n")
		p.say("The new service is called %s. The old one, %s, is turned off.", serviceName, bareName(in.Service))
	}
	var options, lines []lostLine
	for _, l := range lost {
		if l.section == "" {
			options = append(options, l)
		} else {
			lines = append(lines, l)
		}
	}
	if len(options) > 0 {
		p.WriteString("\n")
		p.say("Your HOPS is started with these words too. The new one isn't, and works without them:")
		for _, l := range options {
			p.WriteString("    " + hopsfind.Shown(l.text) + "\n")
		}
	}
	if len(lines) > 0 {
		p.WriteString("\n")
		p.say("The service %s has lines of its own that aren't carried over. HOPS itself doesn't need them:", bareName(in.Service))
		section := ""
		for _, l := range lines {
			if l.section != section {
				section = l.section
				p.WriteString("    " + hopsfind.Shown(section) + "\n")
			}
			p.WriteString("    " + hopsfind.Shown(l.text) + "\n")
		}
		p.say("If you still want one, type this afterwards, and put the line in, with the line in [ ] above it:")
		p.run("sudo systemctl edit " + serviceName)
		if slices.ContainsFunc(lines, func(l lostLine) bool { return strings.Contains(l.text, notShown) }) {
			p.say("What isn't shown here could be a password. To see the whole lines, type this before you go ahead:")
			p.run("systemctl cat " + hopsfind.ShellQuote(in.Service))
		}
	}
	if in.Kind == hopsfind.SystemService && !unitKnown {
		p.WriteString("\n")
		p.say("Couldn't read the file of the service %s. If you added lines of your own to it, they aren't carried over. HOPS works "+
			"without them. To see what is in it, type:", bareName(in.Service))
		p.run("systemctl cat " + hopsfind.ShellQuote(in.Service))
	}
}

// alsoFound names every other HOPS that was found. What a new one writes over is no other's: inTheWay has seen to that. The
// one that is kept for going back isn't another HOPS.
func (d *decider) alsoFound(p *page, in *hopsfind.Install, a Action) {
	for _, other := range d.others(in) {
		if other.Program == "" || in != nil && d.itsOldService(in, other, d.o.From != "") ||
			!active(other) && d.Kept != nil && d.Kept.Old.Program == other.Program && d.sameFolder(d.Kept.Old.DataDir, other.DataDir) {
			continue
		}
		p.WriteString("\n")
		switch {
		case a != Nothing && in != nil && in.Program == other.Program && other.Program == d.Layout.Program():
			p.say("Also found: another HOPS that uses the same program, with its data in %s. %s. It is upgraded too, the next time it "+
				"starts.", cmp.Or(other.DataDir, "a folder that couldn't be told"), how(other))
		case a != Nothing && in != nil && !d.sameFolder(in.DataDir, other.DataDir) && len(d.writesOver(in, other)) > 0:
			p.say("Also found: the service %s, which is off, and is set to use %s. The new HOPS needs that too. Leave it off, or you would have 2 copies of HOPS.",
				bareName(other.Service), list(d.writesOver(in, other)))
		case in != nil && d.sameFolder(in.DataDir, other.DataDir):
			p.say("Also found: the service %s, which is off, and is set to use the same data. Leave it off, or you would have 2 copies of HOPS.",
				bareName(other.Service))
		default:
			p.say("Also found, and left alone: %s in %s.", d.called(other), folderOf(other))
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
	if d.unitGone() {
		p.say("The new HOPS takes the place of the service %s. The old service's %s in %s.", serviceName, d.fileIsKept(), d.Layout.Kept())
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
		p.put("     ", how(in))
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
	if d.o.Pick != 0 {
		return fmt.Sprintf("There is no number %d in the list. Type a number from 1 to %d, or q to stop.", d.o.Pick, len(d.hops))
	}
	return "Which one do you want to upgrade? Type its number, or q to stop."
}

// ---- picking up an install that wasn't finished ----

func (d *decider) pickingUp(r Record) string {
	var p page
	began := words("The last run of this command, on %s,", moment(r.At))
	old := prose("everything")
	if r.Old.DataDir != "" && r.FromVersion != "" {
		old = words("your HOPS %s", r.FromVersion)
	} else if r.Old.DataDir != "" {
		old = "your HOPS"
	}
	other := r.ToVersion != d.Self
	switch {
	case r.Stage.started() && other:
		if r.Stage == StageChecked {
			p.say("%s was cut off when HOPS %s was in place and working. Only tidying up was left.", began, r.ToVersion)
		} else {
			p.say("%s started HOPS %s, but was cut off before it could check that it works.", began, r.ToVersion)
		}
		p.gap()
		p.say("This command now installs HOPS %s. It puts that in place of HOPS %s, starts it, and checks that it works. If it doesn't, "+
			"nothing is put back without asking you first, as you may have changed things in HOPS since then.", d.Self, r.ToVersion)
	case r.Stage == StageChecked:
		p.say("%s was cut off when HOPS %s was in place and working. Only tidying up was left.", began, r.ToVersion)
		p.gap()
		p.say("This finishes it. There is nothing you need to do.")
	case r.Stage.started():
		p.say("%s started HOPS %s, but was cut off before it could check that it works.", began, r.ToVersion)
		p.gap()
		p.say("This checks it now. If it works, that finishes the job. If it doesn't, nothing is put back without asking you " +
			"first, as you may have changed things in HOPS since then.")
	default:
		if Action(r.Kind) == FreshInstall {
			p.say("%s was cut off before HOPS %s was started.", began, r.ToVersion)
			p.gap()
			p.say("This first removes what was put in place then, and starts again from the beginning.")
		} else {
			p.say("%s was cut off before HOPS %s was started. Your data hasn't been changed.", began, r.ToVersion)
			p.gap()
			p.say("This first puts %s back as it was, and starts again from the beginning.", old)
		}
		if other {
			p.say("This time it installs HOPS %s.", d.Self)
		}
	}
	return p.done()
}

// neverFinishedCopy is for a data folder that an earlier run was writing when it was cut off, without a record of that run.
func neverFinishedCopy(folder string) string {
	var p page
	p.say("An earlier run of this command was cut off while it was putting data in %s, so what is there now isn't whole.", folder)
	p.gap()
	p.say("This first puts that right: it finishes that step, or undoes it. Then it looks again at what is on this computer, and says what " +
		"it will do about it.")
	return p.done()
}

// newerHasToFinish refuses to pick up what a newer version began. url is where that was fetched from, "" for GitHub.
func (d *decider) newerHasToFinish(version, url string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	var p page
	p.say("An earlier run of this command, for HOPS %s, was cut off. This one is for HOPS %s, which is older and can't finish that. "+
		"Nothing was changed.", version, d.Self)
	p.gap()
	p.say("To finish it with HOPS %s, type:", version)
	p.run(line{url: url, version: version, yes: d.o.Yes}.String())
	return p.done()
}

func (d *decider) recordDamaged() string {
	var p page
	record := d.Layout.RecordFile()
	p.say("An earlier run of this command was cut off, and what it wrote down about how far it got can't be read:")
	p.under("%s", d.RecordProblem)
	p.gap()
	p.say("Nothing was changed. Without that, this command can't finish or undo that run by itself. These steps start again from " +
		"what is here now:")
	p.steps(
		step{prose("Move that file out of the way:"),
			typed("sudo mv " + hopsfind.ShellQuote(record) + " " + hopsfind.ShellQuote(strings.TrimSuffix(record, ".json")+".damaged"))},
		step{prose("Run this command again. It says what it found, and what it will do about it:"), typed(d.again().String())},
	)
	p.gap()
	p.say("Your data isn't lost: this command never deletes the data it began with. Until HOPS works again, don't delete %s, or "+
		"any folder beside it whose name starts with %s", d.Layout.Data(), filepath.Base(d.Layout.Data())+".")
	return p.done()
}

// ---- why nothing happens ----

// oldOne is the HOPS to upgrade, in a step.
const oldOne prose = "your old HOPS"

// turnOff is how the admin stops a HOPS that this command can't, or mustn't, stop by itself, and keeps it from starting
// again. which is what a step calls it. None if it is off.
func turnOff(in *hopsfind.Install, which prose) []step {
	stop := "Stop " + which
	off := stop + ", and keep it from starting again"
	kill := typed(fmt.Sprintf("sudo kill %d", in.PID))
	disable := func(service string, own bool) typed {
		if own {
			return typed("systemctl --user disable --now " + hopsfind.ShellQuote(service))
		}
		return typed("sudo systemctl disable --now " + hopsfind.ShellQuote(service))
	}
	switch {
	case in.Kind == hopsfind.UserService:
		return []step{{words("%s. In a terminal, signed in as %s and without sudo, type:", off, accountOf(in)), disable(in.Service, true)}}
	case isCron(in.StartedBy):
		edit := "sudo crontab -e"
		if in.User != "" {
			edit = "sudo crontab -u " + hopsfind.ShellQuote(in.User) + " -e"
		}
		return []step{
			{words("Keep cron from starting it again. This opens the list of what cron starts for %s. Take out the line that "+
				"starts HOPS, and save it.", accountOf(in)), typed(edit),
				prose("If it isn't in there, look in the file /etc/crontab and the folder /etc/cron.d.")},
			{stop + ":", kill},
		}
	case in.StartedByUserService:
		return []step{{words("%s. If it was started in a terminal window, press Ctrl+C in that window. If not, in a terminal, "+
			"signed in as %s and without sudo, type:", off, accountOf(in)), disable(in.StartedBy, true)}}
	case in.StartedBy != "":
		return []step{{words("%s. If the service %s does nothing but start HOPS, type:", off, bareName(in.StartedBy)), disable(in.StartedBy, false),
			words("If it does other things too, that would stop them as well. Take HOPS out of what it starts instead, and then type:"), kill}}
	case in.Kind == hopsfind.SystemService && active(in):
		return []step{{off + ":", disable(in.Service, false)}}
	case in.PID != 0:
		return []step{{stop + ". Press Ctrl+C in the window it was started in, or type:", kill}}
	}
	return nil
}

func isCron(service string) bool {
	return slices.Contains([]string{"cron.service", "crond.service", "cronie.service"}, service)
}

// upgradeFrom is the last step: this command, for the data in folder, which is in's.
func (d *decider) upgradeFrom(folder string, in *hopsfind.Install) step {
	return step{prose("Upgrade it:"), typed(d.from(folder, in).String())}
}

// goBack is how to have the HOPS that is kept back.
func (d *decider) goBack(p *page) {
	p.run("sudo " + hopsfind.ShellQuote(d.Layout.Program()) + " go-back")
}

// keptNotKnown says that it couldn't be read whether a HOPS is kept for going back.
func (d *decider) keptNotKnown(p *page) {
	if d.KeptProblem != nil {
		p.gap()
		p.say("Whether an earlier HOPS is kept, to go back to, couldn't be read:")
		p.under("%s", d.KeptProblem)
	}
}

func (d *decider) isNewer(in *hopsfind.Install, version string, inPlace bool) string {
	var p page
	p.say("This computer has HOPS %s, which is newer than HOPS %s, the one this command installs. Nothing was changed, and "+
		"there is nothing you need to do.", version, d.Self)
	p.under("It is in %s, and its data is in %s", folderOf(in), in.DataDir)
	switch {
	case !inPlace:
	case d.canGoBack():
		p.gap()
		kept := prose("The HOPS you had before it")
		if d.Kept.FromVersion != "" {
			kept = words("HOPS %s, which you had before it,", d.Kept.FromVersion)
		}
		p.say("%s is kept. If you want that one back, type:", kept)
		d.goBack(&p)
	default:
		d.keptNotKnown(&p)
	}
	return p.done()
}

// portSetting is where HOPS's port is changed.
const portSetting prose = "Settings › Global settings › Server › Port HOPS answers on"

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
	p.run("hostname -I")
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
		p.say("To see what takes up the most room on that disk, type:")
		p.run("sudo du -xh --max-depth=3 " + hopsfind.ShellQuote(disk) + " | sort -h | tail -n 20")
	}
	return p.done()
}

// startedByAnother refuses a HOPS that something other than a service of its own starts.
func (d *decider) startedByAnother(in *hopsfind.Install) string {
	var p page
	p.say("This command can't turn that one off by itself. Nothing was changed.")
	p.gap()
	p.say("These steps upgrade it:")
	p.steps(append(turnOff(in, oldOne), d.upgradeFrom(in.DataDir, in))...)
	d.hostKept(&p, in)
	return p.done()
}

// findFolder is how to find a data folder.
func (d *decider) findFolder() step {
	kept := Previous(d.Layout.Data())
	return step{prose("Find its data folder. This looks through the whole computer, so it can take a few minutes:"),
		typed(`sudo find / -name hops.db -not -path "*/backups/*" -not -path "` + kept + `/*" -printf "%TY-%Tm-%Td %TH:%TM  %h\n" 2>/dev/null | sort -r`),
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
	s := step{words("Change %s to that folder, such as /srv/hops/data. Keep the quotes, and type:", prose(aFolder)), typed(l.String())}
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
	p.steps(slices.Concat([]step{d.findFolder()}, turnOff(in, oldOne), []step{d.upgradeFromFound(in)})...)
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
			var why error // hopsfind's line has only its words
			if strings.Contains(line, "permission denied") {
				why = fs.ErrPermission
			}
			p.unreadable(why, "Once it can be read again, type:", d.again())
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
	if d.canGoBack() {
		p.gap()
		p.say("To have the HOPS that is kept with it back, type:")
		d.goBack(&p)
		return p.done()
	}
	d.keptNotKnown(&p)
	p.gap()
	out := d.Layout.Data() + "-old-data"
	p.say("To have a HOPS with that data:")
	p.steps(step{prose("Make a copy of it that stays:"), typed("sudo cp -a " + hopsfind.ShellQuote(in.DataDir) + " " + hopsfind.ShellQuote(out))},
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
		"mustn't change while it is copied. Nothing was changed.", is, other.Program, how(other), d.whyUnknown(other))
	p.gap()
	p.say("These steps upgrade HOPS:")
	p.steps(append(turnOff(other, words("the HOPS in %s", folderOf(other))), d.upgradeFrom(in.DataDir, in))...)
	d.hostKept(&p, in)
	if other.Kind == hopsfind.SystemService && !isServiceHops(other) {
		p.gap()
		p.say("If that one does have its data in another folder, you can turn it on again afterwards:")
		p.run("sudo systemctl enable --now " + hopsfind.ShellQuote(other.Service))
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
		p.say("Another HOPS is in the way: %s in %s. %s. %s", d.called(other), folderOf(other), how(other), why)
		which := words("the HOPS in %s", folderOf(other))
		steps = append(steps, turnOff(other, which)...)
		off := *other
		off.PID, off.Enabled = 0, false
		if other.Kind == hopsfind.SystemService && len(d.inTheWay(in, &off, true)) > 0 {
			steps = append(steps, d.putServiceAway(other, which))
		}
	}
	if other := others[0]; len(others) == 1 && !d.sameFolder(in.DataDir, other.DataDir) && d.wouldGoAhead(other) {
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

// putServiceAway takes the files of a HOPS's service out of systemd's sight. Nothing is deleted.
func (d *decider) putServiceAway(other *hopsfind.Install, which prose) step {
	dir := filepath.Dir(d.Layout.Unit())
	files := []string{filepath.Join(dir, other.Service)}
	var changes []string
	for l := range strings.Lines(d.Units[other.Service]) {
		name, ok := strings.CutPrefix(strings.TrimSpace(l), "# /")
		switch name = "/" + name; {
		case ok && strings.HasSuffix(name, ".service"):
			files[0] = name
		case ok && strings.HasSuffix(filepath.Dir(name), ".service.d") && !slices.Contains(changes, filepath.Dir(name)):
			changes = append(changes, filepath.Dir(name))
		}
	}
	replaced := prose("")
	if other.Program == d.Layout.Program() {
		replaced = ", and its program is replaced"
	}
	s := step{words("Put the service of %s away. That one then no longer starts%s, but its data stays. Type these lines, one at a time:", which, replaced)}
	for _, file := range append(files, changes...) {
		s = append(s, typed("sudo mv -i "+hopsfind.ShellQuote(file)+" "+hopsfind.ShellQuote(file+".old")))
	}
	return append(s, typed("sudo systemctl daemon-reload"))
}

// otherServiceInTheWay refuses to write over a service hops that is on and isn't known to be a HOPS's; in is the HOPS to
// upgrade, nil if there is none.
func (d *decider) otherServiceInTheWay(in *hopsfind.Install) string {
	var p page
	starts := d.whatItStarts()
	p.say("There is already a service called %s on this computer, which is on%s. The new HOPS needs that name. Nothing was changed.", serviceName, starts)
	p.gap()
	p.say("If you don't need that service, or it is what starts your old HOPS, turn it off:")
	p.run("sudo systemctl disable --now " + serviceFile)
	p.say("Then type this. The file of that service is kept, in %s:", d.Layout.Kept())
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

// unitFolders are where a service comes from that somebody, or a package, put there and that so can be moved. In the others,
// something makes it anew each time the computer starts.
var unitFolders = []string{"/usr/lib/systemd/system", "/lib/systemd/system", "/usr/local/lib/systemd/system"}

// unitElsewhere is for a service hops whose file isn't in the folder that this command writes in, so that it couldn't put it
// back.
func (d *decider) unitElsewhere() string {
	var p page
	at, file := *d.UnitElsewhere, d.Layout.Unit()
	p.say("Nothing was changed. This computer has a service %s, but its file isn't in %s, where this command needs it:", serviceName, filepath.Dir(file))
	p.run(plainText(words("%s", at.File)))
	p.gap()
	if !slices.Contains(unitFolders, filepath.Dir(at.File)) {
		p.say("That file is made by another program on this computer, again and again: Podman does that, for example. So it has to go there:")
		p.steps(
			step{words("Remove the service %s in the program that makes it, or give it another name there.", serviceName)},
			step{prose("Run this command again:"), typed(d.again().String())})
		return p.done()
	}
	move := step{prose("Move the file. Type these lines, one at a time:"),
		typed("sudo mv -i " + hopsfind.ShellQuote(at.File) + " " + hopsfind.ShellQuote(file)), typed("sudo systemctl daemon-reload")}
	if at.Boot {
		move = append(move, typed("sudo systemctl reenable "+serviceName))
	}
	p.say("The service itself stays as it is when you move its file:")
	p.steps(move, step{prose("Run this command again:"), typed(d.again().String())})
	return p.done()
}

func (d *decider) insideStandard(in *hopsfind.Install) string {
	var p page
	data := d.Layout.Data()
	out := data + "-old-data"
	p.say("The new HOPS keeps its data in %s itself, and your data is in a folder inside that, so it can't be copied there. "+
		"Nothing was changed.", data)
	p.gap()
	p.say("These steps move it out of the way and upgrade HOPS:")
	p.steps(slices.Concat(turnOff(in, oldOne), []step{
		{words("Move your data to %s:", out), typed("sudo mv -T " + hopsfind.ShellQuote(in.DataDir) + " " + hopsfind.ShellQuote(out))},
		d.upgradeFrom(out, in)})...)
	d.hostKept(&p, in)
	p.gap()
	p.say("If you want your old HOPS again after that, move the data back first:")
	p.run("sudo mv -T " + hopsfind.ShellQuote(out) + " " + hopsfind.ShellQuote(in.DataDir))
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
		start = step{prose("Start HOPS again, and see that your dashboards are there:"), typed("sudo systemctl restart " + hopsfind.ShellQuote(in.Service))}
	}
	p.steps(step{prose("Connect it. This then shows the file hops.db:"), typed("sudo ls -l " + hopsfind.ShellQuote(filepath.Join(in.DataDir, "hops.db")))},
		start, step{prose("Upgrade it:"), typed(d.again().String())})
	p.say("If you have no old data to keep, skip step 1: HOPS then starts as a new one.")
	p.gap()
	p.say("If your data is in another folder now:")
	p.steps(slices.Concat([]step{d.findFolder()}, turnOff(in, oldOne), []step{d.upgradeFromFound(in)})...)
	d.hostKept(&p, in)
	return p.done()
}

// filesInPlace refuses a standard data folder that has something else in it than HOPS's data, or, not told, may have.
func (d *decider) filesInPlace(told bool) string {
	var p page
	data := d.Layout.Data()
	out := data + "-old-data"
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
	p.steps(step{prose("Move them out of the way:"), typed("sudo mv -T " + hopsfind.ShellQuote(data) + " " + hopsfind.ShellQuote(out))},
		step{prose("Install HOPS:"), typed(d.again().String())})
	return p.done()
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
	if link := (*LinkOut)(nil); errors.As(why, &link) {
		p.say("The new HOPS can only use what is in its own data folder. These steps put what the link points to in there, and " +
			"upgrade HOPS:")
		at, copied := hopsfind.ShellQuote(link.Link), hopsfind.ShellQuote(link.Link+".copy")
		var steps []step
		if in.PID != 0 && in.Kind == hopsfind.SystemService {
			steps = append(steps, step{prose("Stop HOPS:"), typed("sudo systemctl stop " + hopsfind.ShellQuote(in.Service))})
		} else if in.PID != 0 {
			steps = append(steps, step{prose("Stop HOPS. Press Ctrl+C in the window it was started in, or type:"), typed(fmt.Sprintf("sudo kill %d", in.PID))})
		}
		p.steps(append(steps,
			step{prose("Put a copy in the place of the link. If it says there is no such file, the disk that it is on isn't connected: connect that first."),
				typed("sudo cp -a " + hopsfind.ShellQuote(link.Target) + " " + copied + " && sudo rm " + at + " && sudo mv " + copied + " " + at)},
			d.upgradeFrom(in.DataDir, in))...)
		p.gap()
		p.say("If there is another link like it, the line in the last step names that one, and you do the same again.")
		d.hostKept(&p, in)
		return p.done()
	}
	p.unreadable(why, "Once HOPS opens with everything in it, type:", d.again())
	return p.done()
}

// unreadable is what to do about something that couldn't be read, by the reason why, nil if there is none; and then to type.
func (p *page) unreadable(why error, then prose, l line) {
	other := (*NotAFile)(nil)
	switch {
	case errors.As(why, &other):
		p.say("HOPS doesn't make such a thing: another program did. There is no data in it, so nothing is lost when you remove it:")
		p.run("sudo rm " + hopsfind.ShellQuote(other.Path))
		p.say("If it comes back, find out which program makes it, and have that keep it somewhere else.")
		then = "Then type:"
	case errors.Is(why, errChanged):
		p.say("Wait until nobody is changing anything in HOPS, and no other program is writing to that folder.")
		then = "Then type:"
	case errors.Is(why, fs.ErrPermission):
		p.say("This command may read everything on this computer's own disks, so that is most likely a folder of another computer, which keeps it " +
			"out. On that other computer, let root read the folder. For an NFS share, that is the option no_root_squash in its file /etc/exports.")
	default:
		p.say("That is most often a disk that isn't connected, or has a fault. To see what Linux says about its disks, type:")
		p.run("sudo dmesg | tail -n 30")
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
		out := d.Layout.Data() + "-old-data"
		p.say("These steps keep it, in another folder, and go on without it:")
		p.steps(step{prose("Move it out of the way:"), typed("sudo mv -T " + hopsfind.ShellQuote(d.Layout.Data()) + " " + hopsfind.ShellQuote(out))},
			step{prose("Run this command again:"), typed(d.again().String())})
		return p.done()
	}
	p.unreadable(why, "Once it can be read again, type:", d.again())
	return p.done()
}

func (d *decider) inContainer() string {
	var p page
	unsure := slices.ContainsFunc(d.Found.Blocked, func(line string) bool { return strings.Contains(line, "couldn't tell whether it runs in a container") })
	if unsure {
		p.say("HOPS runs on this computer, and it may run in a container: that couldn't be told. This command doesn't upgrade one in a container. Nothing was changed.")
	} else {
		p.say("HOPS runs in a container on this computer. This command doesn't upgrade that one. Nothing was changed.")
	}
	p.gap()
	p.say("If you use Docker:")
	p.steps(
		step{prose("Find the file that HOPS is set up in. This shows it, with its folder, under CONFIG FILES:"), typed("docker compose ls -a"),
			prose("It looks like /home/sam/hops/docker-compose.yml. If HOPS isn't in that list, it was started another way, such as with docker run. " +
				"The guide has the steps for Docker: " + guide + "#steps-for-docker")},
		step{words("Change <folder> to its folder, which is all of that up to the last /, and type:"), typed(`cd "<folder>"`)},
		step{words("Change <file> to the name of the file, which is what comes after the last /, and type this to open it:"), typed(`sudo nano "<file>"`),
			words("In the part for HOPS, find the line that has image: in it. If that line ends in a version, such as 3.1.0, change the version to %s. "+
				"Then press Ctrl+O and Enter to save the file, and Ctrl+X to close it.", d.Self)},
		step{prose("Type these lines, one at a time:"), typed("docker compose pull"), typed("docker compose up -d")},
	)
	p.gap()
	p.say("If this is a Proxmox computer and HOPS is in a Proxmox container, upgrade it in there:")
	inThere := d.again()
	inThere.from = ""
	p.steps(
		step{prose("Go into the container. Change <container ID> to its number, such as 105, which is in front of its name in the " +
			"Proxmox web page, and type:"), typed("pct enter <container ID>")},
		step{prose("Then type this in there:"), typed(inThere.asRoot())},
	)
	if unsure {
		p.gap()
		p.say("If it isn't in a container, stop it the way you started it, and then:")
		p.steps(d.findFolder(), d.upgradeFromFound(nil))
	}
	if len(d.Found.Blocked) > 0 {
		p.gap()
		p.WriteString(d.couldntLook(""))
	}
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
	p.say("Nothing was changed. As you may have a HOPS that wasn't found, this command has to ask before it goes on, and there is " +
		"nobody here to answer. Open a terminal on this computer, or connect to it with SSH, and type:")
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
		p.say("To upgrade one whose data folder couldn't be told, open a terminal on this computer, or connect to it with SSH, and " +
			"type this. It then says what to do:")
		p.run(d.again().String())
	}
	return p.done()
}
