package selfinstall

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// winWords are those of Windows. Every line is for Windows PowerShell 5.1, opened as administrator. It has no && between commands:
// where the next one mustn't be done after a failure, there is -ErrorAction Stop, which ends the whole line.
type winWords struct{}

const (
	openPowerShell = `open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes, or enter an administrator's name and password if it asks)`
	closeItsWindow = "close the window it runs in, or click in that window and press Ctrl+C. If it has no window, type:"
)

// winPlain is a word that PowerShell takes as it is.
var winPlain = regexp.MustCompile(`^[A-Za-z0-9_./:\\+%-]+$`)

// psText is s as a text of PowerShell's, always in quotes. It takes the curved quotes for a ' too, so each is doubled.
func psText(s string) string {
	s = hopsfind.Shown(s)
	return "'" + regexp.MustCompile(`['\x{2018}-\x{201B}]`).ReplaceAllString(s, "$0$0") + "'"
}

// psWord is s as a word in a line, in quotes where that needs it. PowerShell cuts a word like -a.b or -a:b in 2.
func psWord(s string) string {
	if winPlain.MatchString(s) && (!strings.HasPrefix(s, "-") || !strings.ContainsAny(s, ".:")) {
		return s
	}
	return psText(s)
}

func ps(format string, a ...any) typed { return typed(fmt.Sprintf(format, a...)) }

// psTexts is a list of texts.
func psTexts(all []string) string {
	quoted := make([]string, len(all))
	for i, one := range all {
		quoted[i] = psText(one)
	}
	return strings.Join(quoted, ",")
}

// winSplit is the folder of a path, and the name in it.
func winSplit(path string) (folder, name string) {
	at := strings.LastIndexAny(path, `\/`)
	if at < 0 {
		return "", path
	}
	if folder = path[:at]; strings.HasSuffix(folder, ":") {
		folder += `\` // C: alone is whichever folder of it was open last
	}
	return folder, path[at+1:]
}

// command has a longer form when an option follows: iex takes none.
func (winWords) command(l line) string {
	fetch := "irm " + psWord(l.address("install.ps1"))
	if options := l.options(psWord, "'"); options != "" {
		return "& ([scriptblock]::Create((" + fetch + ")))" + options
	}
	return fetch + " | iex"
}
func (winWords) program(path string, args ...string) string {
	line := "& " + psText(path)
	for _, a := range args {
		line += " " + psWord(a)
	}
	return line
}
func (winWords) asAdministrator() prose {
	return capital(openPowerShell) + " and paste the command again. It is:"
}
func (winWords) window() prose   { return openPowerShell }
func (winWords) another() string { return openPowerShell }
func (winWords) folder() string  { return `C:\hops\data` }

func (winWords) service(do serviceVerb, s aService) typed {
	name := psWord(s.name)
	first := ""
	if s.disabled {
		first = fmt.Sprintf("Set-Service %s -StartupType Automatic; ", name)
	}
	switch do {
	case startNow:
		return ps("%sStart-Service %s", first, name)
	case stopNow:
		return ps("Stop-Service %s", name)
	case restartNow:
		return ps("%sRestart-Service %s", first, name)
	case bootOn:
		return ps("Set-Service %s -StartupType Automatic", name)
	case bootOnNow:
		return ps("Set-Service %s -StartupType Automatic; Start-Service %[1]s", name)
	}
	return ps("Set-Service %s -StartupType Disabled; Stop-Service %[1]s", name)
}

// kill has -Force: Windows asks first about a program of another account, and the next line that is pasted would be the answer.
func (winWords) kill(pid int) typed { return ps("Stop-Process -Id %d -Force", pid) }

// endStarting ends HOPS's own service while it is starting: first it is turned off, as Windows starts it again when it ends. pid is 0 when it has no number.
func (w winWords) endStarting(pid int) typed {
	off := ps("Set-Service %s -StartupType Disabled", psWord(Layout{On: Windows}.Service()))
	if pid == 0 {
		return off
	}
	return off + "; " + w.kill(pid)
}
func (w winWords) stopByHand(stop prose, pid int) step {
	return step{stop + ". " + capital(closeItsWindow), w.kill(pid)}
}
func (w winWords) howToStop(pid int) string {
	return closeItsWindow + " " + string(w.kill(pid))
}
func (winWords) stillThere(in *hopsfind.Install) string {
	if in.Kind == hopsfind.ByHand {
		return ". If the window it runs in is still open, close it. It may also be finishing a backup: wait a few minutes. If it has no window, type " + string(winWords{}.kill(in.PID)) +
			" in PowerShell, opened as administrator. Then run this command again"
	}
	return unixWords{}.stillThere(in)
}

// stopping: only a service can be asked to stop from here. A HOPS in a window is closed by whoever has the window.
func (w winWords) stopping(old prose, in *hopsfind.Install) prose {
	if in.Kind != hopsfind.ByHand {
		return unixWords{}.stopping(old, in)
	}
	return words("Now close the window that %s runs in, or click in that window and press Ctrl+C. If it has no window, open another PowerShell as administrator and type %s there. This goes on as soon as HOPS "+
		"has stopped, and waits up to %d minutes for that. If HOPS still runs then, nothing is changed and this command ends.", old, string(w.kill(in.PID)), int(winAsk.Minutes()))
}
func (winWords) willStop(in *hopsfind.Install, back int) prose {
	if in.Kind != hopsfind.ByHand {
		return unixWords{}.willStop(in, back)
	}
	return words("Ask you to close the window that HOPS runs in. Your dashboards can't be opened until step %d is done.", back)
}

// taskScheduler is what starts a HOPS that Windows says was started by its service Schedule. That service has many other tasks, and
// can't be turned off.
const (
	taskScheduler = "Task Scheduler"
	findItsTask   = "Click Start, type Task Scheduler and press Enter. Click Task Scheduler Library on the left. Find the task that starts HOPS: what a task starts is on its Actions tab. " +
		"Right-click that task and click Disable"
	taskOffWords = "keep Task Scheduler from starting it again first. " + findItsTask + ". Then close HOPS's window, or, if it has none, type: "
)

func isTask(service string) bool { return strings.EqualFold(service, "Schedule") }

// taskOff are the steps that turn off a HOPS that a task starts. stop is the first word of what stops it.
func taskOff(in *hopsfind.Install, stop prose) []step {
	return []step{{prose("Keep Task Scheduler from starting it again. " + findItsTask + ".")}, winWords{}.stopByHand(stop, in.PID)}
}

func (winWords) systemLog() prose { return reason(errors.New(viewer)) }
func (winWords) starts() prose {
	return "a task in Task Scheduler or a shortcut in the Startup folder"
}
func (winWords) starters() string {
	return "a task in Task Scheduler, a script or another service"
}
func (winWords) manager() string { return "Windows" }

func (winWords) serviceLog(l Layout, service string, follow bool) typed {
	switch {
	case service != l.Service(): // the guide's was made with NSSM, which writes what becomes of it in the log of Windows
		return "Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='nssm'} -MaxEvents 20 | Format-List TimeCreated, Message"
	case follow:
		return ps("Get-Content -LiteralPath %s -Encoding UTF8 -Tail 50 -Wait", psText(l.ServiceLog()))
	}
	return ps("Get-Content -LiteralPath %s -Encoding UTF8 -Tail 50", psText(l.ServiceLog()))
}
func (winWords) addresses() (typed, prose) {
	return "(Get-NetIPConfiguration | Where-Object IPv4DefaultGateway).IPv4Address.IPAddress", "the first one shown"
}
func (winWords) holder(port int) typed {
	return ps("Get-Process -Id (Get-NetTCPConnection -LocalPort %d -State Listen).OwningProcess", port)
}
func (winWords) firewall(l Layout, _ int) (prose, []typed, prose) {
	return words("If it opens on this computer but not on another one, see that Windows has your network as a private one, as it lets nobody else in on a public one: open "+
		"Settings, click Network & internet, click the network that you use, and choose Private. If you have a firewall besides that of Windows, as in "+
		"Bitdefender, let %s through it too.", l.Program()), nil, ""
}

func (winWords) oldService(p *page, l Layout, in *hopsfind.Install, lost []lostLine, _ bool) {
	p.staysOff(l, in, lost)
}

// putAway: Windows has no file of a service, only the service. sc alone is another command in PowerShell.
func (winWords) putAway(_ Layout, in *hopsfind.Install, _ string) []typed {
	return []typed{ps("sc.exe delete %s", psWord(in.Service))}
}
func (w winWords) freeName(l Layout) (prose, []typed, prose) {
	return "turn it off, take it away and move its file." + closeFirst(w, ".") + " Type these lines, one at a time:", []typed{w.service(bootOffNow, l.itsService()), ps("sc.exe delete %s", psWord(l.Service())),
		ps("Move-Item -LiteralPath %s -Destination %s", psText(l.Unit()), psText(l.Unit()+".old"))}, "Then type this:"
}

// closeFirst is what has to be done before a line with sc.exe delete, "" where a service has no such windows. Until then the service stays in
// Windows's list, and no new one can have its name. end is what the sentence ends with.
func closeFirst(sys systemWords, end prose) prose {
	if _, ok := sys.(winWords); !ok {
		return ""
	}
	return " First close the Services window, Task Manager and Event Viewer: Windows keeps a service for as long as a window shows it" + end
}

// deletableService is what deletable can't have in its sentence: Windows's old service, which is no file, and what ran HOPS as one.
func (w *work) deletableService(p *page) {
	sys, ok := w.system().(winWords)
	if !ok || w.old.Kind != hopsfind.SystemService || strings.EqualFold(w.old.Service, w.l.Service()) {
		return
	}
	p.gap()
	p.say("Once you are sure of that, you can also delete its service, %s.%s In PowerShell, opened as administrator, type:", w.old.Service, closeFirst(sys, "."))
	p.runLines(sys.putAway(w.l, &w.old, "")...)
	if by := w.old.RunBy; by != "" && isThere(by) {
		p.say("If no other service uses %s, which ran that one, you can delete that file after that.", by)
	}
}

// leftFolders are the folders of a new HOPS whose service couldn't be taken away. On Linux and the Mac nothing holds a service.
func (w *work) leftFolders() []string {
	if _, ok := w.system().(winWords); !ok || w.p.Action != FreshInstall {
		return nil
	}
	var left []string
	for _, dir := range append([]string{w.l.ProgramDir()}, Incoming(w.data), Incoming(w.data)+".new") {
		if (dir != w.l.ProgramDir() || slices.Contains(w.folders, dir)) && isThere(dir) {
			left = append(left, dir)
		}
	}
	return left
}

// serviceBack makes the service anew, whatever is left of it, as service.txt says. startByHand has it start.
func (winWords) serviceBack(w *work) []typed {
	if !isThere(w.keptUnit()) {
		return nil
	}
	lines := []typed{ps("Move-Item -LiteralPath %s -Destination %s -Force", psText(w.keptUnit()), psText(w.l.Unit()))}
	text, _, err := readUnit(w.keptUnit())
	if err != nil {
		return lines
	}
	u, err := readWinUnit(text)
	if err != nil { // it isn't HOPS's, so no service was made from it
		return lines
	}
	name := psWord(u.Name)
	return append(lines,
		ps("if (Get-Service %s -ErrorAction SilentlyContinue) { sc.exe delete %[1]s }", name),
		ps("New-Service -Name %s -DisplayName %s -StartupType Manual -BinaryPathName %s", name, psText(u.Shown), psText(u.Line)),
		ps("sc.exe config %s obj= %s", name, psText(u.Account)),
		ps("sc.exe failure %s reset= %d actions= restart/%d; sc.exe failureflag %[1]s 1", name, int(forgetFailures.Seconds()), againAfter.Milliseconds()))
}
func (winWords) serviceGone(l Layout) []typed {
	return []typed{ps("sc.exe delete %s", psWord(l.Service())), ps("Remove-Item -LiteralPath %s -Force", psText(l.Unit()))}
}

// The service's account is Windows's own, and goes with the service. What Sys.Account makes here is the firewall's rule.
func (winWords) accountMade(l Layout) prose {
	return words("the rule %s of the firewall of Windows", l.ServiceShown())
}
func (winWords) accountGone(l Layout) typed {
	return ps("Remove-NetFirewallRule -DisplayName %s", psText(l.ServiceShown()))
}

func (winWords) findData(kept string) typed {
	return ps(`Get-PSDrive -PSProvider FileSystem | ForEach-Object { Get-ChildItem -LiteralPath $_.Root -Filter hops.db -File -Recurse -Force -ErrorAction SilentlyContinue } | `+
		`Where-Object { $_.FullName -notlike '*\backups\*' -and $_.FullName -notlike %s } | Sort-Object LastWriteTime -Descending | `+
		`ForEach-Object { $_.LastWriteTime.ToString('yyyy-MM-dd HH:mm') + '  ' + $_.DirectoryName }`, psText(kept+`\*`))
}

// move isn't Move-Item, which would put the folder inside one that is there.
func (winWords) move(from, to string) typed {
	return ps("[IO.Directory]::Move(%s, %s)", psText(from), psText(to))
}

// closeFolder leaves a folder to the administrators and Windows itself (by their numbers, as their names are in Windows's language). In
// C:\ProgramData every account can otherwise read what is made.
func closeFolder(folder string) typed {
	return ps("icacls %s /inheritance:r /grant '*%s:(OI)(CI)F' /grant '*%s:(OI)(CI)F'", psText(folder), "S-1-5-32-544", "S-1-5-18")
}

// copyOf's robocopy has no /COPYALL: what it copies then takes the rights of the closed folder, and doesn't bring those that it had. Without
// /R and /W it would wait 30 seconds for a file that is in use, 1 million times.
func (winWords) copyOf(from, to string) typed {
	return ps("if (New-Item -ItemType Directory -Path %s) { %s; robocopy %s %[1]s /E /R:2 /W:2 }", psText(to), closeFolder(to), psText(from))
}

// remove isn't Remove-Item, which can go through a link to a folder.
func (winWords) remove(path string) typed {
	return ps("(Get-Item -LiteralPath %s -Force).Delete()", psText(path))
}
func (winWords) removeProgram(path string) typed {
	return ps("Remove-Item -LiteralPath %s -Force", psText(path))
}
func (winWords) programBack(kept, program string) typed {
	return ps("Move-Item -LiteralPath %s -Destination %s -Force", psText(kept), psText(program))
}

func (w winWords) intoNew(folder string, files []string) typed {
	return ps("if (New-Item -ItemType Directory -Path %s) { %s; %s }", psText(folder), closeFolder(folder), w.into(folder, files))
}
func (winWords) into(folder string, files []string) typed {
	return ps("Move-Item -LiteralPath %s -Destination %s", psTexts(files), psText(folder))
}
func (w winWords) inPlaceOf(link, target string) typed {
	_, name := winSplit(link)
	return ps("if (Test-Path -LiteralPath %s) { %s } else { Copy-Item -LiteralPath %s -Destination %[1]s -Recurse -Force -ErrorAction Stop; %[4]s; Rename-Item -LiteralPath %[1]s -NewName %[5]s }",
		psText(link+".copy"), psText(notCopied+link+".copy"), psText(target), w.remove(link), psText(name))
}
func (winWords) removeCopy(link string) typed {
	return ps("Remove-Item -LiteralPath %s -Recurse -Force", psText(link+".copy"))
}
func (winWords) swap(data, away, from string) typed {
	return ps("New-Item -ItemType Directory -Path %s -ErrorAction Stop; %s; Get-ChildItem -LiteralPath %s -Force | Move-Item -Destination %[1]s -ErrorAction Stop; robocopy %[4]s %[3]s /E /R:2 /W:2",
		psText(away), closeFolder(away), psText(data), psText(from))
}

// giveBack puts the rights back that were read. Without those it is closed to all but HOPS: those of the folder it is in would let every
// account read it.
func (winWords) giveBack(data string, o *Owners) []typed {
	saved := o.Saved
	if saved == "" {
		saved = sharedWith(serviceSID(Layout{On: Windows}.Service())).top
	}
	return []typed{ps("$rights = Get-Acl -LiteralPath %s; $rights.SetSecurityDescriptorSddlForm(%s, 'Access'); Set-Acl -LiteralPath %[1]s -AclObject $rights", psText(data), psText(saved))}
}
func (winWords) list(file string) typed { return ps("Get-Item -LiteralPath %s -Force", psText(file)) }
func (winWords) read(file string) typed {
	return ps("Get-Content -LiteralPath %s -Encoding UTF8", psText(file))
}
func (winWords) follow(file string) typed {
	return ps("Get-Content -LiteralPath %s -Encoding UTF8 -Tail 50 -Wait", psText(file))
}

func (winWords) aboutRoom(p *page, _ string) {
	p.say("To see what takes up the most room, open Settings, click System, and then Storage.")
}
func (winWords) room() typed { return "Get-Volume" }
func (winWords) refused() prose {
	return "That is most likely a folder that is closed to administrators, or one of another computer. On this computer: right-click the folder in File Explorer, click " +
		"Properties, then Security, then Edit, and give Administrators Full control. On another computer: let this one read the folder there."
}
func (winWords) disks() (prose, typed) {
	return "That is most often a disk that isn't connected, or has a fault. To see which disks Windows has now, and whether they are healthy, type:", "Get-Volume"
}

func (winWords) toStart(user string) prose {
	const window = "open PowerShell (click Start, type powershell and press Enter) and type:"
	if user == "" {
		return "To start it, " + window
	}
	return words("To start it, sign in as %s, "+window, user)
}

// startLine: Windows doesn't say in which folder a program was started. HOPS's data was found from its own folder, so that is the one.
func (w winWords) startLine(old *hopsfind.Install) string {
	folder := old.Dir
	if folder == "" {
		folder, _ = winSplit(old.Program)
	}
	return string(ps("cd %s; %s", psText(folder), w.program(old.Program, old.Args...)))
}

func (winWords) begins(log string, _ prose) prose {
	return words("The work begins. Keep this window open until the end. If it is closed, or this computer goes off or restarts before the end, HOPS may be left "+
		"stopped: type the same command again then, and it carries on from what it finds. If you start HOPS yourself, start it first, so that it is found. To stop it and have everything put back, press Ctrl+C. "+
		"All that is shown here is also written in %s", log)
}
func (winWords) still() prose { return "This command is still running in another window." }
