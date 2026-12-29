package selfinstall

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// linuxWords are those of Linux with systemd. The screens that only Linux can have are here too, at the end.
type linuxWords struct{ unixWords }

func (linuxWords) folder() string  { return "/srv/hops/data" }
func (linuxWords) manager() string { return "systemd" }

func (linuxWords) service(do serviceVerb, s aService) typed {
	verb := map[serviceVerb][]string{startNow: {"start"}, stopNow: {"stop"}, restartNow: {"restart"}, bootOn: {"enable"}, bootOnNow: {"enable", "--now"},
		bootOffNow: {"disable", "--now"}}[do]
	if s.own {
		return typed("systemctl --user " + strings.Join(verb, " ") + " " + hopsfind.ShellQuote(s.name))
	}
	return sudo(append(append([]string{"systemctl"}, verb...), s.name)...)
}

func (linuxWords) serviceLog(_ Layout, service string, follow bool) typed {
	if follow {
		return sudo("journalctl", "-u", service, "-f")
	}
	return sudo("journalctl", "-u", service, "-n", "50")
}

// turnUnitsOff is how to turn units off that start a service: a timer, say.
func turnUnitsOff(units []string) string {
	return "type: " + string(sudo(append([]string{"systemctl", "disable", "--now"}, units...)...))
}

func (linuxWords) addresses() (typed, prose) { return "hostname -I", "the first one shown" }
func (linuxWords) holder(port int) typed {
	return typed(fmt.Sprintf("sudo ss -ltnp 'sport = :%d'", port))
}
func (linuxWords) firewall(_ Layout, port int) (prose, []typed, prose) {
	return words("If it opens on this computer but not on another one, the firewall of this computer may be keeping the others out: "+
		"let port %d through it. The guide has the line to type, under Linux's firewall:", port), []typed{guideLinuxFirewall}, ""
}

func (linuxWords) oldService(p *page, l Layout, in *hopsfind.Install, lines []lostLine, known bool) {
	name := Linux.bareName(in.Service)
	if !l.isService(in) {
		p.WriteString("\n")
		p.say("The new service is called %s. The old one, %s, is turned off.", l.ServiceShown(), name)
	}
	p.lostOptions(lines)
	lines = slices.DeleteFunc(slices.Clone(lines), func(l lostLine) bool { return l.section == "" })
	if len(lines) > 0 {
		p.WriteString("\n")
		p.say("The service %s has lines of its own that aren't carried over. HOPS itself doesn't need them:", name)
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
	if !known {
		p.WriteString("\n")
		p.say("Couldn't read the file of the service %s. If you added lines of your own to it, they aren't carried over. HOPS works "+
			"without them. To see what is in it, type:", name)
		p.run("systemctl cat " + hopsfind.ShellQuote(in.Service))
	}
}

const readUnitsAgain typed = "sudo systemctl daemon-reload"

// putAway moves the service's file and the folders of its changes, going by the names in what "systemctl cat" says.
func (linuxWords) putAway(l Layout, in *hopsfind.Install, unit string) []typed {
	files := []string{inFolderOf(l.Unit(), in.Service)}
	var changes []string
	for line := range strings.Lines(unit) {
		name, ok := strings.CutPrefix(strings.TrimSpace(line), "# /")
		switch name = "/" + name; {
		case ok && strings.HasSuffix(name, ".service"):
			files[0] = name
		case ok && strings.HasSuffix(filepath.Dir(name), ".service.d") && !slices.Contains(changes, filepath.Dir(name)):
			changes = append(changes, filepath.Dir(name))
		}
	}
	var lines []typed
	for _, file := range append(files, changes...) {
		lines = append(lines, aside(file))
	}
	return append(lines, readUnitsAgain)
}

func (w linuxWords) freeName(l Layout) (prose, []typed, prose) {
	return "turn it off:", []typed{w.service(bootOffNow, aService{name: l.Service()})}, words("Then type this. The file of that service is kept, in %s:", l.Kept())
}

// serviceBack has the changes made to the service first: without them it would start another way.
func (linuxWords) serviceBack(w *work) []typed {
	var lines []typed
	for _, part := range []string{".d", ""} {
		kept, unit := w.keptUnit()+part, w.l.Unit()+part
		if !isThere(kept) {
			continue
		}
		back := sudo("mv", "-T", kept, unit)
		if isThere(unit) && part != "" { // on 1 line: typed twice, it stops at the first word
			back = sudo("test", "-e", kept) + " && " + sudo("mv", "-T", unit, unit+".unneeded-"+w.stamp()) + " && " + back
		}
		lines = append(lines, back)
	}
	if len(lines) == 0 {
		return nil
	}
	return append(lines, readUnitsAgain)
}

func (linuxWords) serviceGone(l Layout) []typed {
	return []typed{sudo("rm", "-f", l.Unit()), readUnitsAgain}
}
func (linuxWords) accountGone(l Layout) typed { return sudo("userdel", l.Account()) }

func (linuxWords) findData(kept string) typed {
	return typed(`sudo find / -name hops.db -not -path "*/backups/*" -not -path "` + kept + `/*" -printf "%TY-%Tm-%Td %TH:%TM  %h\n" 2>/dev/null | sort -r`)
}
func (linuxWords) move(from, to string) typed { return sudo("mv", "-T", from, to) }

// swap does for a folder that a disk is mounted on too, and for a link: hence the slash after it. Typed twice, it does no harm.
func (linuxWords) swap(data, away, from string) typed {
	return sudo("mkdir", "-m", "700", away) + " && " + typed("sudo find "+hopsfind.ShellQuote(data+"/")+" -mindepth 1 -maxdepth 1 -not -name lost+found -exec mv -t "+
		hopsfind.ShellQuote(away)+" {} +") + " && " + sudo("cp", "-a", from+"/.", data+"/")
}

func (linuxWords) aboutRoom(p *page, disk string) {
	p.say("To see what takes up the most room on that disk, type:")
	p.run("sudo du -xh --max-depth=3 " + hopsfind.ShellQuote(disk) + " | sort -h | tail -n 20")
}
func (linuxWords) refused() prose {
	return "This command may read everything on this computer's own disks, so that is most likely a folder of another computer, which keeps it " +
		"out. On that other computer, let root read the folder. For an NFS share, that is the option no_root_squash in its file /etc/exports."
}
func (linuxWords) disks() (prose, typed) {
	return "That is most often a disk that isn't connected, or has a fault. To see what Linux says about its disks, type:", "sudo dmesg | tail -n 30"
}

// ---- what only Linux has ----

func isCron(service string) bool {
	return slices.Contains([]string{"cron.service", "crond.service", "cronie.service"}, service)
}

// cronOff are the steps that turn off a HOPS that cron starts. stop is the first word of what stops it.
func cronOff(in *hopsfind.Install, stop prose) []step {
	edit := typed("sudo crontab -e")
	if in.User != "" {
		edit = sudo("crontab", "-u", in.User, "-e")
	}
	return []step{
		{words("Keep cron from starting it again. This opens the list of what cron starts for %s. Take out the line that "+
			"starts HOPS, and save it.", accountOf(in)), edit,
			prose("If it isn't in there, look in the file /etc/crontab and the folder /etc/cron.d.")},
		{stop + ":", Linux.words().kill(in.PID)},
	}
}

// hostHasNoEffect refuses a --host that a change made with "systemctl edit" would win over.
type hostHasNoEffect struct{ host, file string }

func (h *hostHasNoEffect) Error() string {
	return "the service hops has a change of its own that says how HOPS is started, in " + named(h.file) + ", so --host " + hopsfind.ShellQuote(h.host) + " would have no effect"
}

// changeHost has the steps for that. l is the line that was typed.
func (h *hostHasNoEffect) changeHost(p *page, l line) {
	l.host = ""
	p.gap()
	p.say("To have HOPS answer only on %s:", h.host)
	p.steps(
		step{prose("Open that change:"), typed("sudo systemctl edit hops")},
		step{words("In the last line that starts with ExecStart=, put --host %s at the end, or in place of the --host that is there. Save it.", hopsfind.ShellQuote(h.host))},
		step{prose("Run this command again, without --host:"), typed(l.String())},
	)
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
		sudo("mv", "-i", at.File, file), readUnitsAgain}
	if at.Boot {
		move = append(move, typed("sudo systemctl reenable "+serviceName))
	}
	p.say("The service itself stays as it is when you move its file:")
	p.steps(move, step{prose("Run this command again:"), typed(d.again().String())})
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
				"The guide has the steps for Docker: " + guideDocker)},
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
		step{prose("Then type this in there:"), typed(inThere.piped("bash"))},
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
