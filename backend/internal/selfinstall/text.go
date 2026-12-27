package selfinstall

import (
	"cmp"
	"fmt"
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

// installLine is what people type to install or upgrade.
const installLine = "curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash"

// again is that line with options, each word quoted where the shell needs it.
func again(options ...string) string {
	line := installLine
	for i, o := range options {
		if i == 0 {
			line += " -s --"
		}
		line += " " + hopsfind.ShellQuote(o)
	}
	return line
}

// same is that line with what was given this time, and more.
func (d *decider) same(more ...string) string {
	if d.o.From != "" {
		more = append([]string{"--from", d.o.From}, more...)
	}
	return again(more...)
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
		if !empty && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) > widest {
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
	case fromWindow(in):
		return "It was started by hand"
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
	return ". Its version couldn't be read, as it isn't answering."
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
	d.others(&p, in)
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

func (d *decider) onlyData(size Tree) string {
	var p page
	when := prose("")
	if !size.Newest.IsZero() {
		when = words(", last changed on %s", day(size.Newest))
	}
	p.say("Found your HOPS data in %s%s, but no HOPS program. This installs HOPS %s and uses that data.", d.Layout.Data(), when, d.Self)
	return p.done()
}

// willDo is the numbered list, and what becomes of what was there. in is nil when there was no HOPS.
func (d *decider) willDo(a Action, in *hopsfind.Install, data string, size Tree, same bool) string {
	var steps []prose
	if a == Move && d.DataInPlace != nil {
		when := prose("")
		if !d.DataInPlace.Newest.IsZero() {
			when = words(", last changed on %s", moment(d.DataInPlace.Newest))
		}
		steps = append(steps, words("Set aside the other HOPS data that is in %s now%s. It is kept, in a folder beside it called %s and then the time",
			data, when, filepath.Base(data)+".set-aside-"))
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
	}
	return words("it isn't run by the service %s", serviceName)
}

// notes are what else the admin should know before answering, each with an empty line before it.
func (d *decider) notes(in *hopsfind.Install, a Action, size Tree, lost []lostLine, unknown []need) string {
	var p page
	if in != nil {
		p.aboutStart(in, a, lost, d.Units[in.Service] != "")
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
	}
	d.others(&p, in)
	return p.done()
}

// aboutStart is what changes in how HOPS is started.
func (p *page) aboutStart(in *hopsfind.Install, a Action, lost []lostLine, unitKnown bool) {
	if in.Kind == hopsfind.ByHand && in.Program != "" {
		p.WriteString("\n")
		p.say("If something starts that HOPS for you, such as a line in cron, take that out before you go ahead. Otherwise 2 of " +
			"them will run.")
	}
	if in.Kind == hopsfind.SystemService && in.Service != serviceFile {
		p.WriteString("\n")
		p.say("The new service is called %s. The old one, %s, is turned off.", serviceName, bareName(in.Service))
	}
	switch in.Host {
	case "":
	case "0.0.0.0", "::", "[::]":
		p.WriteString("\n")
		p.say("Your HOPS is started with --host %s, so it answers on every address of this computer. The new one does too.", in.Host)
	default:
		p.WriteString("\n")
		p.say("Your HOPS is started with --host %s, so it answers only on that address. The new one does too.", in.Host)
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
		p.say("The service %s has lines of its own that aren't carried over. HOPS works without them:", bareName(in.Service))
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
	}
	if in.Kind == hopsfind.SystemService && !unitKnown {
		p.WriteString("\n")
		p.say("Couldn't read the file of the service %s. If you added lines of your own to it, they aren't carried over. HOPS works "+
			"without them. To see what is in it, type:", bareName(in.Service))
		p.run("systemctl cat " + hopsfind.ShellQuote(in.Service))
	}
}

// others names every other HOPS that was found.
func (d *decider) others(p *page, in *hopsfind.Install) {
	for _, other := range slices.Concat(d.hops, d.twins) {
		if other == in || other.Program == "" {
			continue
		}
		p.WriteString("\n")
		if in != nil && in.Program == other.Program && other.Program == d.Layout.Program() {
			p.say("Also found: another HOPS that uses the same program, with its data in %s. %s. It is upgraded too, the next time it "+
				"starts.", cmp.Or(other.DataDir, "a folder that couldn't be told"), how(other))
			continue
		}
		p.say("Also found, and left alone: %s in %s.", d.called(other), folderOf(other))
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

// couldntLook lists the places where a HOPS could be that wasn't found.
func (d *decider) couldntLook() string {
	var p page
	p.say("Couldn't look everywhere, so a HOPS could have been missed here:")
	for _, place := range d.Found.Blocked {
		p.under("%s", prose(place))
	}
	if d.HasTerminal {
		p.say("If you have a HOPS there, answer n, start it, and run this command again.")
	}
	return p.done()
}

// programGone lists the services called hops whose program isn't there.
func (d *decider) programGone(services []string) string {
	var p page
	p.say("This may be a HOPS on a disk that isn't connected:")
	for _, s := range services {
		p.under("%s", prose(s))
	}
	if d.HasTerminal {
		p.say("If it is, answer n, connect the disk, and run this command again. If you deleted that HOPS, answer y: its service " +
			"is replaced.")
	}
	return p.done()
}

// list is the HOPS there are to choose from.
func (d *decider) list() string {
	var p page
	p.say("Found %s of HOPS on this computer:", prose(counted.Words(len(d.hops), "copy", "copies")))
	for i, in := range d.hops {
		p.gap()
		p.put(fmt.Sprintf("  %d. ", i+1), words("%s in %s%s", d.called(in), folderOf(in), d.noVersion(in)))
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

func pickingUp(r Record) string {
	var p page
	began := words("The last run of this command, on %s,", moment(r.At))
	old := prose("HOPS")
	if r.FromVersion != "" {
		old = words("HOPS %s", r.FromVersion)
	}
	switch {
	case r.Stage == StageChecked:
		p.say("%s was cut off when HOPS %s was in place and working. Only tidying up was left.", began, r.ToVersion)
		p.gap()
		p.say("This finishes it. There is nothing you need to do.")
	case r.Stage.started():
		p.say("%s started HOPS %s, but was cut off before it could check that it works.", began, r.ToVersion)
		p.gap()
		p.say("This checks it now. If it works, that finishes the job. If it doesn't, nothing is put back without asking you " +
			"first, as you may have changed things in HOPS since then.")
	case Action(r.Kind) == FreshInstall:
		p.say("%s was cut off before HOPS %s was started.", began, r.ToVersion)
		p.gap()
		p.say("This first removes what was put in place then, and starts again from the beginning.")
	case r.Old.DataDir == "":
		p.say("%s was cut off before HOPS %s was started. Your data hasn't been changed.", began, r.ToVersion)
		p.gap()
		p.say("This first puts everything back as it was, and starts again from the beginning.")
	default:
		p.say("%s was cut off before HOPS %s was started. Your data hasn't been changed.", began, r.ToVersion)
		p.gap()
		p.say("This first puts your %s back as it was, and starts again from the beginning.", old)
	}
	return p.done()
}

func recordDamaged(f Facts) string {
	var p page
	record := f.Layout.RecordFile()
	p.say("An earlier run of this command was cut off, and what it wrote down about how far it got can't be read:")
	p.under("%s", f.RecordProblem)
	p.gap()
	p.say("Nothing was changed. Without that, this command can't finish or undo that run by itself. These steps start again from " +
		"what is here now:")
	p.steps(
		step{prose("Move that file out of the way:"),
			typed("sudo mv " + hopsfind.ShellQuote(record) + " " + hopsfind.ShellQuote(strings.TrimSuffix(record, ".json")+".damaged"))},
		step{prose("Run this command again. It says what it found, and what it will do about it:"), typed(again())},
	)
	p.gap()
	p.say("Your data isn't lost: this command never deletes the data it began with. Until HOPS works again, don't delete %s, or "+
		"any folder beside it whose name starts with %s", f.Layout.Data(), filepath.Base(f.Layout.Data())+".")
	return p.done()
}

// ---- why nothing happens ----

// oldOne is the HOPS to upgrade, in a step.
const oldOne prose = "your old HOPS"

// turnOff is how the admin stops which HOPS it is, one a HOPS that this command can't, or mustn't, stop by itself, and keeps it from starting
// again. None if it is off.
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
		return []step{{words(string(off)+". In a terminal, signed in as %s and without sudo, type:", accountOf(in)), disable(in.Service, true)}}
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
	case fromWindow(in):
		return []step{{stop + ":", kill}}
	case in.StartedByUserService:
		return []step{{words(string(off)+". If it was started in a terminal window, press Ctrl+C in that window. If not, in a terminal, "+
			"signed in as %s and without sudo, type:", accountOf(in)), disable(in.StartedBy, true)}}
	case in.StartedBy != "":
		return []step{{words(string(off)+". If the service %s does nothing but start HOPS, type:", bareName(in.StartedBy)), disable(in.StartedBy, false),
			words("If it does other things too, that would stop them as well. Take HOPS out of what it starts instead, and then type:"), kill}}
	case in.Kind == hopsfind.SystemService && active(in):
		return []step{{off + ":", disable(in.Service, false)}}
	case in.PID != 0:
		return []step{{stop + ". Press Ctrl+C in the window it was started in, or type:", kill}}
	}
	return nil
}

// linkOut begins Measure's refusal of a link that points outside the data folder.
const linkOut = "the link "

func isCron(service string) bool {
	return slices.Contains([]string{"cron.service", "crond.service", "cronie.service"}, service)
}

// fromWindow reports whether a HOPS was started by someone who signed in, over SSH or at the screen, on a system where
// that makes it part of the service that let them in: turning that off would lock everybody out.
func fromWindow(in *hopsfind.Install) bool {
	name, _, _ := strings.Cut(bareName(in.StartedBy), "@")
	return !in.StartedByUserService && slices.Contains([]string{"ssh", "sshd", "dropbear", "getty", "serial-getty", "console-getty", "container-getty"}, name)
}

// upgradeFrom is the last step: this command, for the data in folder.
func upgradeFrom(folder string) step {
	return step{prose("Upgrade it:"), typed(again("--from", folder))}
}

func (d *decider) isNewer(in *hopsfind.Install, version string, inPlace bool) string {
	var p page
	p.say("This computer has HOPS %s, which is newer than HOPS %s, the one this command installs. Nothing was changed, and "+
		"there is nothing you need to do.", version, d.Self)
	p.under("It is in %s, and its data is in %s", folderOf(in), in.DataDir)
	if inPlace {
		p.gap()
		p.say("If you upgraded to HOPS %s and want the HOPS you had before it, type:", version)
		p.run("sudo " + hopsfind.ShellQuote(d.Layout.Program()) + " go-back")
	}
	return p.done()
}

// portSetting is where HOPS's port is changed.
const portSetting prose = "Settings › Global settings › Server › Port HOPS answers on"

// otherPort refuses a --port that isn't HOPS's own. data is its data folder, "" for a new HOPS, and port its own, 0 when
// that isn't known.
func (d *decider) otherPort(data string, port int) string {
	var p page
	switch {
	case data == "":
		p.say("--port %d: a new HOPS install always starts on %d. Install without --port, then change the port in HOPS under %s. "+
			"Nothing was changed.", d.o.Port, port, portSetting)
		p.gap()
		p.say("To install it, type:")
	case port == 0:
		p.say("--port %d: this command doesn't change HOPS's port, and couldn't find out which one HOPS is set to. Nothing was "+
			"changed.", d.o.Port)
		p.gap()
		p.say("HOPS keeps its port when it is upgraded. To upgrade it, type:")
	default:
		p.say("--port %d, but HOPS is configured to listen on %d. Change the port in HOPS under %s, or run this again without "+
			"--port. Nothing was changed.", d.o.Port, port, portSetting)
		p.gap()
		p.say("To upgrade HOPS and keep it on %d, type:", port)
	}
	p.run(d.same())
	return p.done()
}

func (d *decider) portTaken(data, holder string) string {
	var p page
	port := d.Ports[data]
	if data == "" {
		p.say("A new HOPS starts on port %d, but another program is using that port: %s. Nothing was changed.", newHOPSPort, holder)
		p.gap()
		p.say("Stop that program, and then type:")
		p.run(d.same())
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
	p.run(d.same())
	return p.done()
}

func (d *decider) noRoom(n need, copies bool) string {
	var p page
	what := prose("the new program and some room to work in")
	if copies {
		what = "the new program, a copy of your data, and the safety backup that HOPS makes when it updates your data"
	}
	free := d.Free[n.folder]
	p.say("There isn't enough room on the disk that holds %s. This needs %s there, for %s. Only %s is free. Nothing was changed.",
		n.folder, sizeWords(n.bytes), what, freeWords(free))
	p.gap()
	p.say("Free at least another %s, and then type:", sizeWords(n.bytes-free))
	p.run(d.same())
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
	p.steps(append(turnOff(in, oldOne), upgradeFrom(in.DataDir))...)
	return p.done()
}

// findFolder is how to find a data folder. Its last words are for the step after it.
func findFolder() step {
	return step{prose("Find its data folder, which is the one with the file hops.db in it. This looks through the whole computer, " +
		"so it can take a few minutes:"), typed(`sudo find / -name hops.db -not -path "*/backups/*" 2>/dev/null`)}
}

// upgradeFromFound is the step after findFolder.
func upgradeFromFound() step {
	return step{prose("Change <data_folder> to that folder, without /hops.db at the end, such as /srv/hops/data, and type:"),
		typed(installLine + " -s -- --from <data_folder>")}
}

func (d *decider) dataFolderUnknown(in *hopsfind.Install) string {
	var p page
	why := prose("")
	for _, line := range d.Found.Looked {
		if len(in.How) == 0 {
			break
		}
		if _, reason, ok := strings.Cut(line, in.How[0]+": couldn't tell its data folder: "); ok {
			why = prose(": " + reason)
		}
	}
	p.say("This command couldn't tell where that one keeps its data%s. Nothing was changed.", why)
	p.gap()
	p.say("These steps upgrade it:")
	p.steps(slices.Concat([]step{findFolder()}, turnOff(in, oldOne), []step{upgradeFromFound()})...)
	return p.done()
}

func (d *decider) fromNotFound() string {
	var p page
	for _, line := range d.Found.Blocked {
		if strings.Contains(line, "("+hopsfind.FromFolder+")") {
			p.say("The folder given with --from couldn't be looked at. Nothing was changed.")
			p.under("%s", prose(line))
			p.gap()
			p.unreadable("Once it can be read again, type:", d.same())
			return p.done()
		}
	}
	p.say("There is no HOPS data in %s, the folder given with --from: the file hops.db isn't in it. Nothing was changed.", d.o.From)
	p.gap()
	p.say("To upgrade the right one:")
	p.steps(findFolder(), upgradeFromFound())
	return p.done()
}

// mayBeUsing refuses a folder that a HOPS whose data folder isn't known may be using.
func (d *decider) mayBeUsing(in, other *hopsfind.Install) string {
	var p page
	p.say("HOPS was also found in %s. %s, and its data folder couldn't be told, so it may be using this data. If it is, you "+
		"would have 2 copies of HOPS. Nothing was changed.", folderOf(other), how(other))
	p.gap()
	p.say("These steps upgrade HOPS:")
	p.steps(append(turnOff(other, words("the HOPS in %s", folderOf(other))), upgradeFrom(in.DataDir))...)
	return p.done()
}

func (d *decider) sameData(in, other *hopsfind.Install) string {
	var p page
	p.say("HOPS is also started another way, on the same data. That one is in %s. %s. If it stayed on, you would have 2 copies of "+
		"HOPS. Nothing was changed.", folderOf(other), how(other))
	p.gap()
	p.say("These steps upgrade HOPS:")
	p.steps(append(turnOff(other, words("the HOPS in %s", folderOf(other))), upgradeFrom(in.DataDir))...)
	return p.done()
}

// placeTaken refuses to put a HOPS where there is another.
func (d *decider) placeTaken(in, other *hopsfind.Install) string {
	var p page
	p.say("There is already another HOPS where this one would go: %s in %s. Nothing was changed.", d.called(other), folderOf(other))
	p.gap()
	p.say("To upgrade the one in %s, and leave the other alone, type:", folderOf(other))
	p.run(again())
	p.gap()
	p.say("To have the one from %s there instead:", in.DataDir)
	steps := turnOff(other, words("the HOPS in %s", folderOf(other)))
	if other.Program == d.Layout.Program() {
		steps = append(steps, step{prose("Remove its program and its service. Its data stays where it is:"),
			typed("sudo rm -rf " + hopsfind.ShellQuote(other.Program) + " " + hopsfind.ShellQuote(d.Layout.Unit()) + " " + hopsfind.ShellQuote(d.Layout.UnitDropIns()))})
	}
	p.steps(append(steps, upgradeFrom(in.DataDir))...)
	return p.done()
}

// nameTaken refuses to write over the service of a HOPS that is to be left alone.
func (d *decider) nameTaken(in, other *hopsfind.Install) string {
	var p page
	p.say("The new HOPS runs as the service %s, and another HOPS already uses that name: %s in %s. Nothing was changed.", serviceName,
		d.called(other), folderOf(other))
	if other.DataDir != "" {
		p.gap()
		p.say("To upgrade that one instead, type:")
		p.run(again("--from", other.DataDir))
	}
	const newName = serviceName + "-other.service"
	file, changes := d.Layout.Unit(), ""
	for line := range strings.Lines(d.Units[other.Service]) {
		name, ok := strings.CutPrefix(strings.TrimSpace(line), "# /")
		switch {
		case ok && strings.HasSuffix(name, "/"+serviceFile):
			file = "/" + name
		case ok && strings.Contains(name, "/"+serviceFile+".d/"):
			changes = "/" + filepath.Dir(name)
		}
	}
	rename := step{words("Give the service of the HOPS in %s another name, %s. That one stays as it is otherwise. Type these lines, one at a time:",
		folderOf(other), bareName(newName))}
	if active(other) {
		rename = append(rename, typed("sudo systemctl disable --now "+serviceFile))
	}
	move := func(from, end string) {
		to := filepath.Join(filepath.Dir(d.Layout.Unit()), newName) + end
		rename = append(rename, typed("sudo mv "+hopsfind.ShellQuote(from)+" "+hopsfind.ShellQuote(to)))
	}
	move(file, "")
	if changes != "" {
		move(changes, ".d")
	}
	rename = append(rename, typed("sudo systemctl daemon-reload"))
	switch {
	case other.PID != 0 && other.Enabled:
		rename = append(rename, typed("sudo systemctl enable --now "+newName))
	case other.Enabled:
		rename = append(rename, typed("sudo systemctl enable "+newName))
	case other.PID != 0:
		rename = append(rename, typed("sudo systemctl start "+newName))
	}
	p.gap()
	p.say("To upgrade the one in %s:", cmp.Or(folderOfProgram(in), in.DataDir))
	p.steps(rename, upgradeFrom(in.DataDir))
	return p.done()
}

// folderOfProgram is folderOf, or "" for a HOPS of which only the data is known.
func folderOfProgram(in *hopsfind.Install) string {
	if in.Program == "" {
		return ""
	}
	return folderOf(in)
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
		upgradeFrom(out)})...)
	p.gap()
	p.say("If you want your old HOPS again after that, move the data back first:")
	p.run("sudo mv -T " + hopsfind.ShellQuote(out) + " " + hopsfind.ShellQuote(in.DataDir))
	return p.done()
}

// unfit refuses data that can't be copied; why is Measure's reason, nil when it wasn't measured.
func (d *decider) unfit(in *hopsfind.Install, why error) string {
	var p page
	if why == nil {
		why = fmt.Errorf("what is in %s isn't known", in.DataDir)
	}
	p.say("Your data can't be copied, for the reason below. Nothing was changed.")
	p.under("%s", why)
	p.gap()
	if strings.HasPrefix(why.Error(), linkOut) {
		p.say("The new HOPS can only use what is in its own data folder. These steps put what the link points to in there, and " +
			"upgrade HOPS:")
		stop := step{prose("Stop HOPS:"), typed("sudo systemctl stop " + hopsfind.ShellQuote(in.Service))}
		if in.Kind != hopsfind.SystemService {
			stop = step{prose("Stop HOPS. Press Ctrl+C in the window it was started in, or type:"), typed(fmt.Sprintf("sudo kill %d", in.PID))}
		}
		steps := []step{
			{prose("Change <link> to the first name above, and <target> to the second, the one it points to, each with its quotes, and type:"),
				typed("sudo rm <link> && sudo cp -a <target> <link>")},
			upgradeFrom(in.DataDir)}
		if in.PID != 0 {
			steps = slices.Insert(steps, 0, stop)
		}
		p.steps(steps...)
		return p.done()
	}
	p.unreadable("Once HOPS opens with everything in it, type:", d.same())
	return p.done()
}

// unreadable is what to do about something that couldn't be read, and then to type.
func (p *page) unreadable(then prose, line string) {
	p.say("That is most often a disk that isn't connected, or has a fault. To see what Linux says about its disks, type:")
	p.run("sudo dmesg | tail -n 30")
	p.gap()
	p.put("", then)
	p.run(line)
}

// dataInPlaceUnfit refuses to go on when what is in the standard data folder can't be looked at: it could be a HOPS's.
func (d *decider) dataInPlaceUnfit(why error) string {
	var p page
	p.say("There is something in %s, where HOPS keeps its data, and it couldn't be looked at. It may be your HOPS data. Nothing "+
		"was changed.", d.Layout.Data())
	p.under("%s", why)
	p.gap()
	p.unreadable("Once it can be read again, type:", d.same())
	return p.done()
}

func (d *decider) inContainer() string {
	var p page
	p.say("HOPS runs in a container on this computer. This command doesn't upgrade that one. Nothing was changed.")
	p.gap()
	p.say("If you use Docker, go to the folder with the docker-compose.yml of HOPS. If its image: line ends in a version, such as "+
		"3.1.0, change that to %s. Then type:", d.Self)
	p.run("docker compose pull")
	p.run("docker compose up -d")
	p.say("To see which folder that is, type this, and look under CONFIG FILES:")
	p.run("docker compose ls -a")
	p.gap()
	p.say("If this is a Proxmox computer and HOPS is in a Proxmox container, upgrade it in there:")
	p.steps(
		step{prose("Go into the container. Change <container ID> to its number, such as 105, which is in front of its name in the " +
			"Proxmox web page, and type:"), typed("pct enter <container ID>")},
		step{prose("Then type this in there:"), typed(strings.Replace(installLine, "| sudo bash", "| bash", 1))},
	)
	return p.done()
}

func (d *decider) nobodyToAsk() string {
	var p page
	p.say("Nothing was changed. As you may have a HOPS that wasn't found, this command has to ask before it goes on, and there is " +
		"nobody here to answer. Open a terminal on this computer, or connect to it with SSH, and type:")
	p.run(d.same())
	return p.done()
}

func (d *decider) moveNeedsYes() string {
	var p page
	p.say("Nothing was changed. Moving HOPS needs a yes, and there is nobody here to give it. If the list above is what you want, type:")
	p.run(d.same("--yes"))
	return p.done()
}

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
		steps = append(steps, step{typed(again("--from", in.DataDir, "--yes"))})
	}
	p.steps(steps...)
	if unknown {
		p.gap()
		p.say("To upgrade one whose data folder couldn't be told, open a terminal on this computer, or connect to it with SSH, and " +
			"type this. It then says what to do:")
		p.run(again())
	}
	return p.done()
}
