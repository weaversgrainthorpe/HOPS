package selfinstall

import (
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// systemWords is what the screens have the admin type or look for, where Linux, a Mac and Windows differ. All else on a screen is
// the same everywhere. Each system has a file with its words, built on every system, so that any computer can test them.
//
// What is given is the text itself: it is quoted here. A typed is 1 whole line to type.
type systemWords interface {
	// command is the line that runs this command again, with its options.
	command(l line) string
	// program is the line that runs a program that is on this computer, as the administrator.
	program(path string, args ...string) string
	// asAdministrator is what to do for the rights of an administrator, right above the line to type.
	asAdministrator() prose
	// window is where to type a line when nobody sits at one: "open a terminal on this computer,".
	window() prose
	// another is where to type a line while this window is busy.
	another() string
	// folder is a data folder as an example.
	folder() string

	// service is the line that starts or stops a service, or has it start with the computer or not.
	service(do serviceVerb, s aService) typed
	// kill ends a program that isn't a service.
	kill(pid int) typed
	// stopByHand is a step that ends a HOPS that somebody started: "Stop your old HOPS. Press Ctrl+C in ...".
	stopByHand(stop prose, pid int) step
	// howToStop is the same in a sentence, after "To stop it, ".
	howToStop(pid int) string
	// stillThere is what to do about a HOPS that was asked to stop and still runs, after its name.
	stillThere(in *hopsfind.Install) string
	// stopping says that the old HOPS is stopped now, or what the admin has to do for that. old is what it is called.
	stopping(old prose, in *hopsfind.Install) prose
	// willStop is that step in the list of what will be done. HOPS is off until the step with the number back.
	willStop(in *hopsfind.Install, back int) prose
	// starts is an example of what starts a HOPS that isn't a service, and starters are all of them, for a sentence in ( ).
	starts() prose
	starters() string
	// manager is what has the services: "systemd".
	manager() string
	// serviceLog shows what a service wrote last, or, with follow, what it writes from now on.
	serviceLog(l Layout, service string, follow bool) typed
	// systemLog says where the system itself wrote why a service didn't start, "" where serviceLog has that too.
	systemLog() prose
	// addresses shows the addresses of this computer, and which of what it shows is the one to use.
	addresses() (typed, prose)
	// holder shows which program has a port.
	holder(port int) typed
	// firewall is what to do when HOPS opens on this computer only: text, and where it takes lines to type, those (or the address of
	// the guide's part that has them) and what comes after.
	firewall(l Layout, port int) (first prose, lines []typed, then prose)

	// oldService is what becomes of a service in that isn't the new HOPS's, and of what it is started with.
	oldService(p *page, l Layout, in *hopsfind.Install, lost []lostLine, known bool)
	// putAway are the lines that take the service of a HOPS, which is off, out of the way. unit is what is known of its file.
	putAway(l Layout, in *hopsfind.Install, unit string) []typed
	// freeName is how to have the name of HOPS's own service back from something else.
	freeName(l Layout) (first prose, lines []typed, then prose)
	// serviceBack are the lines that put the service from before back from the folder that it is kept in, none if it isn't there.
	serviceBack(w *work) []typed
	// serviceGone are the lines that take HOPS's own service away.
	serviceGone(l Layout) []typed
	// accountMade is what Sys.Account made, in the middle of a sentence, and accountGone is the line that takes that away.
	accountMade(l Layout) prose
	accountGone(l Layout) typed

	// findData lists every data folder on this computer, except the copy in kept, each with when it last changed before it, the
	// newest first.
	findData(kept string) typed
	// move is for a folder. It fails when to is there already: it never ends up inside it.
	move(from, to string) typed
	// copyOf copies a folder to one that isn't there, with the rights on it. It fails when to is there already.
	copyOf(from, to string) typed
	// remove deletes a file or a link, and never what a link points to.
	remove(path string) typed
	// removeProgram and programBack are for the program, which may be gone, or be there.
	removeProgram(path string) typed
	programBack(kept, program string) typed
	// intoNew moves files, some of which may not be there, to a new folder that only the administrator can open.
	intoNew(folder string, files []string) typed
	// into moves them to a folder that is there.
	into(folder string, files []string) typed
	// inPlaceOf puts a copy of what a link points to in the place of the link. It says so and does nothing when a copy that wasn't finished is
	// still beside the link, which removeCopy deletes.
	inPlaceOf(link, target string) typed
	removeCopy(link string) typed
	// swap moves all that is in the folder data to the new folder away, and copies what is in from to data.
	swap(data, away, from string) typed
	// giveBack are the lines that give a data folder back to those it belonged to.
	giveBack(data string, o *Owners) []typed
	// list shows that a file is there, read what is in it, and follow what is added to it.
	list(file string) typed
	read(file string) typed
	follow(file string) typed

	// aboutRoom says how to see what takes up the most room on a disk, and room is the line that shows how full each is.
	aboutRoom(p *page, disk string)
	room() typed
	// refused is what to do about a folder that this command isn't let into.
	refused() prose
	// disks is how to see what is wrong with a disk.
	disks() (prose, typed)

	// toStart is who types the line that starts a HOPS by hand, and where; user is "" when that isn't known. startLine is that line.
	toStart(user string) prose
	startLine(old *hopsfind.Install) string
	// begins says, when the work begins, what ends it and what doesn't; ifOff is what to do after the computer went off, which only Windows has words of its own for. still says that an earlier run hasn't ended.
	begins(log string, ifOff prose) prose
	still() prose
}

// notCopied is what the line of inPlaceOf shows when it does nothing, before the path that is in the way.
const notCopied = "Not copied: there is already something at "

// rootAccount is root's name on Linux and a Mac.
const rootAccount = "root"

// words are the system's own.
func (s System) words() systemWords {
	switch s {
	case Mac:
		return macWords{}
	case Windows:
		return winWords{}
	}
	return linuxWords{}
}

// serviceVerb is what a line does to a service. boot is its start with the computer.
type serviceVerb int

const (
	startNow serviceVerb = iota
	stopNow
	restartNow
	bootOn
	bootOnNow  // and start it
	bootOffNow // and stop it
)

// aService is a service in a line to type. file is what a Mac needs to start it, "" when that isn't known; own is the service of an
// account (Install.Kind is UserService), not of the computer; off is one that doesn't start with the computer, which a Mac only starts when
// that is turned on for a moment; disabled is one that Windows starts only once that is changed; still is one that isn't running now.
type aService struct {
	name, file string
	own, off   bool
	disabled   bool
	still      bool
}

// itsService is the service of the installed HOPS.
func (l Layout) itsService() aService {
	return aService{name: l.On.bareName(l.Service()), file: l.Unit()}
}

// serviceIn is the service that a HOPS was found as.
func serviceIn(in *hopsfind.Install) aService {
	return aService{name: in.Service, file: in.File, own: in.Kind == hopsfind.UserService, off: !in.Enabled, disabled: in.TurnedOff, still: in.PID == 0}
}

// bareService is the same with its name as short as it can be typed.
func (s System) bareService(in *hopsfind.Install) aService {
	it := serviceIn(in)
	it.name = s.bareName(it.name)
	return it
}

// leftOff: the line for startNow starts it, and leaves it off for the next start of the computer. Windows's line for one that is disabled turns
// that on too.
func (s aService) leftOff() bool { return s.off && !s.disabled }

// bareName is a service's name as it is typed.
func (s System) bareName(service string) string {
	if s != Linux {
		return service
	}
	return strings.TrimSuffix(service, ".service")
}

// address is where the script is that the line of l fetches, not quoted.
func (l line) address(script string) string {
	switch {
	case l.url != "":
		return strings.TrimRight(l.url, "/") + "/" + script
	case l.version != "":
		return releases + "download/v" + strings.TrimPrefix(l.version, "v") + "/" + script
	}
	return releases + "latest/download/" + script
}

// options are each quoted where it needs it, with an empty space before each. mark is the quote for what has to be filled in: a
// folder can have a space in its name.
func (l line) options(quote func(string) string, mark string) string {
	all := ""
	add := func(name, value, toFillIn string) {
		switch value {
		case "":
			return
		case aFolder:
			value = mark + value + mark
		case toFillIn:
		default:
			value = quote(value)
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
	return all
}

// ---- for `hops install` and `hops reset-password` in the hops program ----

// OpenWindow is how to open a window to type a line in, as the start of a sentence: on Windows, PowerShell as administrator.
func (s System) OpenWindow() string { return string(capital(s.words().window())) }

// Typed is the line that runs a program that is on this computer, with the rights of an administrator.
func (s System) Typed(program string, args ...string) string {
	return s.words().program(program, args...)
}

// Word is one word of such a line, such as a folder, in quotes where it needs them.
func (s System) Word(word string) string {
	if s == Windows {
		return psWord(word)
	}
	return hopsfind.ShellQuote(word)
}

// Computer is "this Linux computer".
func (s System) Computer() string {
	return Layout{On: s}.each("this Linux computer", "this Mac", "this Windows computer")
}

// Script is the script that downloads this program and starts it.
func (s System) Script() string { return Layout{On: s}.each("install.sh", "install.sh", "install.ps1") }

// WholePath says where a whole path begins.
func (s System) WholePath() string {
	return Layout{On: s}.each("from the first / on", "from the first / on", `from the letter of the disk on, such as C:\hops\data`)
}
