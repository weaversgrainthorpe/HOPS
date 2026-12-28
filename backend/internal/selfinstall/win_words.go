package selfinstall

import (
	"fmt"
	"regexp"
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
	switch do {
	case startNow:
		return ps("Start-Service %s", name)
	case stopNow:
		return ps("Stop-Service %s", name)
	case restartNow:
		return ps("Restart-Service %s", name)
	case bootOn:
		return ps("Set-Service %s -StartupType Automatic", name)
	case bootOnNow:
		return ps("Set-Service %s -StartupType Automatic; Start-Service %[1]s", name)
	}
	return ps("Set-Service %s -StartupType Disabled; Stop-Service %[1]s", name)
}
func (winWords) kill(pid int) typed { return ps("Stop-Process -Id %d", pid) }
func (w winWords) stopByHand(stop prose, pid int) step {
	return step{stop + ". " + capital(closeItsWindow), w.kill(pid)}
}
func (w winWords) howToStop(pid int) string {
	return closeItsWindow + " " + string(w.kill(pid))
}
func (winWords) stillThere(in *hopsfind.Install) string {
	if in.Kind == hopsfind.ByHand {
		return ". If the window it runs in is still open, close it. It may also be finishing a backup: wait a few minutes. Then run this command again"
	}
	return unixWords{}.stillThere(in)
}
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
func (winWords) firewall(l Layout, _ int) prose {
	return words("If it opens on this computer but not on another one, see that Windows has your network as a private one, as it lets nobody else in on a public one: open "+
		"Settings, click Network & internet, click the network that you use, and choose Private. If you have a firewall besides that of Windows, as in "+
		"Bitdefender, let %s through it too.", l.Program())
}

func (winWords) oldService(p *page, l Layout, in *hopsfind.Install, lost []lostLine, _ bool) {
	p.staysOff(l, in, lost)
}

// putAway: Windows has no file of a service, only the service. sc alone is another command in PowerShell.
func (winWords) putAway(_ Layout, in *hopsfind.Install, _ string) []typed {
	return []typed{ps("sc.exe delete %s", psWord(in.Service))}
}
func (w winWords) freeName(l Layout) (prose, []typed, prose) {
	return "turn it off and move its file. Type these lines, one at a time:", []typed{w.service(bootOffNow, l.itsService()),
		ps("Move-Item -LiteralPath %s -Destination %s", psText(l.Unit()), psText(l.Unit()+".old"))}, "Then type this:"
}
func (winWords) serviceBack(w *work) []typed {
	if !isThere(w.keptUnit()) {
		return nil
	}
	return []typed{ps("Move-Item -LiteralPath %s -Destination %s -Force", psText(w.keptUnit()), psText(w.l.Unit()))}
}
func (winWords) serviceGone(l Layout) []typed {
	return []typed{ps("sc.exe delete %s", psWord(l.Service())), ps("Remove-Item -LiteralPath %s -Force", psText(l.Unit()))}
}

// accountGone: the service's account is Windows's own, and goes with the service.
func (winWords) accountGone(Layout) typed { return "" }

func (winWords) findData(kept string) typed {
	return ps(`Get-PSDrive -PSProvider FileSystem | ForEach-Object { Get-ChildItem -LiteralPath $_.Root -Filter hops.db -File -Recurse -Force -ErrorAction SilentlyContinue } | `+
		`Where-Object { $_.FullName -notlike '*\backups\*' -and $_.FullName -notlike %s } | Sort-Object LastWriteTime -Descending | `+
		`ForEach-Object { $_.LastWriteTime.ToString('yyyy-MM-dd HH:mm') + '  ' + $_.DirectoryName }`, psText(kept+`\*`))
}

// move isn't Move-Item, which would put the folder inside one that is there.
func (winWords) move(from, to string) typed {
	return ps("[IO.Directory]::Move(%s, %s)", psText(from), psText(to))
}
func (winWords) copyOf(from, to string) typed {
	return ps("robocopy %s %s /E /COPYALL", psText(from), psText(to))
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

// intoNew leaves the folder to the administrators and Windows itself (by their numbers, as their names are in Windows's language).
func (w winWords) intoNew(folder string, files []string) typed {
	return ps("if (New-Item -ItemType Directory -Path %s) { icacls %[1]s /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; %s }",
		psText(folder), w.into(folder, files))
}
func (winWords) into(folder string, files []string) typed {
	return ps("Move-Item -LiteralPath %s -Destination %s", psTexts(files), psText(folder))
}
func (w winWords) inPlaceOf(link, target string) typed {
	_, name := winSplit(link)
	return ps("Copy-Item -LiteralPath %s -Destination %s -Recurse -Force -ErrorAction Stop; %s; Rename-Item -LiteralPath %[2]s -NewName %[4]s",
		psText(target), psText(link+".copy"), w.remove(link), psText(name))
}
func (winWords) swap(data, away, from string) typed {
	return ps("New-Item -ItemType Directory -Path %s -ErrorAction Stop; Get-ChildItem -LiteralPath %s -Force | Move-Item -Destination %[1]s -ErrorAction Stop; robocopy %[3]s %[2]s /E /COPYALL",
		psText(away), psText(data), psText(from))
}

// giveBack puts the rights back that were read, or else has the folder take those of the one it is in.
func (winWords) giveBack(data string, o *Owners) []typed {
	if o.Saved == "" {
		return []typed{ps("icacls %s /reset /T /C /Q", psText(data))}
	}
	return []typed{ps("$rights = Get-Acl -LiteralPath %s; $rights.SetSecurityDescriptorSddlForm(%s, 'Access'); Set-Acl -LiteralPath %[1]s -AclObject $rights", psText(data), psText(o.Saved))}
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

func (winWords) begins(log string) prose {
	return words("The work begins. Keep this window open until the end. If it is closed, or this computer goes off or restarts before the end, HOPS may be left "+
		"stopped: type the same command again then, and it carries on from what it finds. To stop it and have everything put back, press Ctrl+C. "+
		"All that is shown here is also written in %s", log)
}
func (winWords) still() prose { return "This command is still running in another window." }
