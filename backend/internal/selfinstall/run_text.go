package selfinstall

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Every word of Run, Undo and Resume. The last lines are read by somebody whose dashboards were off a moment ago: they say
// first whether HOPS works, then what became of the data, and then exactly what to type, or that there is nothing to do.

// plainText is prose on one line.
func plainText(p prose) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(string(p)), " "), heldSpace, " ")
}

// reason is an error as a sentence of its own.
func reason(err error) prose {
	text := hopsfind.Shown(err.Error())
	first, n := utf8.DecodeRuneInString(text)
	text = string(unicode.ToUpper(first)) + text[n:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return prose(text)
}

// relinked says that links were written anew.
func relinked(n int) prose {
	points := "point"
	if n == 1 {
		points = "points"
	}
	return words("%s in the copy now %s to the copy, and not to the original.", prose(counted.Words(n, "link", "links")), prose(points))
}

// again is the line that runs this command again.
func (w *work) again() line {
	o := w.with.Options
	return line{url: o.URL, version: o.Version, host: o.Host, from: o.From, yes: o.Yes}
}

func (w *work) newName() prose { return words("HOPS %s", w.r.ToVersion) }

// oldHOPS is the HOPS that was there, with its version if that is known.
func (w *work) oldHOPS() prose {
	if w.r.FromVersion == "" {
		return "your old HOPS"
	}
	return words("HOPS %s", w.r.FromVersion)
}

// oldName is the same for the middle of a sentence about it.
func (w *work) oldName() prose {
	if w.r.FromVersion == "" {
		return "your HOPS"
	}
	return "your " + w.oldHOPS()
}

func (w *work) hadOld() bool { return w.r.Old.DataDir != "" }

// tryAgain ends a screen after which the command can simply be run again.
func (w *work) tryAgain(p *page, format string, a ...any) {
	p.gap()
	p.say(format, a...)
	p.run(w.again().String())
}

// ---- it works ----

// worked is for a new HOPS that works. failed is why the tidying up isn't finished, nil when it is.
func (w *work) worked(failed error) string {
	var p page
	switch {
	case w.kind() == Repair:
		p.say("%s works again, with all your data.", w.newName())
	case w.kind() == FreshInstall:
		p.say("%s is installed and running.", w.newName())
	default:
		p.say("%s is installed and running, with all your data.", w.newName())
	}
	p.gap()
	w.howToOpen(&p)
	w.aboutPort(&p)
	if w.kind() == FreshInstall {
		p.gap()
		p.say("To sign in the first time, click the gear at the top right and type the password admin. HOPS then asks you to choose a password of your own.")
	}
	if (w.kind() == FreshInstall || w.kind() == UseDataInPlace) && !w.onlyHere() {
		p.gap()
		p.say("If it opens on this computer but not on another one, the firewall of this computer may be keeping the others out: let port %d through it.", w.portNow())
	}
	if failed != nil {
		w.tidyLater(&p, failed)
	} else {
		w.aboutGoingBack(&p)
	}
	w.aboutKept(&p)
	w.notes(&p)
	return p.done()
}

func (w *work) portNow() int {
	port, _ := lastPort(w.r.Data) // it answered there a moment ago; the usual one is the best guess otherwise
	return port
}

// onlyHere: HOPS is told to answer only this computer itself.
func (w *work) onlyHere() bool {
	host := withoutBrackets(w.r.Host)
	a, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && a.IsLoopback()
}

// howToOpen is where HOPS is opened.
func (w *work) howToOpen(p *page) {
	host := withoutBrackets(w.r.Host)
	a, err := netip.ParseAddr(host)
	at := func(host string) string {
		u := url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(w.portNow()))}
		return u.String()
	}
	switch {
	case w.onlyHere():
		p.say("To open it, type this in a web browser on this computer. It doesn't answer other computers, because it is started with --host %s:", w.r.Host)
		p.run(at(host))
		return
	case host != "" && (err != nil || !a.IsUnspecified()):
	case w.with.Address != "":
		host = w.with.Address
	default:
		p.say("To open it, type this in a web browser, with this computer's address in place of %s:", prose(anAddress))
		p.run("http://" + anAddress + ":" + strconv.Itoa(w.portNow()))
		p.say("To see that address, type this here. It is the first one shown:")
		p.run("hostname -I")
		return
	}
	p.say("To open it, type this in a web browser:")
	p.run(at(host))
}

// aboutPort says that HOPS isn't at the port it is set to.
func (w *work) aboutPort(p *page) {
	if len(w.r.Ports) == 0 || w.r.Ports[0] <= 0 || w.r.Ports[0] == w.portNow() {
		return
	}
	p.gap()
	p.say("HOPS came up on port %d, and not on port %d, which it is set to. That happens when another program has that port. To see which one, type:", w.portNow(), w.r.Ports[0])
	p.run(fmt.Sprintf("sudo ss -ltnp 'sport = :%d'", w.r.Ports[0]))
	p.say("To have HOPS on port %d again, stop that program, and then type:", w.r.Ports[0])
	p.run("sudo systemctl restart " + serviceName)
}

func (w *work) goBackLine(p *page) {
	p.run("sudo " + hopsfind.ShellQuote(w.l.Program()) + " go-back")
}

// aboutGoingBack says what is kept of the old HOPS, and how to have it back.
func (w *work) aboutGoingBack(p *page) {
	switch w.kind() {
	case Move:
		p.gap()
		old := w.r.Old
		where := words("Its data is still in %s.", old.DataDir)
		if old.Program != "" && old.Program != w.l.Program() {
			where = words("It is still in %s, and its data in %s.", filepath.Dir(old.Program), old.DataDir)
		}
		off := prose("is off now, and doesn't start by itself any more")
		if old.Kind == hopsfind.ByHand {
			off = "is off now"
		}
		p.say("%s %s. %s To go back to it, type:", capital(w.oldName()), off, where)
		w.goBackLine(p)
		p.say("What you change in HOPS from now on isn't in the old one. Once you are sure that you won't go back, you can delete %s.", w.deletable())
		if old.Kind == hopsfind.ByHand {
			p.gap()
			p.say("You don't have to start HOPS yourself any more: it starts with this computer. If something starts the old one for you, such as a line in cron, take that out. Otherwise 2 of them will run.")
		}
	case UpgradeInPlace:
		p.gap()
		p.say("%s is kept, with a copy of your data from just before this. To go back to it, type:", capital(w.oldName()))
		w.goBackLine(p)
		p.say("What you change in HOPS from now on isn't in that copy.")
	case UseDataInPlace:
		p.gap()
		p.say("A copy of your data from just before this is in %s. Once you have seen that everything is there in HOPS, you can delete that copy.", Previous(w.r.Data))
	}
}

// deletable is what is left of an old HOPS that was moved.
func (w *work) deletable() prose {
	old := w.r.Old
	if old.Program == "" || old.Program == w.l.Program() {
		return words("%s", old.DataDir)
	}
	return words("the file %s and the folder %s", old.Program, old.DataDir)
}

func capital(p prose) prose { return prose(strings.ToUpper(string(p[:1]))) + p[1:] }

// aboutKept says where what made way is, for those who wonder where it went.
func (w *work) aboutKept(p *page) {
	place := w.l.Kept()
	if there, err := exists(w.keeping()); there || err != nil {
		place = w.keeping() // not tidied yet
	} else if w.kind() == Repair {
		if to := filepath.Join(place, "set-aside-"+w.stamp()); isThere(to) {
			place = to
		}
	}
	say := func(format string, a ...any) {
		p.gap()
		p.say(format, a...)
	}
	if w.r.Aside != "" && isThere(w.r.Aside) {
		say("The other HOPS data that was in %s is now in %s. If you don't need it, you can delete it.", w.r.Data, w.r.Aside)
	}
	if program := filepath.Join(place, filepath.Base(w.l.Program())); w.r.ProgramWas && w.r.Old.Program != w.l.Program() && isThere(program) {
		say("The program that was in %s before is now %s. If you don't need it, you can delete it.", w.l.Program(), program)
	}
	if unit := filepath.Join(place, ourService); w.r.Unit == unitWasMoved && w.r.Old.Service != ourService && isThere(unit) {
		say("The service hops that was on this computer before, and was off, is now in %s.", unit)
	}
	if earlier := w.l.KeptSetAside(w.stamp()); isThere(earlier) {
		say("What was kept from an earlier upgrade is now in %s. If you don't need it, you can delete it.", earlier)
	}
}

func isThere(path string) bool {
	there, err := exists(path)
	return there && err == nil
}

// tidyLater says that HOPS works and that the command wants to be run once more.
func (w *work) tidyLater(p *page, failed error) {
	p.gap()
	p.say("1 thing is left to do, and HOPS works without it: some of the copies made on the way aren't put away yet.")
	p.under("%s", reason(failed))
	p.say("Until that is done, you can't go back to an earlier HOPS. To finish it, type:")
	p.run(w.again().String())
}

// notes are the lines that steps left for the end.
func (w *work) notes(p *page) {
	for _, n := range w.r.Notes {
		p.gap()
		p.put("", prose(n))
	}
}

// ---- it didn't work, and everything is back ----

// notBegun is for what is refused before anything is done.
func (w *work) notBegun(err error) string {
	var p page
	p.say("HOPS %s wasn't installed. Nothing was changed.", w.with.Version)
	p.under("%s", reason(err))
	if no := (*hostHasNoEffect)(nil); errors.As(err, &no) {
		p.gap()
		p.say("To have HOPS answer only on %s:", no.host)
		p.steps(
			step{prose("Open that change:"), typed("sudo systemctl edit hops")},
			step{words("In the last line that starts with ExecStart=, put --host %s at the end, or in place of the --host that is there. Save it.", hopsfind.ShellQuote(no.host))},
			step{prose("Run this command again, without --host:"), typed(func() string { l := w.again(); l.host = ""; return l.String() }())},
		)
		return p.done()
	}
	w.diskFull(&p, err)
	w.tryAgain(&p, "Once that is put right, type this to try again:")
	return p.done()
}

// failed is for an install that is undone. why is what went wrong.
func (w *work) failed(why error, u *undone) string {
	var p page
	bad := (*NotReady)(nil)
	switch {
	case errors.Is(why, context.Canceled):
		p.say("Stopped, as you asked. HOPS %s isn't installed.", w.with.Version)
	case errors.As(why, &bad):
		p.say("HOPS %s was put in place, but it didn't work, so it was taken out again.", w.with.Version)
		p.under("%s", reason(why))
	default:
		p.say("HOPS %s wasn't installed.", w.with.Version)
		p.under("%s", reason(why))
	}
	p.gap()
	w.howItIsNow(&p, u)
	w.leftBehind(&p, u)
	if bad != nil {
		w.itsLog(&p)
	}
	w.diskFull(&p, why)
	if taken := (*portTaken)(nil); errors.As(why, &taken) {
		p.gap()
		p.say("Stop that program first, or give it another port.")
	}
	if bad != nil {
		w.tryAgain(&p, "Once that is put right, type this to try again:")
	} else {
		w.tryAgain(&p, "To try again, type:")
	}
	return p.done()
}

// howItIsNow says what became of the HOPS that was there: whether it runs, and what to type when it doesn't.
func (w *work) howItIsNow(p *page, u *undone) {
	old, log := capital(w.oldName()), "sudo journalctl -u "+hopsfind.ShellQuote(bareName(w.r.Old.Service))+" -n 50"
	switch {
	case w.kind() == FreshInstall:
		p.say("Everything that this command had put on this computer is gone again.")
	case !w.hadOld():
		p.say("Your data in %s is as it was, and everything else is too.", w.r.Data)
	case w.busy != nil:
		p.say("%s is as it was, with all your data. It is running now, so you can open it.", old)
	case !w.r.WasRunning:
		p.say("%s is as it was, with all your data. It wasn't running before, so it isn't running now.", old)
	case u.byHand:
		p.say("%s is as it was, with all your data, but it isn't running. It was started by hand, so only you can start it again. %s", old, w.typeAs())
		p.run(w.startLine())
	case u.silent == nil:
		p.say("%s is back as it was, with all your data, and it is running.", old)
	case w.r.FromVersion == "":
		p.say("%s is back as it was, with all your data. It was started again, but it isn't answering, just as before this command. To see why, type:", old)
		p.run(log)
	default:
		p.say("%s is back as it was, with all your data. It was started again, but it isn't answering yet.", old)
		p.under("%s", reason(u.silent))
		p.say("Wait a few minutes, and then open it as you always do. If it doesn't open, type this to see why:")
		p.run(log)
	}
}

// typeAs is who has to type the line that starts a HOPS by hand.
func (w *work) typeAs() prose {
	if w.r.Old.User == "" {
		return "To start it, type:"
	}
	return words("To start it, sign in as %s and type:", w.r.Old.User)
}

// startLine is what a HOPS was started with by hand.
func (w *work) startLine() string {
	old := w.r.Old
	all := []string{hopsfind.ShellQuote(old.Program)}
	for _, a := range old.Args {
		all = append(all, hopsfind.ShellQuote(a))
	}
	start := strings.Join(all, " ")
	if old.Dir != "" {
		start = "cd " + hopsfind.ShellQuote(old.Dir) + " && " + start
	}
	return start
}

// leftBehind names what couldn't be cleaned up, which harms nothing.
func (w *work) leftBehind(p *page, u *undone) {
	for _, one := range []struct {
		err   error
		after prose
		line  string
	}{
		{u.failed[stepAccount], "If you don't want that account, type:", "sudo userdel " + ourAccount},
		{u.failed[stepCopy], "You can delete that copy.", ""},
		{u.failed[stepFolder], "", ""},
		{u.cleared, "", ""},
	} {
		if one.err == nil || errors.Is(one.err, errWaits) {
			continue
		}
		p.gap()
		p.say("1 thing couldn't be cleaned up, which does no harm. %s %s", reason(one.err), one.after)
		if one.line != "" {
			p.run(one.line)
		}
	}
	w.notes(p)
}

// questions is where people ask for help.
const questions = "https://github.com/weaversgrainthorpe/HOPS/issues"

// itsLog is where to read what a HOPS wrote that didn't work.
func (w *work) itsLog(p *page) {
	if !isThere(w.l.FailedLog()) {
		return
	}
	p.gap()
	p.say("What HOPS %s wrote while it started is kept, and may say why it didn't work. To read it, type:", w.with.Version)
	p.run("sudo cat " + hopsfind.ShellQuote(w.l.FailedLog()))
	p.say("If you can't tell from that what to do, ask at %s and add what it wrote.", prose(questions))
}

func (w *work) diskFull(p *page, err error) {
	if !errors.Is(err, syscall.ENOSPC) {
		return
	}
	p.gap()
	p.say("Make room on the disk first. To see how full each disk is, type:")
	p.run("df -h")
}

// ---- it didn't work, and not everything is back ----

// notUndone is the one really bad case: the old HOPS couldn't be put back. It says how each part of it is now, and how to
// put it right by hand. why is what went wrong before, nil when a later run was undoing it.
func (w *work) notUndone(why error, u *undone) string {
	var p page
	switch {
	case !w.hadOld():
		p.say("HOPS %s isn't installed, and what it put on this computer couldn't all be taken away again.", w.r.ToVersion)
	case u.failed[stepStart] != nil:
		p.say("HOPS %s doesn't work, and it couldn't be turned off. So %s couldn't be put back yet.", w.r.ToVersion, w.oldName())
	case w.r.WasRunning && u.failed[stepStop] == nil && w.r.Old.Kind == hopsfind.SystemService:
		p.say("HOPS %s didn't get in place. %s was started again, but not everything is as it was before.", w.r.ToVersion, capital(w.oldName()))
	case w.busy != nil:
		p.say("HOPS %s didn't get in place. %s is running, but not everything is as it was before.", w.r.ToVersion, capital(w.oldName()))
	case w.r.WasRunning:
		p.say("Your dashboards can't be opened now. HOPS %s didn't get in place, and %s couldn't be put back.", w.r.ToVersion, w.oldName())
	default:
		p.say("HOPS %s didn't get in place, and %s couldn't be put back.", w.r.ToVersion, w.oldName())
	}
	if why != nil {
		p.under("What went wrong first: %s", reason(why))
	}
	var said []prose
	for _, s := range slices.Backward(jobs()) {
		if err := u.failed[s.name]; err != nil && !errors.Is(err, errWaits) && !slices.Contains(said, reason(err)) {
			said = append(said, reason(err))
			p.under("What couldn't be put back: %s", reason(err))
		}
	}
	p.gap()
	p.say("%s", w.whereTheDataIs())
	w.diskFull(&p, errors.Join(append(slices.Collect(maps.Values(u.failed)), why)...))
	p.gap()
	p.say("Do this first. Put right what is said above, if you can, or restart this computer. Then type this, which goes on where it stopped:")
	p.run(w.again().String())

	p.gap()
	p.say("If that doesn't help, this puts it back by hand. Type the lines one by one:")
	p.steps(w.byHandSteps(u)...)
	if !w.hadOld() && w.kind() == FreshInstall {
		return p.done()
	}
	p.gap()
	p.say("Until HOPS opens with everything in it, don't delete anything in %s, or any folder beside %s whose name starts with %s",
		w.l.ProgramDir(), w.r.Data, filepath.Base(w.r.Data)+".")
	return p.done()
}

// beforeIn is the folder that has the data as it was before, whole.
func (w *work) beforeIn() string {
	from := w.r.Aside
	switch {
	case w.kind() == Move:
		return w.r.Old.DataDir
	case w.keepsCopy():
		if !w.r.Changed {
			return w.r.Data
		}
		from = w.copied()
	}
	if !w.r.DataBack && from != "" && isThere(from) {
		return from
	}
	return w.r.Data
}

func (w *work) whereTheDataIs() prose {
	if w.kind() == FreshInstall && !w.r.DataWas {
		return "There was no HOPS data on this computer before, so none is lost."
	}
	in := w.beforeIn()
	if !isThere(in) {
		return words("Your data should be in %s, but that couldn't be seen now. If that is on a disk of its own, see that the disk is connected.", in)
	}
	return words("Your data isn't lost: as it was before, it is in %s.", in)
}

// byHandSteps puts back by hand what isn't back, going by what is on the disk now.
func (w *work) byHandSteps(u *undone) []step {
	var all []step
	sudo := func(words ...string) typed {
		for i, one := range words {
			words[i] = hopsfind.ShellQuote(one)
		}
		return typed("sudo " + strings.Join(words, " "))
	}
	unit := w.l.Unit()

	if (u.failed[stepStart] != nil || u.failed[stepBootOn] != nil) && isThere(unit) {
		all = append(all, step{words("Turn HOPS %s off:", w.r.ToVersion), sudo("systemctl", "disable", "--now", serviceName)})
	}

	if u.failed[stepData] != nil {
		all = append(all, w.dataByHand(sudo)...)
	} else {
		all = append(all, step{words("Your data needs nothing: it is as it was, in %s.", w.beforeIn())})
	}

	switch kept := w.keptProgram(); {
	case u.failed[stepProgram] != nil && isThere(kept):
		all = append(all, step{words("%s isn't in place. Put it back:", program(w)), sudo("mv", kept, w.l.Program())})
	case w.hadOld() && w.r.Old.Program == w.l.Program():
		all = append(all, step{words("The program needs nothing: it is the one from before, %s.", w.l.Program())})
	}

	put := step{words("The service hops from before isn't in place. Put it back:")}
	for _, part := range []string{".d", ""} { // the changes first: without them it would start another way
		if kept := w.keptUnit() + part; u.failed[stepUnit] != nil && isThere(kept) {
			if isThere(unit+part) && part != "" {
				put = append(put, sudo("mv", "-T", unit+part, unit+part+".unneeded-"+w.stamp()))
			}
			put = append(put, sudo("mv", "-T", kept, unit+part))
		}
	}
	switch {
	case len(put) > 1:
		all = append(all, append(put, sudo("systemctl", "daemon-reload")))
	case w.r.Unit == unitWasNone && isThere(unit) && u.failed[stepUnit] != nil:
		all = append(all, step{words("Take the service of HOPS %s away:", w.r.ToVersion), sudo("rm", unit), sudo("systemctl", "daemon-reload")})
	case w.r.Old.Service != "":
		all = append(all, step{words("The service %s needs nothing: its file is as it was.", bareName(w.r.Old.Service))})
	}
	all = append(all, w.startByHand(u, sudo)...)
	when := prose("When HOPS opens again, take away the note about this run.")
	if w.kind() == FreshInstall {
		when = "Take away the note about this run."
	}
	return append(all, step{when + " Otherwise the next run of this command would put things back once more:",
		sudo("rm", w.l.RecordFile())})
}

// program is what the kept program is.
func program(w *work) prose {
	if w.r.Old.Program == w.l.Program() {
		return words("The program of %s", w.oldName())
	}
	return words("The program that was in %s", w.l.Program())
}

// dataByHand puts the data back that made way, or was changed. The lines do for a folder that a disk is mounted on too.
func (w *work) dataByHand(sudo func(...string) typed) []step {
	data, from := w.r.Data, w.r.Aside
	away := data + ".unneeded-" + w.stamp()
	if w.keepsCopy() && w.r.Changed {
		from = w.copied()
	}
	var s step
	switch {
	case w.r.DataBack || w.kind() == Repair || w.keepsCopy() && !w.r.Changed || from != "" && !isThere(from):
		if w.r.Owners == nil {
			return nil
		}
		s = step{words("Your data is in its place, in %s, but HOPS may not be able to use it. Give it back to the account it belongs to:", data)}
	case from == "":
		if !isThere(data) {
			return nil
		}
		return []step{{words("What HOPS %s made in %s isn't needed. Move it out of the way:", w.r.ToVersion, data), sudo("mv", "-T", data, away)}}
	case !isThere(data):
		s = step{words("Your data isn't in its place. Put it back:"), sudo("mv", "-T", from, data)}
	default:
		s = step{words("What is in %s now isn't your data as it was before. Move that out of the way, and copy yours back:", data), sudo("mkdir", away),
			typed("sudo find " + hopsfind.ShellQuote(data) + " -mindepth 1 -maxdepth 1 -not -name lost+found -exec mv -t " + hopsfind.ShellQuote(away) + " {} +"),
			sudo("cp", "-a", from+"/.", data+"/")}
	}
	if o := w.r.Owners; o != nil {
		s = append(s, sudo("chown", "-R", fmt.Sprintf("%d:%d", o.UID, o.GID), data), sudo("chmod", fmt.Sprintf("%o", o.Mode.Perm()), data))
	}
	return []step{s}
}

func (w *work) startByHand(u *undone, sudo func(...string) typed) []step {
	old := w.r.Old
	if !w.hadOld() {
		return nil
	}
	if old.Kind == hopsfind.ByHand {
		if !w.r.WasRunning || w.busy != nil {
			return nil
		}
		return []step{{"Start HOPS again. " + w.typeAs(), typed(w.startLine())}}
	}
	switch {
	case w.r.WasEnabled && w.r.WasRunning && u.failed[stepStop] == nil:
		if u.failed[stepBootOff] == nil {
			return nil
		}
		return []step{{words("%s doesn't start by itself when this computer starts. Have it do that again:", capital(w.oldName())), sudo("systemctl", "enable", bareName(old.Service))}}
	case w.r.WasRunning && u.failed[stepStop] == nil:
		return nil
	case w.r.WasEnabled && w.r.WasRunning:
		return []step{{words("%s is off. Start it, now and whenever this computer starts:", capital(w.oldName())), sudo("systemctl", "enable", "--now", bareName(old.Service))}}
	case w.r.WasRunning:
		return []step{{words("%s is off. Start it:", capital(w.oldName())), sudo("systemctl", "start", bareName(old.Service))}}
	case w.r.WasEnabled:
		return []step{{words("%s wasn't running before. Have it start whenever this computer starts, as it did:", capital(w.oldName())), sudo("systemctl", "enable", bareName(old.Service))}}
	}
	return []step{{words("%s wasn't running before, and didn't start with this computer. So there is nothing to start.", capital(w.oldName()))}}
}

// ---- picking up an earlier run ----

// undoneFirst comes before the screen that says what will happen now.
func (w *work) undoneFirst(u *undone) string {
	var p page
	p.say("What the last run of this command did is undone.")
	w.howItIsNow(&p, u)
	w.leftBehind(&p, u)
	return p.done()
}

// startYourself: only the admin can start the old HOPS, and until it runs it can't be found.
func (w *work) startYourself(u *undone) string {
	var p page
	p.say("What the last run of this command did is undone.")
	w.howItIsNow(&p, u)
	w.leftBehind(&p, u)
	w.tryAgain(&p, "Start it before you go on: this command finds your HOPS by what is running. Once it opens, type this to install HOPS %s:", w.with.Version)
	return p.done()
}

// leftAsItIs is for a run that stopped after the new HOPS had been started: nothing is put back.
func (w *work) leftAsItIs(err error) string {
	var p page
	if errors.Is(err, context.Canceled) {
		p.say("Stopped, as you asked. HOPS %s is in place, but whether it works isn't checked yet.", w.r.ToVersion)
	} else {
		p.say("HOPS %s is in place, but whether it works couldn't be checked.", w.r.ToVersion)
		p.under("%s", reason(err))
	}
	p.say("Nothing was put back.")
	w.diskFull(&p, err)
	w.tryAgain(&p, "To go on with it, type:")
	return p.done()
}

// dataGone: the folder isn't there that the new HOPS keeps its data in.
func (w *work) dataGone(err error) string {
	var p page
	p.say("HOPS %s was put in place by the last run of this command, but its data isn't in %s now. Nothing was changed.", w.r.ToVersion, w.r.Data)
	if err != nil {
		p.under("%s", reason(err))
	}
	p.gap()
	p.say("If that folder is on a disk of its own, that disk may not be connected. Connect it. This shows what is in the folder, and %s has to be in it:", database)
	p.run("sudo ls " + hopsfind.ShellQuote(w.r.Data))
	w.tryAgain(&p, "When it is there, type this to go on:")
	return p.done()
}

// doesntWork begins each screen about a HOPS that the last run started and that doesn't work now.
func (w *work) doesntWork(p *page, bad error) {
	p.say("HOPS %s is in place, but it doesn't work.", w.r.ToVersion)
	p.under("%s", reason(bad))
}

func lastChange(t time.Time) prose {
	if t.IsZero() {
		return "never"
	}
	return moment(t)
}

func (w *work) askBack(bad error, from string, before, now time.Time) string {
	var p page
	w.doesntWork(&p, bad)
	p.gap()
	if w.hadOld() {
		p.say("You can go back to %s, with your data as it was before.", w.oldHOPS())
	} else {
		p.say("You can take it out again, and have your data back as it was before.")
	}
	p.under("Your data from before was last changed on: %s", lastChange(before))
	p.under("The data HOPS %s uses was last changed on: %s", w.r.ToVersion, lastChange(now))
	p.gap()
	p.say("If you do, what was changed since then isn't in it. It isn't deleted: it is kept in a new folder beside %s. If you don't, everything stays as it is now.", w.r.Data)
	p.gap()
	if !w.hadOld() {
		return p.done() + "Take it out? [y/N]"
	}
	return p.done() + "Go back? [y/N]"
}

func (w *work) askRemove(bad error, now time.Time) string {
	var p page
	w.doesntWork(&p, bad)
	p.gap()
	p.say("You can take it out again. There was no HOPS on this computer before.")
	p.under("Its data was last changed on: %s", lastChange(now))
	p.gap()
	p.say("That data isn't deleted: it is kept in a new folder beside %s. If you answer n, everything stays as it is now.", w.r.Data)
	p.gap()
	return p.done() + "Take it out? [y/N]"
}

func (w *work) askRepair(bad error) string {
	var p page
	w.doesntWork(&p, bad)
	p.gap()
	p.say("The last run of this command put its program and service in place again. You can have the ones from before back. Your data stays as it is, whatever you answer.")
	p.gap()
	return p.done() + "Put them back? [y/N]"
}

// helpWith is what to look at when HOPS doesn't work and stays in place.
func (w *work) helpWith(p *page) {
	p.gap()
	p.say("To see what HOPS wrote, type:")
	p.run("sudo journalctl -u " + serviceName + " -n 50")
	if backup := w.safetyBackup(); backup != "" {
		p.gap()
		p.say("HOPS made a safety backup of your data before it changed anything. Don't delete it: %s", backup)
	}
}

func (w *work) keptAnyway(bad error) string {
	var p page
	p.say("Nothing was put back, as you answered. HOPS %s is still in place, and doesn't work yet.", w.r.ToVersion)
	p.under("%s", reason(bad))
	w.helpWith(&p)
	w.tryAgain(&p, "This checks it once more, and asks you again if it still doesn't work:")
	return p.done()
}

func (w *work) notAnswered(bad error) string {
	var p page
	w.doesntWork(&p, bad)
	p.gap()
	p.say("Whether to put back what was there before is for you to say, and nobody answered. Nothing was put back.")
	w.helpWith(&p)
	w.tryAgain(&p, "To be asked, open a terminal window on this computer and type:")
	return p.done()
}

func (w *work) cantGoBack(bad, err error) string {
	var p page
	w.doesntWork(&p, bad)
	p.gap()
	p.say("What was there before can't be put back by this command, so nothing was changed.")
	p.under("%s", reason(err))
	w.helpWith(&p)
	w.tryAgain(&p, "This checks HOPS once more:")
	return p.done()
}

// wentBack is for the admin who chose to go back.
func (w *work) wentBack(u *undone) string {
	var p page
	switch {
	case w.kind() == Repair:
		p.say("The program and the service from before are back. Your data wasn't changed.")
	case w.kind() == FreshInstall:
		p.say("HOPS %s is taken out.", w.r.ToVersion)
	default:
		p.say("HOPS %s is taken out, and what was there before is back.", w.r.ToVersion)
	}
	if w.kind() != FreshInstall {
		w.howItIsNow(&p, u)
	}
	if w.r.Newer != "" && isThere(w.r.Newer) {
		p.gap()
		p.say("The data that HOPS %s used is kept in %s. If you don't need what was changed in it, you can delete it.", w.r.ToVersion, w.r.Newer)
	}
	w.leftBehind(&p, u)
	w.itsLog(&p)
	w.tryAgain(&p, "To install HOPS %s after all, type:", w.with.Version)
	return p.done()
}

// workedBefore: the last run saw HOPS work, and only tidied up. Now it doesn't.
func (w *work) workedBefore(bad error) string {
	var p page
	p.say("HOPS %s was installed by the last run of this command and worked then, but it doesn't now.", w.r.ToVersion)
	p.under("%s", reason(bad))
	w.helpWith(&p)
	if w.kind() == Move || w.kind() == UpgradeInPlace {
		p.gap()
		p.say("%s is kept. To go back to it, type:", capital(w.oldName()))
		w.goBackLine(&p)
	}
	w.tryAgain(&p, "To have HOPS put in place once more and checked, type:")
	return p.done()
}

// ---- a data folder that was never finished ----

func (w *work) notSettled(p Plan, err error, stopped bool) string {
	var g page
	g.say("What is in %s couldn't be made whole.", p.Settle)
	g.under("%s", reason(err))
	g.gap()
	if stopped {
		g.say("HOPS is off, so that it doesn't start on data that isn't whole. Don't start it yet.")
	}
	g.say("Nothing was deleted.")
	w.diskFull(&g, err)
	w.tryAgain(&g, "Once that is put right, type this to try again:")
	return g.done()
}

func (w *work) settled(folder string) string {
	var p page
	p.say("What is in %s is whole again.", folder)
	return p.done()
}
