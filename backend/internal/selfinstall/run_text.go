package selfinstall

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Every word of Run. The last lines are read by somebody whose dashboards were off a moment ago: they say
// first whether HOPS works, then what became of the data, and then exactly what to type, or that there is nothing to do.

// plainText is prose on one line.
func plainText(p prose) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(string(p)), " "), heldSpace, " ")
}

// aPath is the place of a file or folder in quotes, which can have spaces in it. It isn't broken over 2 lines.
var aPath = regexp.MustCompile(`"(?:/|[A-Za-z]:\\)[^"]*"`)

// reason is an error as a sentence of its own.
func reason(err error) prose {
	text := aPath.ReplaceAllStringFunc(hopsfind.Shown(err.Error()), func(path string) string { return strings.ReplaceAll(path, " ", heldSpace) })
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

// again is the line that runs this command again. An old HOPS that was started by hand is only found while it runs: once it was told to stop,
// the line leads to its data, or the next run would install a new HOPS without it.
func (w *work) again() line {
	if w.onlyFoundRunning() {
		return w.asking().from(w.old.DataDir, &w.old)
	}
	return w.asking().again()
}

func (w *work) asking() *decider {
	return &decider{Facts: Facts{Layout: w.l}, o: w.with.Options}
}

func (w *work) onlyFoundRunning() bool { return w.asked && w.old.Kind == hopsfind.ByHand }

// whyHost comes after that line, when it has a --host that wasn't typed.
func (w *work) whyHost(p *page) {
	if w.onlyFoundRunning() {
		w.asking().hostKept(p, &w.old)
	}
}

// system is what is typed and named otherwise on each system.
func (w *work) system() systemWords { return w.l.On.words() }

func (w *work) newName() prose { return words("HOPS %s", w.with.Version) }

// oldHOPS is the HOPS that was there, with its version if that is known.
func (w *work) oldHOPS() prose {
	if w.with.FromVersion == "" {
		return "your old HOPS"
	}
	return words("HOPS %s", w.with.FromVersion)
}

// oldName is the same for the middle of a sentence about it.
func (w *work) oldName() prose {
	if w.with.FromVersion == "" {
		return "your HOPS"
	}
	return "your " + w.oldHOPS()
}

// tryAgain ends a screen after which the command can simply be run again.
func (w *work) tryAgain(p *page, format string, a ...any) {
	p.tryAgain(words(format, a...), w.again())
	w.whyHost(p)
}

func (p *page) tryAgain(first prose, l line) {
	p.gap()
	p.put("", first)
	p.run(l.String())
}

// ---- it works ----

// worked is for a new HOPS that works. failed is why the tidying up isn't finished, nil when it is.
func (w *work) worked(failed error) string {
	var p page
	switch {
	case w.p.Action == Repair:
		p.say("%s works again, with all your data.", w.newName())
	case w.p.Action == FreshInstall:
		p.say("%s is installed and running.", w.newName())
	default:
		p.say("%s is installed and running, with all your data.", w.newName())
	}
	p.gap()
	w.howToOpen(&p)
	w.aboutPort(&p)
	if w.p.Action == FreshInstall {
		p.gap()
		p.say("To sign in the first time, click the gear at the top right and type the password admin. HOPS then asks you to choose a password of your own.")
	}
	// On Linux, a firewall that let the old HOPS through does the same for the new one, by its port. The others may go by the program.
	if (w.p.Action == FreshInstall || w.p.Action == UseDataInPlace || w.l.On != Linux) && !w.onlyHere() {
		p.gap()
		first, lines, then := w.system().firewall(w.l, w.portNow())
		p.put("", first)
		p.runLines(lines...)
		if then != "" {
			p.put("", then)
		}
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
	port, _ := lastPort(w.data) // it answered there a moment ago; the usual one is the best guess otherwise
	return port
}

// onlyHere: HOPS is told to answer only this computer itself, by its --host, or else by Listen on in its settings, which it notes in the
// data folder when it starts.
func (w *work) onlyHere() bool {
	if w.p.Host == "" {
		_, listen, _ := safemode.LastAddr(w.data)
		return listen == settings.ListenLocal
	}
	host := withoutBrackets(w.p.Host)
	a, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && a.IsLoopback()
}

// howToOpen is where HOPS is opened.
func (w *work) howToOpen(p *page) {
	host := withoutBrackets(w.p.Host)
	a, err := netip.ParseAddr(host)
	at := func(host string) string {
		u := url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(w.portNow()))}
		return u.String()
	}
	switch {
	case w.onlyHere() && host == "":
		p.say("To open it, type this in a web browser on this computer. Other computers can only open it through a reverse proxy on this computer, because %s is set to \"This computer only\":", listenSetting)
		p.run(at("127.0.0.1"))
		return
	case w.onlyHere():
		p.say("To open it, type this in a web browser on this computer. It doesn't answer other computers, because it is started with --host %s:", w.p.Host)
		p.run(at(host))
		return
	case host != "" && (err != nil || !a.IsUnspecified()):
	case w.with.Address != "":
		host = w.with.Address
	default:
		p.say("To open it, type this in a web browser, with this computer's address in place of %s:", prose(anAddress))
		p.run("http://" + anAddress + ":" + strconv.Itoa(w.portNow()))
		see, which := w.system().addresses()
		p.say("To see that address, type this here. It is %s:", which)
		p.runLines(see)
		return
	}
	p.say("To open it, type this in a web browser:")
	p.run(at(host))
}

// aboutPort says that HOPS isn't at the port it is set to.
func (w *work) aboutPort(p *page) {
	if len(w.with.Ports) == 0 || w.with.Ports[0] <= 0 || w.with.Ports[0] == w.portNow() {
		return
	}
	p.gap()
	p.say("HOPS came up on port %d, and not on port %d, which it is set to. That happens when another program has that port. To see which one, type:", w.portNow(), w.with.Ports[0])
	p.runLines(w.system().holder(w.with.Ports[0]))
	p.say("To have HOPS on port %d again, stop that program, and then type:", w.with.Ports[0])
	p.runLines(w.system().service(restartNow, w.l.itsService()))
}

// aboutGoingBack says what is kept of the old HOPS. How to have it back is in the guide.
func (w *work) aboutGoingBack(p *page) {
	switch w.p.Action {
	case Move:
		p.gap()
		where := words("It is still in %s, and its data in %s.", filepath.Dir(w.old.Program), w.old.DataDir)
		switch w.old.Program {
		case "":
			where = words("Its data is still in %s.", w.old.DataDir)
		case w.l.Program():
			where = words("Its program is kept in %s, and its data is still in %s.", w.l.Kept(), w.old.DataDir)
		}
		off := prose("is off now, and doesn't start by itself any more")
		if w.old.Kind == hopsfind.ByHand {
			off = "is off now"
		}
		p.say("%s %s. %s%s The guide says how to go back to it, under Going back:", capital(w.oldName()), off, w.wasStarted(), where)
		p.run(guideGoingBack)
		old := w.deletable()
		p.say("What you change in HOPS from now on isn't in the old one.%s", old)
		if old != "" {
			w.deletableService(p)
		}
		if w.old.Kind == hopsfind.ByHand && w.old.File == "" { // with one, it was a service of an account's own, which is turned off
			p.gap()
			p.say("You don't have to start HOPS yourself any more: it starts with this computer. If something starts the old one for you, such as %s, take that out. Otherwise 2 of them will run.", w.system().starts())
		}
	case UpgradeInPlace:
		p.gap()
		is, in, next := prose("is kept"), w.l.Kept(), "replaces both"
		back, at := prose("The guide says how to go back to it, under Going back:"), guideGoingBack
		if w.old.Program != w.l.Program() { // the guide has no steps for this
			is, in, next = "is still", filepath.Dir(w.old.Program), "replaces the copy, and leaves the old program where it is"
			back, at = "To go back to it, ask for help here, and say where both of them are:", questions
		}
		p.say("%s %s in %s, and a copy of your data from just before this in %s. %s", capital(w.oldName()), is, in, Previous(w.data), back)
		p.run(at)
		p.say("What you change in HOPS from now on isn't in that copy. You don't have to delete the old program or that copy: the next upgrade %s.", prose(next))
	case UseDataInPlace:
		p.gap()
		p.say("A copy of your data from just before this is in %s. Once you have seen that everything is there in HOPS, you can delete that copy.", Previous(w.data))
	}
}

// wasStarted is how the old HOPS was started, "" when only its data is known. The guide's steps for going back have these words.
func (w *work) wasStarted() prose {
	switch {
	case w.old.Program == "", w.old.Kind == hopsfind.ByHand && w.old.PID == 0: // its service was turned off before
		return ""
	case w.old.Kind == hopsfind.ByHand:
		return "You started it yourself. "
	}
	return words("It was started by the service %s. ", w.l.On.bareName(w.old.Service))
}

// deletable is what is left of an old HOPS that was moved, "" when its data folder may hold other things too.
func (w *work) deletable() prose {
	program, data, file := words("the file %s", w.old.Program), words("the folder %s", w.old.DataDir), w.oldServiceFile()
	what := []prose{program, data}
	switch {
	case !w.p.OnlyHOPS:
		return ""
	case w.old.Program != "" && w.old.Program != w.l.Program():
	case file == "":
		what = []prose{words("%s", w.old.DataDir)}
	default:
		what = []prose{data}
	}
	if file != "" {
		what = slices.Insert(what, len(what)-1, words("the file %s", file))
	}
	return words(" Once you are sure that you won't go back, you can delete %s.", list(what))
}

// oldServiceFile is the file of the old service, which is off and stays where it was. "" when there is none any more, or when the new service
// took its place. Windows has none: see deletableService.
func (w *work) oldServiceFile() string {
	file := w.old.File // only a Mac's is known
	if w.l.On == Linux && w.old.Kind == hopsfind.SystemService {
		file = inFolderOf(w.l.Unit(), w.old.Service)
	}
	if file == "" || file == w.l.Unit() || !isThere(file) {
		return ""
	}
	return file
}

func capital(p prose) prose { return prose(strings.ToUpper(string(p[:1]))) + p[1:] }

// aboutKept says where what made way is, for those who wonder where it went.
func (w *work) aboutKept(p *page) {
	place := w.l.Kept()
	if there, err := exists(w.keeping()); there || err != nil {
		place = w.keeping() // not tidied yet
	} else if w.p.Action == Repair {
		if to := filepath.Join(place, "set-aside-"+w.stamp()); isThere(to) {
			place = to
		}
	}
	say := func(format string, a ...any) {
		p.gap()
		p.say(format, a...)
	}
	if w.aside != "" && isThere(w.aside) {
		say("The other HOPS data that was in %s is now in %s. If you don't need it, you can delete it.", w.data, w.aside)
	}
	if program := filepath.Join(place, filepath.Base(w.l.Program())); w.programWas && w.old.Program != w.l.Program() && isThere(program) {
		say("The program that was in %s before is now %s. If you don't need it, you can delete it.", w.l.Program(), program)
	}
	if unit := filepath.Join(place, w.l.unitName()); w.unitWas == unitWasMoved && w.old.Service != w.l.Service() && isThere(unit) {
		if sys, ok := w.sys.(interface{ onlyItsFile() bool }); ok && sys.onlyItsFile() { // see aboutKeptUnit
			say("%s was left from a HOPS that was here before. It is now %s. If you don't need it, you can delete it.", w.l.Unit(), unit)
		} else {
			say("The service %s that was on this computer before, and was off, is now in %s.", w.l.ServiceShown(), unit)
		}
	}
	var old []prose // where a line of the "in the way" screens put it: see aside
	for _, file := range []string{w.l.Unit(), w.l.UnitDropIns()} {
		if file != "" && isThere(file+".old") {
			old = append(old, words("%s", file+".old"))
		}
	}
	switch {
	case len(old) == 0:
	case w.l.On == Windows: // the service itself was deleted
		say("The file of the service that was taken away by hand is now %s. Nothing uses it now. If you don't need it, you can delete it.", list(old))
	default:
		say("The service that was moved out of the way by hand is still in %s. Nothing uses it now. If you don't need it, you can delete it.", list(old))
	}
	if earlier := w.l.KeptSetAside(w.stamp()); isThere(earlier) {
		say("What was kept from an earlier upgrade is now in %s. If you don't need it, you can delete it.", earlier)
	}
}

func isThere(path string) bool {
	there, err := exists(path)
	return there && err == nil
}

// tidyLater says that HOPS works, and that the copies kept for going back still have other names than the guide says.
func (w *work) tidyLater(p *page, failed error) {
	p.gap()
	p.say("HOPS works, and there is nothing you have to do. But what is kept of before couldn't all be given its own name.")
	p.under("%s", reason(failed))
	for _, one := range []struct {
		what prose
		at   string
	}{{"The copy of your data from just before this is in %s", w.copied()}, {"The program and the service from before are in %s", w.keeping()}} {
		if isThere(one.at) {
			p.under(string(one.what), one.at)
		}
	}
	p.say("The next upgrade sets them aside, and says where.")
}

// notes are the lines that steps left for the end.
func (w *work) notes(p *page) {
	for _, n := range w.said {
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
		no.changeHost(&p, w.again())
		return p.done()
	}
	w.diskFull(&p, err)
	w.tryAgain(&p, "Once that is put right, type this to try again:")
	return p.done()
}

// happened is what went wrong, without what to do about it when somethingStartsIt has the steps.
func happened(err error) prose {
	still := (*StillRunning)(nil)
	if errors.As(err, &still) && still.Starting {
		return reason(errors.New(still.starting()))
	}
	if still != nil && still.Again {
		if still.Ended {
			return reason(errors.New(still.again() + ". It has ended since"))
		}
		return reason(errors.New(still.again()))
	}
	return reason(err)
}

// somethingStartsIt has the steps when something started the old HOPS again, a line in cron say, or when Windows couldn't stop it.
func (w *work) somethingStartsIt(p *page, err error) bool {
	still := (*StillRunning)(nil)
	if !errors.As(err, &still) || !still.Again && !still.Starting {
		return false
	}
	that := still.HOPS
	if still.Ended && that.StartedBy == "" {
		that.PID = 0 // there is nothing left to stop
	}
	stop := turnOff(w.l.On, &that, "that HOPS")
	if still.Starting {
		stop = []step{{prose("End the HOPS that is still starting, and keep it from starting again:"), winWords{}.endStarting(that.PID)}}
	}
	p.gap()
	p.say("To install HOPS %s after all:", w.with.Version)
	p.steps(append(stop, step{prose("Run this command again:"), typed(w.again().String())})...)
	w.whyHost(p)
	return true
}

// failed is for an install that is undone. why is what went wrong.
func (w *work) failed(why error, u *undone) string {
	var p page
	bad := (*NotReady)(nil)
	switch {
	case errors.Is(why, context.Canceled):
		p.say("Stopped, as you asked. HOPS %s isn't installed.", w.with.Version)
	case errors.As(why, &bad):
		if w.p.Action == Repair && w.with.FromVersion == w.with.Version { // what is back is that same version
			p.say("HOPS %s was put in place again, but it didn't work.", w.with.Version)
		} else {
			p.say("HOPS %s was put in place, but it didn't work, so it was taken out again.", w.with.Version)
		}
		p.under("%s", reason(why))
	default:
		p.say("HOPS %s wasn't installed.", w.with.Version)
		p.under("%s", happened(why))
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
	if not := (*notTrusted)(nil); errors.As(why, &not) {
		not.steps(&p, w.again().String())
		w.whyHost(&p)
	} else if !w.somethingStartsIt(&p, why) {
		w.tryAgain(&p, "To try again, type:")
	}
	return p.done()
}

// howItIsNow says what became of the HOPS that was there: whether it runs, and what to type when it doesn't.
func (w *work) howItIsNow(p *page, u *undone) {
	old, service := capital(w.oldName()), w.l.On.bareService(&w.old)
	log := w.system().serviceLog(w.l, service.name, false)
	switch {
	case w.p.Action == FreshInstall:
		wrote := words("its log, %s", w.l.LogFile())
		var its []prose
		if isThere(w.l.FailedLog()) {
			its = append(its, words("%s", w.l.FailedLog()))
		}
		if log := w.l.ServiceLog(); w.changed && log != "" && isThere(log) { // changed: the new HOPS was started, so it wrote in it
			its = append(its, words("%s", log))
		}
		if len(its) > 0 {
			wrote = words("its log, %s, and what HOPS wrote, in %s", w.l.LogFile(), list(its))
		}
		p.say("Everything that this command had put on this computer is gone again, except %s.", wrote)
	case !w.hadOld():
		p.say("Your data in %s is as it was, and everything else is too.", w.data)
	case w.busy != nil:
		p.say("%s is as it was, with all your data. It is running now, so you can open it.", old)
	case !w.wasRunning && w.old.Kind == hopsfind.SystemService:
		p.say("%s is as it was, with all your data. It wasn't running before, so it isn't running now. To start it, type:", old)
		w.lineToStart(p, service)
	case !w.wasRunning:
		p.say("%s is as it was, with all your data. It wasn't running before, so it isn't running now.", old)
	case u.byHand:
		p.say("%s is as it was, with all your data, but it isn't running. It was started by hand, so only you can start it again. %s", old, w.typeAs())
		p.run(w.startLine())
	case u.silent == nil:
		p.say("%s is back as it was, with all your data, and it is running.", old)
	case u.starting:
		p.say("%s is as it was, with all your data. It wasn't stopped, but it isn't answering yet. To see why, type:", old)
		p.runLines(log)
	case w.with.FromVersion == "":
		p.say("%s is back as it was, with all your data, but it isn't answering, just as before this command. To see why, type:", old)
		p.runLines(log)
	default:
		p.say("%s is back as it was, with all your data, but it isn't answering yet.", old)
		p.under("%s", reason(u.silent))
		p.say("Wait a few minutes, and then open it as you always do. If it doesn't open, type this to see why:")
		p.runLines(log)
	}
}

// lineToStart is the line that starts the old HOPS's service, and what it leaves off.
func (w *work) lineToStart(p *page, service aService) {
	p.runLines(w.system().service(startNow, service))
	if service.leftOff() {
		p.put("", notAtStart)
		p.runLines(w.system().service(bootOn, service))
	}
}

// typeAs is who has to type the line that starts a HOPS by hand.
func (w *work) typeAs() prose {
	user := w.old.User
	if user == rootAccount && !w.sys.Sudo() { // whoever reads this is root already
		user = ""
	}
	return w.system().toStart(user)
}

// startLine is what the old HOPS was started with by hand.
func (w *work) startLine() string { return w.system().startLine(&w.old) }

// leftBehind names what couldn't be cleaned up, which harms nothing.
func (w *work) leftBehind(p *page, u *undone) {
	for _, one := range []struct {
		err   error
		after prose
		line  typed
	}{
		{u.failed[stepAccount], words("If you don't want %s, which this command made, type:", w.system().accountMade(w.l)), w.system().accountGone(w.l)},
		{u.failed[stepCopy], "You can delete that copy.", ""},
		{u.failed[stepFolder], "", ""},
		{u.folders, "", ""},
	} {
		if one.err == nil || errors.Is(one.err, errWaits) {
			continue
		}
		p.gap()
		p.say("1 thing couldn't be cleaned up, which does no harm. %s %s", reason(one.err), one.after)
		if one.line != "" {
			p.runLines(one.line)
		}
	}
	w.notes(p)
}

// questions is where people ask for help.
const questions = "https://github.com/weaversgrainthorpe/HOPS/issues"

// itsLog is where to read what a HOPS wrote that didn't work.
func (w *work) itsLog(p *page) {
	more := w.system().systemLog()
	if !isThere(w.l.FailedLog()) {
		if more != "" {
			p.gap()
			p.put("", more)
		}
		return
	}
	p.gap()
	p.say("What HOPS %s wrote while it started is kept, and may say why it didn't work. To read it, type:", w.with.Version)
	p.runLines(w.system().read(w.l.FailedLog()))
	if more != "" {
		p.put("", more)
	}
	p.say("If you can't tell from that what to do, ask at %s and add what it wrote.", prose(questions))
}

func (w *work) diskFull(p *page, err error) {
	if !errors.Is(err, syscall.ENOSPC) {
		return
	}
	p.gap()
	p.say("Make room on the disk first. To see how full each disk is, type:")
	p.runLines(w.system().room())
}

// ---- it didn't work, and not everything is back ----

// notUndone is the one really bad case: the old HOPS couldn't be put back. It says how each part of it is now, and how to
// put it right by hand. why is what went wrong before.
func (w *work) notUndone(why error, u *undone) string {
	var p page
	switch {
	case !w.hadOld():
		p.say("HOPS %s isn't installed, and what it put on this computer couldn't all be taken away again.", w.with.Version)
	case u.failed[stepStart] != nil:
		p.say("HOPS %s doesn't work, and it couldn't be turned off. So %s couldn't be put back yet.", w.with.Version, w.oldName())
	case u.silent != nil:
		p.say("HOPS %s didn't get in place. %s isn't answering, and not everything is as it was before.", w.with.Version, capital(w.oldName()))
	case w.busy != nil, w.wasRunning && u.failed[stepStop] == nil && w.old.Kind == hopsfind.SystemService: // whether it was ever stopped or not
		p.say("HOPS %s didn't get in place. %s is running, but not everything is as it was before.", w.with.Version, capital(w.oldName()))
	case w.wasRunning:
		p.say("Your dashboards can't be opened now. HOPS %s didn't get in place, and %s couldn't be put back.", w.with.Version, w.oldName())
	default:
		p.say("HOPS %s didn't get in place, and %s couldn't be put back.", w.with.Version, w.oldName())
	}
	p.under("What went wrong first: %s", happened(why))
	var said []prose
	if errors.Is(why, winGoesAway) { // the undo stumbles over the same service
		said = append(said, reason(why))
	}
	for _, s := range slices.Backward(jobs()) {
		if err := u.failed[s.name]; err != nil && !errors.Is(err, errWaits) && !slices.Contains(said, reason(err)) {
			said = append(said, reason(err))
			p.under("What couldn't be put back: %s", reason(err))
		}
	}
	p.gap()
	p.say("%s", w.whereTheDataIs())
	w.notes(&p)
	w.diskFull(&p, errors.Join(append(slices.Collect(maps.Values(u.failed)), why)...))
	p.gap()
	p.say("Put right what is said above first, if you can. Then this puts it back by hand. Type the lines one by one:")
	p.steps(w.byHandSteps(u)...)
	if left := w.leftFolders(); len(left) > 0 {
		p.gap()
		p.say("These folders are left over. Once the service of HOPS is gone, you can delete them:")
		for _, dir := range left {
			p.under("%s", dir)
		}
	}
	if w.p.Action == FreshInstall {
		return p.done()
	}
	p.gap()
	p.say("Until HOPS opens with everything in it, don't delete anything in %s, or any folder beside %s whose name starts with %s",
		w.l.ProgramDir(), w.data, filepath.Base(w.data)+".")
	return p.done()
}

// beforeIn is the folder that has the data as it was before, whole.
func (w *work) beforeIn() string {
	from := w.aside
	switch {
	case w.p.Action == Move:
		return w.old.DataDir
	case w.keepsCopy():
		if !w.changed {
			return w.data
		}
		from = w.copied()
	}
	if !w.dataBack && from != "" && isThere(from) {
		return from
	}
	return w.data
}

func (w *work) whereTheDataIs() prose {
	if w.p.Action == FreshInstall && !w.dataWas {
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
	sys := w.system()
	unit := w.l.Unit()

	if (u.failed[stepStart] != nil || u.failed[stepBootOn] != nil) && isThere(unit) {
		all = append(all, step{words("Turn HOPS %s off:", w.with.Version), sys.service(bootOffNow, w.l.itsService())})
	}

	if u.failed[stepData] != nil {
		all = append(all, w.dataByHand()...)
	} else if w.dataWas || w.hadOld() {
		all = append(all, step{words("Your data needs nothing: it is as it was, in %s.", w.beforeIn())})
	}

	switch kept := w.keptProgram(); {
	case u.failed[stepProgram] != nil && isThere(kept):
		all = append(all, step{words("%s isn't in place. Put it back:", program(w)), sys.programBack(kept, w.l.Program())})
	case u.failed[stepProgram] != nil && !w.programWas && isThere(w.l.Program()):
		all = append(all, step{words("Take the program of HOPS %s away:", w.with.Version), sys.removeProgram(w.l.Program())})
	case w.hadOld() && w.old.Program == w.l.Program():
		all = append(all, step{words("The program needs nothing: it is the one from before, %s.", w.l.Program())})
	}

	lines := func(first prose, lines []typed) step {
		s := step{first}
		for _, l := range lines {
			s = append(s, l)
		}
		return s
	}
	after := prose(":")
	if first := closeFirst(sys, ":"); first != "" {
		after = "." + first
	}
	var back []typed
	if u.failed[stepUnit] != nil {
		back = sys.serviceBack(w)
	}
	switch {
	case len(back) > 0:
		all = append(all, lines(words("The service %s from before isn't in place.%s Put it back:", w.l.ServiceShown(), closeFirst(sys, ".")), back))
	case w.unitWas == unitWasNone && isThere(unit) && u.failed[stepUnit] != nil:
		all = append(all, lines(words("Take the service of HOPS %s away%s", w.with.Version, after), sys.serviceGone(w.l)))
	case w.old.Service != "":
		all = append(all, step{words("The service %s needs nothing: its file is as it was.", w.l.On.bareName(w.old.Service))})
	}
	if w.made.Account && u.failed[stepAccount] != nil {
		all = append(all, step{words("Take %s away, which this command made:", w.system().accountMade(w.l)), sys.accountGone(w.l)})
	}
	return append(all, w.startByHand(u)...)
}

// program is what the kept program is.
func program(w *work) prose {
	if w.old.Program == w.l.Program() {
		return words("The program of %s", w.oldName())
	}
	return words("The program that was in %s", w.l.Program())
}

// dataByHand puts the data back that made way, or was changed.
func (w *work) dataByHand() []step {
	data, from := w.data, w.aside
	if w.keepsCopy() && w.changed {
		from = w.copied()
	}
	away := SetAside(data, hopstime.FileStamp(w.sys.Now()))
	place, was, it := prose("Your data"), prose("your data as it was before"), prose("yours")
	if w.p.Action == Move { // the old HOPS has its data still
		place, was, it = "The other HOPS data that was there", "the other HOPS data that was there before", "that data"
	}
	var s step
	switch {
	case w.dataBack || w.p.Action == Repair || w.keepsCopy() && !w.changed || from != "" && !isThere(from):
		if w.owners == nil {
			return nil
		}
		s = step{words("Your data is in its place, in %s, but HOPS may not be able to use it. Give it back to the account it belongs to:", data)}
	case from == "":
		if !isThere(data) {
			return nil
		}
		return []step{{words("Move what HOPS %s made in %s out of the way, to %s. If nobody has used it, you can delete that later:", w.with.Version, data, away),
			w.system().move(data, away)}}
	case !isThere(data):
		s = step{words("%s isn't in its place. Put it back:", place), w.system().move(from, data)}
	default:
		s = step{words("What is in %s now isn't %s. This moves it to %s, with what was changed since then, and copies %s back. It is 1 line:", data, was, away, it),
			w.system().swap(data, away, from)}
	}
	if w.owners != nil {
		for _, l := range w.system().giveBack(data, w.owners) {
			s = append(s, l)
		}
	}
	return []step{s}
}

func (w *work) startByHand(u *undone) []step {
	old, service := w.old, func(do serviceVerb) typed { return w.system().service(do, w.l.On.bareService(&w.old)) }
	if !w.hadOld() {
		return nil
	}
	if old.Kind == hopsfind.ByHand {
		if !w.wasRunning || w.busy != nil {
			return nil
		}
		return []step{{"Start HOPS again. " + w.typeAs(), typed(w.startLine())}}
	}
	switch {
	case w.wasEnabled && w.wasRunning && u.failed[stepStop] == nil:
		if u.failed[stepBootOff] == nil {
			return nil
		}
		return []step{{words("%s doesn't start by itself when this computer starts. Have it do that again:", capital(w.oldName())), service(bootOn)}}
	case w.wasRunning && u.failed[stepStop] == nil:
		return nil
	case w.wasEnabled && w.wasRunning:
		return []step{{words("%s is off. Start it, now and whenever this computer starts:", capital(w.oldName())), service(bootOnNow)}}
	case w.wasRunning:
		start := step{words("%s is off. Start it:", capital(w.oldName())), service(startNow)}
		if w.l.On.bareService(&w.old).leftOff() {
			start = append(start, notAtStart, service(bootOn))
		}
		return []step{start}
	case w.wasEnabled:
		return []step{{words("%s wasn't running before. Have it start whenever this computer starts, as it did:", capital(w.oldName())), service(bootOn)}}
	}
	return []step{{words("%s wasn't running before, and didn't start with this computer. So there is nothing to start.", capital(w.oldName()))}}
}

// ---- a data folder that a copy was never finished in ----

const (
	wasCutOff = "An earlier run of this command was cut off while it was putting data in %s. So what is in that folder isn't complete"
	complete  = "What was in %s is complete again: an earlier run of this command had been cut off while it was putting data in it. Nothing is lost."
)

// notSettled: HOPS couldn't be stopped for it, so nothing was done.
func (w *work) notSettled(err error) string {
	var p page
	p.say(wasCutOff+", and this command couldn't begin to put that right. Nothing was changed.", w.p.Settle)
	p.under("%s", happened(err))
	if !w.somethingStartsIt(&p, err) {
		w.tryAgain(&p, "Once that is put right, type this to try again:")
	}
	return p.done()
}

// stillIncomplete: HOPS is off, and stays off. boot is why its start with the computer couldn't be turned off.
func (w *work) stillIncomplete(err, boot error) string {
	var p page
	p.say(wasCutOff+", and that couldn't be put right. Nothing was deleted.", w.p.Settle)
	p.under("%s", reason(err))
	w.diskFull(&p, err)
	w.tryAgain(&p, "Once that is put right, type this to try again:")
	if !w.hadOld() {
		return p.done()
	}
	p.gap()
	on := startNow
	switch {
	case boot != nil:
		p.say("HOPS is off now, as it mustn't start with data that isn't complete. But it still starts with this computer, because that couldn't be turned off. Don't restart this computer yet.")
		p.under("%s", reason(boot))
	case w.old.Enabled:
		p.say("HOPS is off now, and doesn't start with this computer any more, as it mustn't start with data that isn't complete. Don't start it yet.")
		on = bootOnNow
	default:
		p.say("HOPS is off now, as it mustn't start with data that isn't complete. Don't start it yet.")
	}
	if w.old.Kind == hopsfind.SystemService {
		p.say("Once the data is complete, this turns it on again:")
		p.runLines(w.system().service(on, w.l.On.bareService(&w.old)))
	}
	return p.done()
}

func (w *work) settled() string {
	var p page
	p.say(complete, w.p.Settle)
	return p.done()
}

// settledButOff: the data is complete, and HOPS, which ran before, isn't on again. err is nil for one that only the admin can start.
func (w *work) settledButOff(err error) string {
	var p page
	p.say(complete, w.p.Settle)
	p.gap()
	if err == nil {
		p.say("HOPS was stopped for that. It was started by hand, so only you can start it again. %s", w.typeAs())
		p.run(w.startLine())
	} else {
		p.say("But HOPS was stopped for that, and couldn't be started again.")
		p.under("%s", reason(err))
		p.say("To start it, type:")
		w.lineToStart(&p, w.l.On.bareService(&w.old))
	}
	w.tryAgain(&p, "Once HOPS opens, type this to install HOPS %s:", w.with.Version)
	return p.done()
}
