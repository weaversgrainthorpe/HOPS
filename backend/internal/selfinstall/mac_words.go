package selfinstall

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// macWords are those of a Mac with launchd. A service is one of its jobs.
type macWords struct{ unixWords }

func (macWords) folder() string  { return "/Users/sam/hops/data" }
func (macWords) manager() string { return "this Mac" }

// The port can still be kept for the account of the HOPS that was taken out.
func (macWords) toStart(user string) prose {
	const typeThis = "type this. If it says that the port or the address is already in use, wait a minute and type it again:"
	if user == "" {
		return "To start it, " + typeThis
	}
	return words("To start it, sign in as %s and "+typeThis, user)
}

func (macWords) starts() prose {
	return "a login item (System Settings › General › Login Items) or a job of launchd"
}
func (macWords) starters() string {
	return "a login item in System Settings › General › Login Items, a script or a job of launchd"
}

// service: bootstrap has launchd read the file of a service, and starts it; bootout stops it, and forgets it until then or the next
// start of the Mac. disable and enable say whether it may start at all.
func (macWords) service(do serviceVerb, s aService) typed {
	launchctl := func(words ...string) typed { return sudo(append([]string{"launchctl"}, words...)...) }
	it := "system/" + s.name
	if s.own { // of whoever types it. It runs in gui/, which is only there while that account is signed in at the Mac's screen, or in user/, or not at all
		at := func(in string) typed { return typed(` "` + in + `/$(id -u)/"` + hopsfind.ShellQuote(s.name)) }
		has, stop := func(in string) typed { return "launchctl print" + at(in) + " >/dev/null 2>&1; then " }, func(in string) typed { return "launchctl bootout" + at(in) }
		return "launchctl disable" + at("user") + " && if " + has("gui") + stop("gui") + "; elif " + has("user") + stop("user") + "; fi"
	}
	if do == restartNow && s.still { // launchd may not have read its file
		do = startNow
	}
	switch do {
	case stopNow:
		return launchctl("bootout", it)
	case restartNow:
		return launchctl("kickstart", "-k", it)
	case bootOn:
		return launchctl("enable", it)
	case bootOffNow:
		return launchctl("disable", it) + " && " + launchctl("bootout", it)
	}
	line := launchctl("kickstart", it) // which starts it if launchd has read its file already
	if s.file != "" {                  // and then bootstrap says "5: Input/output error", as it does when something is wrong, so it is only for one that launchd hasn't got
		line = "{ " + launchctl("print", it) + " >/dev/null 2>&1 || " + launchctl("bootstrap", "system", s.file) + "; } && " + line
	}
	if do == bootOnNow || s.off { // or bootstrap is refused
		line = launchctl("enable", it) + " && " + line
	}
	if off := launchctl("disable", it); do == startNow && s.off { // also when it didn't start, and the line fails all the same
		line += " && " + off + " || { " + off + "; false; }"
	}
	return line
}

func (macWords) serviceLog(l Layout, service string, follow bool) typed {
	switch {
	case service != l.Service(): // where that one writes isn't known, but launchd says it, and how the service ended
		return sudo("launchctl", "print", "system/"+service)
	case follow:
		return sudo("tail", "-n", "50", "-f", l.ServiceLog())
	}
	return sudo("tail", "-n", "50", l.ServiceLog())
}

func (macWords) addresses() (typed, prose) {
	return `ifconfig | grep "inet " | grep -v 127.0.0.1`, "after the word inet, in the first line shown"
}
func (macWords) holder(port int) typed {
	return typed(fmt.Sprintf("sudo lsof -nP -iTCP:%d -sTCP:LISTEN", port))
}

// firewall: --add puts HOPS in the firewall's list, and --unblockapp is what lets it in. On a real Mac whose firewall was on when it
// started, HOPS was let in only after the next start of the Mac; restarting HOPS didn't do it. The list is no check: it says
// "Allow incoming connections" while HOPS is kept out.
func (macWords) firewall(l Layout, _ int) (prose, []typed, prose) {
	const tool = "/usr/libexec/ApplicationFirewall/socketfilterfw"
	return "If it opens on this Mac but not on another computer, the firewall of this Mac may be keeping the others out. To let HOPS through, " +
			"type these 2 lines in Terminal, one after the other:",
		[]typed{sudo(tool, "--add", l.Program()), sudo(tool, "--unblockapp", l.Program())},
		"Then try again on the other computer. If it still doesn't open there, restart this Mac (click the Apple menu, then Restart) and try once more."
}

func (macWords) oldService(p *page, l Layout, in *hopsfind.Install, lost []lostLine, _ bool) {
	p.staysOff(l, in, lost)
}

// putAway: launchd only reads files whose name ends in .plist.
func (macWords) putAway(l Layout, in *hopsfind.Install, _ string) []typed {
	file := in.File
	if file == "" {
		file = inFolderOf(l.Unit(), in.Service+".plist")
	}
	return []typed{aside(file)}
}

// freeName has the file moved too: whether something else's service is off can't be read in it, so left there it is in the way again.
func (w macWords) freeName(l Layout) (prose, []typed, prose) {
	return "turn it off and move its file. Type these lines, one at a time:", []typed{w.service(bootOffNow, l.itsService()), aside(l.Unit())}, "Then type this:"
}

func (macWords) serviceBack(w *work) []typed {
	if !isThere(w.keptUnit()) {
		return nil
	}
	return []typed{sudo("mv", w.keptUnit(), w.l.Unit())}
}
func (macWords) serviceGone(l Layout) []typed { return []typed{sudo("rm", "-f", l.Unit())} }
func (macWords) accountGone(l Layout) typed {
	return sudo("dscl", ".", "-delete", "/Users/"+l.Account()) + "; " + sudo("dseditgroup", "-o", "delete", l.Account())
}

// findData leaves out /System/Volumes, where the Mac has the same folders a second time.
func (macWords) findData(kept string) typed {
	return typed(`sudo find / -path /System/Volumes -prune -o -name hops.db -not -path "*/backups/*" -not -path "` + kept +
		`/*" -exec stat -f "%Sm  %N" -t "%Y-%m-%d %H:%M" {} + 2>/dev/null | sed 's|/hops.db$||' | sort -r`)
}

// move asks first whether to is there: a Mac's mv would put the folder inside it.
func (macWords) move(from, to string) typed {
	to = hopsfind.ShellQuote(to)
	return typed("if [ -e " + to + ` ]; then echo "Not moved: there is already something at "` + to + "; else sudo mv " + hopsfind.ShellQuote(from) + " " + to + "; fi")
}
func (macWords) swap(data, away, from string) typed {
	return sudo("mkdir", "-m", "700", away) + " && " + typed("sudo find "+hopsfind.ShellQuote(data+"/")+" -mindepth 1 -maxdepth 1 -exec mv {} "+
		hopsfind.ShellQuote(away+"/")+` \;`) + " && " + sudo("cp", "-a", from+"/.", data+"/")
}

// aboutRoom: what a Mac shows as its disk is 2, and everything but macOS itself is on the second.
func (macWords) aboutRoom(p *page, disk string) {
	if disk == "/" {
		disk = "/System/Volumes/Data"
	}
	p.say("To see what takes up the most room on that disk, type:")
	p.run("sudo du -xh -d 3 " + hopsfind.ShellQuote(disk) + " | sort -h | tail -n 20")
}
func (macWords) refused() prose {
	return "That is most likely the Mac itself, which keeps programs out of the folders Desktop, Documents and Downloads, and of other disks. Open System Settings, " +
		"click Privacy & Security, then Full Disk Access, and turn on Terminal. Then close Terminal and open it again. If you are connected with SSH, open System Settings, " +
		"click General, then Sharing, then the i beside Remote Login, and turn on Allow full disk access for remote users. Then connect again. If it is a folder of " +
		"another computer, let this Mac read it there."
}
func (macWords) disks() (prose, typed) {
	return "That is most often a disk that isn't connected, or has a fault. To see which disks this Mac has now, type:", "diskutil list"
}
