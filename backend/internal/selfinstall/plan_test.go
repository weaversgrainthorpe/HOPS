//go:build !windows

package selfinstall

import (
	"cmp"
	"errors"
	"flag"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

var update = flag.Bool("update", false, "write the screens in testdata/screens as they are now, to be read")

const (
	mb      = 1 << 20
	theLine = "curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash"
)

var lastChanged = time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC)

func size(n int64) Tree {
	return Tree{Files: 40, Bytes: (n - 1) * mb, Newest: lastChanged, Room: n * mb}
}

// The service files of the released HOPS versions, as "systemctl cat" shows them.
const (
	unitSams = `# /etc/systemd/system/hops.service
[Unit]
Description=HOPS - Home Operations Portal System
After=network.target

[Service]
Type=simple
User=sam
WorkingDirectory=/home/sam/HOPS/backend
ExecStart=/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`
	unitOurs = `# /etc/systemd/system/hops.service
# Written by HOPS install.sh (unit template 2).
[Unit]
Description=HOPS - Home Operations Portal System
Documentation=https://github.com/weaversgrainthorpe/HOPS
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=hops
Group=hops
WorkingDirectory=/var/lib/hops
ExecStart=/opt/hops/hops --data /var/lib/hops
Restart=on-failure
RestartSec=5
UMask=0027

# Hardening
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/hops
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
`
)

// sams is the owner's own case: HOPS set up by scripts/install-service.sh.
func sams() hopsfind.Install {
	return hopsfind.Install{Program: "/home/sam/HOPS/backend/hops", Args: []string{"--data", "/home/sam/HOPS/data"},
		Dir: "/home/sam/HOPS/backend", DataDir: "/home/sam/HOPS/data", PID: 812, Service: "hops.service",
		Kind: hopsfind.SystemService, User: "sam", Enabled: true, How: []string{"service hops.service", "running HOPS, process 812"}}
}

// installed is a HOPS in the standard place.
func installed() hopsfind.Install {
	return hopsfind.Install{Program: "/opt/hops/hops", Args: []string{"--data", "/var/lib/hops"}, Dir: "/var/lib/hops",
		DataDir: "/var/lib/hops", PID: 640, Service: "hops.service", Kind: hopsfind.SystemService, User: "hops", Enabled: true,
		How: []string{"service hops.service", "running HOPS, process 640"}}
}

// second is another one, set up by hand as a service called dashboards.
func second() hopsfind.Install {
	return hopsfind.Install{Program: "/srv/hops/hops", Args: []string{"--data", "/srv/hops/data"}, Dir: "/srv/hops",
		DataDir: "/srv/hops/data", Service: "dashboards.service", Kind: hopsfind.SystemService, User: "sam", Enabled: true,
		How: []string{"service dashboards.service"}}
}

// byHand is one started in a window.
func byHand() hopsfind.Install {
	return hopsfind.Install{Program: "/home/sam/hops/hops", Dir: "/home/sam/hops", DataDir: "/home/sam/hops/data", PID: 903,
		Kind: hopsfind.ByHand, User: "sam", How: []string{"running HOPS, process 903"}}
}

func onlyFolder(dir string) hopsfind.Install {
	return hopsfind.Install{DataDir: dir, Kind: hopsfind.ByHand, How: []string{hopsfind.FromFolder}}
}

func container() hopsfind.Install {
	return hopsfind.Install{Program: "/app/hops", PID: 77, Kind: hopsfind.InContainer, How: []string{"running HOPS, process 77, in a container"}}
}

// facts is a computer with a terminal and plenty of room, on which these were found. Each has 24 MB of data, was 3.1.0
// if it runs, and listens on 8080.
func facts(found ...hopsfind.Install) Facts {
	f := Facts{Found: hopsfind.Result{Installs: found}, Versions: map[string]string{}, Sizes: map[string]Tree{},
		HasDatabase: map[string]bool{"/var/lib/hops": false}, Real: map[string]string{},
		Unfit: map[string]error{}, Units: map[string]string{}, Fixed: map[string]bool{}, Disks: map[string]string{},
		Free:  map[string]int64{"/var/lib": 9000 * mb, "/var/lib/hops": 9000 * mb, "/opt/hops": 9000 * mb},
		Ports: map[string]int{}, PortHolder: map[string]string{},
		Self: "3.2.0", SelfSize: 70 * mb, HasTerminal: true, Homes: []string{"/root", "/home/sam"}}
	for _, in := range found {
		if in.Kind == hopsfind.SystemService {
			f.Units[in.Service] = unitOf(in)
		}
		if in.DataDir == "" {
			continue
		}
		f.HasDatabase[in.DataDir] = true
		f.Sizes[in.DataDir] = size(24)
		f.Ports[in.DataDir] = 8080
		if in.PID != 0 {
			f.Versions[in.DataDir] = "3.1.0"
		}
	}
	return f
}

// unitOf is the service file of a HOPS: install.sh's for the program in the standard place, with a drop-in when its data is
// elsewhere, or else that of scripts/install-service.sh.
func unitOf(in hopsfind.Install) string {
	data := cmp.Or(in.DataDir, "%h/data")
	if in.Program != "/opt/hops/hops" {
		return strings.NewReplacer("/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data", in.Program+" --data "+data,
			"/home/sam/HOPS/backend", filepath.Dir(in.Program), "hops.service", in.Service).Replace(unitSams)
	}
	unit := strings.ReplaceAll(unitOurs, "hops.service", in.Service)
	if data != "/var/lib/hops" {
		unit += "\n# /etc/systemd/system/" + in.Service + ".d/override.conf\n[Service]\nExecStart=\nExecStart=/opt/hops/hops --data " + data + "\nReadWritePaths=" + data + "\n"
	}
	return unit
}

// change is facts with something else about them.
func change(f Facts, changes ...func(*Facts)) Facts {
	for _, c := range changes {
		c(&f)
	}
	return f
}

func noTerminal(f *Facts) { f.HasTerminal = false }

func version(dir, v string) func(*Facts) { return func(f *Facts) { f.Versions[dir] = v } }

// empty is a data folder with nothing in it: its disk isn't connected, say.
func empty(dir string) func(*Facts) {
	return func(f *Facts) { f.HasDatabase[dir], f.Sizes[dir] = false, Tree{} }
}

func blocked(f *Facts) {
	f.Found.Blocked = []string{"/srv/media/start (service media.service): cannot look inside (permission denied)"}
}

func with(in hopsfind.Install, change func(*hopsfind.Install)) hopsfind.Install {
	change(&in)
	return in
}

func stopped(in hopsfind.Install) hopsfind.Install {
	in.PID = 0
	return in
}

// decision is 1 thing that can be found, and what has to come of it. Its name is that of its screen in
// testdata/screens.
type decision struct {
	name   string
	facts  Facts
	o      Options
	want   Action
	asks   bool     // it waits for an answer
	says   []string // words that have to be on the screen, whatever its wording
	saysNo []string
}

func decisions() []decision {
	unknownFolder := with(second(), func(in *hopsfind.Install) { in.DataDir, in.PID = "", 455 })
	unknownWhy := func(f *Facts) {
		f.Found.Looked = []string{"service dashboards.service: couldn't tell its data folder: part of its start command is only filled in when it starts (%h/data)"}
	}
	startedBy := func(service string, enabled, user bool) hopsfind.Install {
		return with(byHand(), func(in *hopsfind.Install) {
			in.StartedBy, in.StartedByEnabled, in.StartedByUserService = service, enabled, user
		})
	}
	userService := with(byHand(), func(in *hopsfind.Install) { in.Kind, in.Service = hopsfind.UserService, "hops.service" })
	otherData := func(f *Facts) {
		other := size(9)
		other.Newest = time.Date(2026, 3, 5, 9, 30, 0, 0, time.UTC)
		f.DataInPlace, f.HasDatabase["/var/lib/hops"], f.Ports["/var/lib/hops"] = &other, true, 8080
	}
	dataOnly := func(f *Facts) {
		f.DataInPlace, f.HasDatabase["/var/lib/hops"], f.Ports["/var/lib/hops"] = &Tree{Files: 40, Newest: lastChanged, Room: 24 * mb}, true, 8080
	}
	off := func(in hopsfind.Install) hopsfind.Install {
		in.PID, in.Enabled = 0, false
		return in
	}
	named := func(in hopsfind.Install, service string) hopsfind.Install {
		in.Service = service
		return in
	}
	withHost := func(in hopsfind.Install) hopsfind.Install {
		in.Args, in.Host = append(slices.Clone(in.Args), "--host", "192.0.2.10"), "192.0.2.10"
		return in
	}
	// kids is 1 of the services made from the template hops@.service.
	kids := with(installed(), func(in *hopsfind.Install) { in.Service, in.DataDir, in.PID = "hops@kids.service", "/srv/kids", 641 })
	// diskAway is the installed HOPS, turned off, its data put on a disk with "systemctl edit".
	diskAway := with(off(installed()), func(in *hopsfind.Install) { in.DataDir = "/mnt/disk/hops" })
	unfit := func(dir string, why error) func(*Facts) { return func(f *Facts) { f.Unfit[dir] = why } }
	gone := func(program string) func(*Facts) {
		return func(f *Facts) {
			f.Found.Looked = []string{"service hops.service: its program isn't there (" + program + ")"}
		}
	}
	otherService := func(on bool) func(*Facts) {
		return func(f *Facts) { f.OtherService = &OtherService{Starts: "/home/sam/start.sh", On: on} }
	}
	self := func(v string) func(*Facts) { return func(f *Facts) { f.Self = v } }
	const newerLine = "curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.3.0/install.sh | sudo bash -s -- --version 3.3.0"
	const sams2 = theLine + " -s -- --from /home/sam/HOPS/data"
	broken := version("/var/lib/hops", "3.2.0")
	from := func(dir string) Options { return Options{From: dir} }

	return []decision{
		{name: "service-elsewhere", facts: change(facts(installed()), func(f *Facts) {
			f.UnitElsewhere = &UnitElsewhere{File: "/usr/lib/systemd/system/hops.service", Boot: true}
		}), want: Refuse, says: []string{"Nothing was changed", "sudo mv -i /usr/lib/systemd/system/hops.service /etc/systemd/system/hops.service",
			"sudo systemctl daemon-reload", "sudo systemctl reenable hops", theLine}},
		{name: "service-elsewhere-off", facts: change(facts(), func(f *Facts) {
			f.UnitElsewhere = &UnitElsewhere{File: "/lib/systemd/system/hops.service"}
		}), want: Refuse, says: []string{"sudo mv -i /lib/systemd/system/hops.service"}, saysNo: []string{"reenable", "HOPS stays"}},
		{name: "service-elsewhere-made", facts: change(facts(), func(f *Facts) {
			f.UnitElsewhere = &UnitElsewhere{File: "/run/systemd/generator/hops.service", Boot: true}
		}), want: Refuse, says: []string{"Nothing was changed", "/run/systemd/generator/hops.service", theLine}, saysNo: []string{" mv "}},
		{name: "service-elsewhere-nothing-to-do", facts: change(facts(installed()), broken, func(f *Facts) {
			f.Healthy, f.UnitElsewhere = true, &UnitElsewhere{File: "/lib/systemd/system/hops.service"}
		}), want: Nothing},

		// The spec's 2 screens in full, then its table "The other screens, in short".
		{name: "move", facts: facts(sams()), want: Move, asks: true},
		{name: "nothing-to-do", facts: change(facts(installed()), broken, func(f *Facts) { f.Healthy = true }), want: Nothing},
		{name: "nothing-to-do-not-at-start", facts: change(facts(with(installed(), func(in *hopsfind.Install) { in.Enabled = false })), broken, func(f *Facts) { f.Healthy = true }),
			want: Nothing, says: []string{"sudo systemctl enable hops"}},
		{name: "nothing-to-do-and-another", facts: change(facts(installed(), byHand()), broken, func(f *Facts) { f.Healthy = true }), want: Nothing, says: []string{
			"left alone: HOPS 3.1.0 in /home/sam/hops.", "in place of the dashboards in this HOPS", theLine + " -s -- --from /home/sam/hops/data"}},
		{name: "nothing-to-do-and-one-of-this-version", facts: change(facts(installed(), byHand()), broken, version("/home/sam/hops/data", "3.2.0"), func(f *Facts) { f.Healthy = true }),
			want: Nothing, says: []string{"left alone: HOPS 3.2.0 in /home/sam/hops."}, saysNo: []string{"--from"}},
		{name: "in-the-way-is-this-version", facts: change(facts(installed(), with(byHand(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) })),
			dataOnly, broken, func(f *Facts) { f.Healthy = true }), o: from("/home/sam/hops/data"), want: Refuse, says: []string{"HOPS 3.2.0 in /opt/hops", "To upgrade the one in /home/sam/hops:"},
			saysNo: []string{"that one instead", "--from /var/lib/hops"}},
		{name: "upgrade", facts: facts(installed()), want: UpgradeInPlace, asks: true,
			says: []string{"Found HOPS 3.1.0 in /opt/hops", "Copy your data to /var/lib/hops.previous (24 MB)"}},
		{name: "repair-not-running", facts: change(facts(stopped(installed())), broken), want: Repair, asks: true,
			says: []string{"isn't running", "Your data isn't changed"}, saysNo: []string{"Copy your data", "Stop HOPS"}},
		{name: "repair-not-answering", facts: change(facts(installed()), broken), want: Repair, asks: true,
			says: []string{"isn't answering"}},
		{name: "repair-started-by-hand", facts: change(facts(with(installed(), func(in *hopsfind.Install) { in.Service, in.Kind, in.Enabled = "", hopsfind.ByHand, false })),
			broken, func(f *Facts) { f.Healthy = true }), want: Repair, asks: true, says: []string{"isn't run by the service hops"}},
		{name: "newer", facts: change(facts(installed()), version("/var/lib/hops", "3.3.0")), want: Refuse,
			says: []string{"This computer has HOPS 3.3.0, which is newer", "Nothing was changed"}},
		{name: "new-install", facts: facts(), want: FreshInstall, asks: true,
			says: []string{"No HOPS was found on this computer, so this installs a new one."}},
		{name: "choose", facts: facts(sams(), second()), want: Choose, asks: true,
			says: []string{"1. HOPS 3.1.0 in /home/sam/HOPS/backend", "2. HOPS in /srv/hops", "last changed on 27 December 2026 at 14:05",
				"Type its number, or q to stop."}},
		{name: "choose-no-such-number", facts: facts(sams(), second()), o: Options{Pick: 5}, want: Choose, asks: true, says: []string{"no number 5"}},
		{name: "choose-not-a-number", facts: facts(sams(), second()), o: Options{Pick: -1}, want: Choose, asks: true,
			says: []string{"That isn't a number in the list. Type a number from 1 to 2, or q to stop."}, saysNo: []string{"-1"}},
		{name: "in-the-way-service", facts: facts(sams(), second()), o: Options{Pick: 2}, want: Refuse, says: []string{
			"Another HOPS is in the way: HOPS 3.1.0 in /home/sam/HOPS/backend", "the service name hops", "Nothing was changed", sams2,
			"sudo systemctl disable --now hops.service", "sudo mv -i /etc/systemd/system/hops.service /etc/systemd/system/hops.service.old",
			"sudo systemctl daemon-reload", theLine + " -s -- --from /srv/hops/data"}, saysNo: []string{"hops.service.d", "left alone", " rm "}},
		{name: "in-the-way-service-off", facts: facts(off(sams()), onlyFolder("/srv/old/data")), o: from("/srv/old/data"), want: Refuse, says: []string{
			"the service name hops", "sudo mv -i /etc/systemd/system/hops.service", theLine + " -s -- --from /srv/old/data"}, saysNo: []string{"disable --now"}},
		{name: "in-the-way-program", facts: facts(with(second(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }), with(installed(), func(in *hopsfind.Install) {
			in.Service, in.DataDir, in.PID = "kids.service", "/opt/hops/data", 641
		})), o: from("/srv/hops/data"), want: Refuse, says: []string{"the program /opt/hops/hops", "sudo systemctl disable --now kids.service",
			"sudo mv -i /etc/systemd/system/kids.service", "its program is replaced", "Nothing was changed"}, saysNo: []string{"left alone", " rm "}},
		{name: "in-the-way-data", facts: change(facts(with(byHand(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }),
			off(with(second(), func(in *hopsfind.Install) { in.DataDir = "/var/lib/hops" }))), dataOnly), o: from("/home/sam/hops/data"), want: Refuse,
			says: []string{"the data folder /var/lib/hops", "sudo mv -i /etc/systemd/system/dashboards.service"}, saysNo: []string{"left alone", "disable --now"}},
		{name: "in-the-way-script", facts: facts(with(second(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }), startedBy("hops.service", true, false)),
			o: from("/srv/hops/data"), want: Refuse, says: []string{"the service name hops", "sudo systemctl disable --now hops.service"}, saysNo: []string{"left alone"}},
		{name: "running-folder-unknown", facts: change(facts(with(sams(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }), unknownFolder), unknownWhy),
			o: from("/home/sam/HOPS/data"), want: Refuse, says: []string{"/srv/hops/hops", "process 455", "only filled in when it starts (%h/data)", "may be using the same data",
				"sudo systemctl disable --now dashboards.service", sams2, "Nothing was changed"}},
		{name: "by-hand-and-its-service-off", facts: facts(byHand(), off(with(sams(), func(in *hopsfind.Install) { in.DataDir = "/home/sam/hops/data" }))), want: Move, asks: true,
			says: []string{"the service hops, which is off", "kept in /opt/hops/previous"}, saysNo: []string{"left alone"}},
		{name: "in-the-way-one-of-a-template", facts: facts(with(second(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }), kids), o: from("/srv/hops/data"),
			want: Refuse, says: []string{"the program /opt/hops/hops", "sudo systemctl disable --now hops@kids.service", "Nothing was changed"}, saysNo: []string{"sudo mv"}},
		{name: "one-of-a-template-off", facts: facts(with(second(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }), off(kids)), o: from("/srv/hops/data"),
			want: Move, asks: true, says: []string{"the service hops@kids, which is off", "the program /opt/hops/hops", "Leave it off"}, saysNo: []string{"left alone"}},
		{name: "one-of-a-template-off-on-the-standard-data", facts: change(facts(with(second(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) }),
			off(with(kids, func(in *hopsfind.Install) { in.DataDir, in.Program = "/var/lib/hops", "/usr/local/bin/hops" }))), dataOnly), o: from("/srv/hops/data"),
			want: Move, asks: true, says: []string{"the data folder /var/lib/hops", "Leave it off"}, saysNo: []string{"left alone"}},
		{name: "service-taken-on", facts: change(facts(), otherService(true)), want: Refuse, says: []string{"already a service called hops", "/home/sam/start.sh",
			"sudo systemctl disable --now hops.service", "Nothing was changed"}},
		{name: "service-taken-off", facts: change(facts(onlyFolder("/home/sam/hops/data")), otherService(false)), o: from("/home/sam/hops/data"), want: Move, asks: true,
			says: []string{"/home/sam/start.sh", "kept in /opt/hops/previous"}},
		{name: "choose-picked", facts: facts(with(sams(), func(in *hopsfind.Install) { in.Service = "home.service" }), second()), o: Options{Pick: 2}, want: Move, asks: true,
			says: []string{"Found HOPS in /srv/hops", "left alone: HOPS 3.1.0 in /home/sam/HOPS/backend", "The new service is called hops"}},
		{name: "data-without-program", facts: change(facts(), dataOnly), want: UseDataInPlace, asks: true,
			says: []string{"Found your HOPS data in /var/lib/hops, last changed on 27 December 2026, but no HOPS program", "/var/lib/hops.previous"}},
		{name: "data-and-program", facts: change(facts(), dataOnly, func(f *Facts) { f.ProgramThere = true }), want: UseDataInPlace, asks: true,
			says: []string{"Found your HOPS data in /var/lib/hops, last changed on 27 December 2026, and a HOPS program in /opt/hops, but no service that starts it. This installs HOPS 3.2.0 and uses that data.",
				"The HOPS program that is in /opt/hops now is kept in /opt/hops/previous."}, saysNo: []string{"no HOPS program"}},
		{name: "from-the-standard-folder-and-program", facts: change(facts(onlyFolder("/var/lib/hops")), dataOnly, func(f *Facts) { f.ProgramThere = true }), o: from("/var/lib/hops"), want: UseDataInPlace, asks: true,
			says: []string{"and a HOPS program in /opt/hops, but no service that starts it.", "now is kept in /opt/hops/previous."}, saysNo: []string{"no HOPS program"}},
		{name: "move-other-data-in-place", facts: change(facts(sams()), otherData), want: Move, asks: true,
			says: []string{"last changed on 5 March 2026 at 09:30", "It is kept, in a new folder beside it.", "until step 6 is done"}},
		{name: "upgrade-and-another", facts: facts(installed(), with(sams(), func(in *hopsfind.Install) { in.Service = "home.service" })), want: UpgradeInPlace, asks: true,
			says: []string{"Found HOPS 3.1.0 in /opt/hops", "left alone: HOPS 3.1.0 in /home/sam/HOPS/backend"}},
		{name: "upgrade-one-of-2-services", facts: facts(installed(), with(installed(), func(in *hopsfind.Install) {
			in.Service, in.DataDir, in.PID = "kids.service", "/srv/kids", 641
		})), want: UpgradeInPlace, asks: true, says: []string{"another HOPS that uses the same program, with its data in /srv/kids. It runs as the service kids. It is upgraded too"}},
		{name: "container", facts: facts(container()), want: Refuse,
			says: []string{"HOPS runs in a container on this computer.", "docker compose ls -a", "Change <folder>", "Change <file>", `sudo nano "<file>"`, "docker run", "DEPLOY-DETAILS.md#upgrade-with-docker", "docker compose pull", "pct enter <container ID>", "Change <container ID>", "| bash"}},
		{name: "container-with-its-data-in-place", facts: change(facts(container()), dataOnly), want: Refuse},
		{name: "container-couldnt-look", facts: change(facts(container()), blocked), want: Refuse, says: []string{"/srv/media/start (service media.service)", "docker compose pull"}, saysNo: []string{"answer n"}},
		{name: "choose-couldnt-look", facts: change(facts(sams(), second()), blocked), want: Choose, asks: true, says: []string{"/srv/media/start", "type q, start it"}, saysNo: []string{"answer n"}},
		{name: "container-maybe", facts: change(facts(container()), func(f *Facts) {
			f.Found.Blocked = []string{"running HOPS, process 77: couldn't tell whether it runs in a container (permission denied)"}
		}), want: Refuse, says: []string{"may run in a container", "process 77", "docker compose pull", "isn't in a container"}},

		// Part 4, the lines where nothing has been changed yet.
		{name: "no-room", facts: change(facts(sams()), func(f *Facts) { f.Free["/var/lib"], f.Disks["/var/lib"] = 120*mb, "/" }), want: Refuse,
			says: []string{"318 MB", "120 MB", "the disk that holds /var/lib", "Nothing was changed"}},
		{name: "no-room-for-the-program", facts: change(facts(), func(f *Facts) { f.Free["/opt/hops"] = 1.5 * mb }), want: Refuse,
			says: []string{"270 MB", "the disk that holds /opt/hops", "1 MB"}},
		{name: "room-not-known", facts: change(facts(sams()), func(f *Facts) { delete(f.Free, "/var/lib") }), want: Move, asks: true,
			says: []string{"318 MB"}},
		{name: "couldnt-look", facts: change(facts(), blocked), want: FreshInstall, asks: true,
			says: []string{"/srv/media/start (service media.service): cannot look inside (permission denied)", "Go ahead anyway?"}},
		{name: "couldnt-look-no-terminal", facts: change(facts(installed()), blocked, noTerminal), o: Options{Yes: true}, want: Refuse,
			says: []string{"Nothing was changed", "/srv/media/start"}, saysNo: []string{"answer n"}},
		{name: "couldnt-look-at-the-data", facts: change(facts(), func(f *Facts) {
			f.Unfit["/var/lib/hops"] = couldnt("read the folder", "/var/lib/hops", os.ErrPermission)
		}), want: Refuse, says: []string{"Nothing was changed"}, saysNo: []string{"No HOPS was found"}},
		{name: "program-not-there", facts: change(facts(), func(f *Facts) {
			f.Found.Looked = []string{"service hops.service: its program isn't there (/mnt/disk/hops/hops)"}
		}), want: FreshInstall, asks: true, says: []string{"/mnt/disk/hops/hops", "connect the disk", "takes the place of the service hops", "Go ahead anyway?"}},
		{name: "program-not-there-no-terminal", facts: change(facts(), noTerminal, func(f *Facts) {
			f.Found.Looked = []string{"service hops.service: its program isn't there (/mnt/disk/hops/hops)"}
		}), o: Options{Yes: true}, want: Refuse, says: []string{"/mnt/disk/hops/hops"}, saysNo: []string{"answer n"}},
		{name: "program-not-there-data-in-place", facts: change(facts(), dataOnly, gone("/mnt/disk/hops/hops")), o: Options{Yes: true}, want: UseDataInPlace, asks: true,
			says: []string{"/mnt/disk/hops/hops", "Go ahead anyway?"}},
		{name: "program-not-there-move", facts: change(facts(second()), gone("/mnt/disk/hops/hops")), want: Move, asks: true,
			says: []string{"/mnt/disk/hops/hops", "kept in /opt/hops/previous", "Go ahead anyway?"}},
		{name: "port-taken", facts: change(facts(), func(f *Facts) { f.PortHolder[""] = "nginx (process 700)" }), want: Refuse,
			says: []string{"nginx (process 700)", "8080", "Nothing was changed"}},
		{name: "port-not-known-upgrade", facts: change(facts(installed()), func(f *Facts) { delete(f.Ports, "/var/lib/hops") }), want: UpgradeInPlace, asks: true,
			says: []string{"which port your HOPS is set to", "puts everything back"}},
		{name: "standard-folder-not-told", facts: change(facts(), func(f *Facts) { delete(f.HasDatabase, "/var/lib/hops") }), want: Refuse,
			says: []string{"couldn't look in /var/lib/hops", "Nothing was changed"}, saysNo: []string{"No HOPS was found"}},
		{name: "in-the-way-both-with-host", facts: facts(with(withHost(second()), func(in *hopsfind.Install) { in.Host = "192.0.2.11" }), withHost(sams())), o: Options{Pick: 1}, want: Refuse,
			says: []string{"The line has --host 192.0.2.10", "The line has --host 192.0.2.11"}},
		{name: "service-taken-on-and-another-gone", facts: change(facts(), otherService(true), func(f *Facts) {
			f.Found.Looked = []string{"service hops-old.service: its program isn't there (/mnt/disk/hops/hops)"}
		}), want: Refuse, says: []string{"already a service called hops", "sudo systemctl disable --now hops.service"}},
		{name: "service-taken-off-and-another-gone", facts: change(facts(), otherService(false), func(f *Facts) {
			f.Found.Looked = []string{"service hops-old.service: its program isn't there (/mnt/disk/hops/hops)"}
		}), want: FreshInstall, asks: true, says: []string{"/home/sam/start.sh", "kept in /opt/hops/previous", "/mnt/disk/hops/hops"}},
		{name: "program-not-there-changed", facts: change(facts(), dataOnly, gone("/opt/hops/hops"), func(f *Facts) { f.Units["hops.service"] = unitOf(diskAway) }),
			want: UseDataInPlace, asks: true, says: []string{"kept in /opt/hops/previous"}},
		{name: "program-not-there-its-own", facts: change(facts(), dataOnly, gone("/opt/hops/hops"), func(f *Facts) { f.Units["hops.service"] = unitOf(installed()) }),
			want: UseDataInPlace, asks: true, saysNo: []string{"/opt/hops/previous", "isn't there"}},
		{name: "port-taken-upgrade", facts: change(facts(stopped(sams())), func(f *Facts) {
			f.PortHolder["/home/sam/HOPS/data"], f.Ports["/home/sam/HOPS/data"] = "nginx (process 700)", 9000
		}), want: Refuse, says: []string{"nginx (process 700)", "9000", "Nothing was changed"}},

		// Nobody at the keyboard.
		{name: "move-no-terminal", facts: change(facts(sams()), noTerminal), want: Refuse, says: []string{"Nothing was changed", theLine + " -s -- --yes"}},
		{name: "move-no-terminal-yes", facts: change(facts(sams()), noTerminal), o: Options{Yes: true}, want: Move},
		{name: "choose-no-terminal", facts: change(facts(sams(), second()), noTerminal), o: Options{Yes: true}, want: Refuse,
			says: []string{theLine + " -s -- --from /home/sam/HOPS/data --yes", theLine + " -s -- --from /srv/hops/data --yes"}},
		{name: "choose-no-terminal-folder-unknown", facts: change(facts(sams(), unknownFolder), unknownWhy, noTerminal), want: Refuse,
			says: []string{theLine + " -s -- --from /home/sam/HOPS/data --yes", "data folder has to be found first"}},
		{name: "choose-no-terminal-couldnt-look", facts: change(facts(sams(), second()), blocked, noTerminal), o: Options{Yes: true}, want: Refuse,
			says: []string{"/srv/media/start (service media.service)", "Open a terminal"}, saysNo: []string{"--from"}},
		{name: "lines-with-url", facts: change(facts(sams()), noTerminal), o: Options{URL: "http://192.168.1.5:8000/hops/"}, want: Refuse, says: []string{
			"curl -fsSL http://192.168.1.5:8000/hops/install.sh | sudo bash -s -- --url http://192.168.1.5:8000/hops/ --yes"}, saysNo: []string{"github.com"}},
		{name: "lines-with-version", facts: change(facts(startedBy("start.service", true, false)), self("3.2.0-rc2")), o: Options{Version: "v3.2.0-rc2", Yes: true}, want: Refuse, says: []string{
			"curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.2.0-rc2/install.sh | sudo bash -s -- --version v3.2.0-rc2 --from /home/sam/hops/data --yes"},
			saysNo: []string{"latest"}},
		{name: "new-install-no-terminal", facts: change(facts(), noTerminal), want: FreshInstall, saysNo: []string{"answer n"}},
		{name: "upgrade-no-terminal", facts: change(facts(installed()), noTerminal), want: UpgradeInPlace},

		// A HOPS that this command can't stop, or whose data it can't know or copy.
		{name: "account-service", facts: facts(userService), want: Refuse, says: []string{"signed in as the account sam and without sudo",
			"systemctl --user disable --now hops.service", theLine + " -s -- --from /home/sam/hops/data", "Nothing was changed"}},
		{name: "started-by-a-service", facts: facts(startedBy("start.service", true, false)), want: Refuse, says: []string{
			"sudo systemctl disable --now start.service", "sudo kill 903", theLine + " -s -- --from /home/sam/hops/data", "Nothing was changed"}},
		{name: "started-by-an-account-service", facts: facts(startedBy("terminal.service", false, true)), want: Refuse, says: []string{
			"signed in as the account sam", "systemctl --user disable --now terminal.service", "Ctrl+C", theLine + " -s -- --from /home/sam/hops/data"}},
		{name: "started-by-cron", facts: facts(startedBy("cron.service", true, false)), want: Refuse, says: []string{
			"sudo crontab -u sam -e", "sudo kill 903", theLine + " -s -- --from /home/sam/hops/data"}, saysNo: []string{"systemctl disable"}},
		{name: "data-folder-unknown", facts: change(facts(unknownFolder), unknownWhy), want: Refuse, says: []string{
			"only filled in when it starts (%h/data)", "Change <data_folder>", `--from "<data_folder>"`, "Keep the quotes", "sudo find /", `-not -path "/var/lib/hops.previous/*"`,
			"If it lists nothing", "more than 1", "sudo systemctl disable --now dashboards.service"}},
		{name: "link-out", facts: change(facts(sams()), unfit("/home/sam/HOPS/data", &LinkOut{"/home/sam/HOPS/data/my icons", "/mnt/pictures", "/home/sam/HOPS/data"})), want: Refuse,
			says: []string{`"/home/sam/HOPS/data/my icons"`, "'/home/sam/HOPS/data/my icons'", "sudo cp -a /mnt/pictures ", "Nothing was changed",
				"If it says that there is already something there, that is a copy that wasn't finished. This deletes it, and then you type the line above again: sudo rm -r '/home/sam/HOPS/data/my icons.copy' 3. ",
				"you do the same again. If you don't need what the link points to any more, delete the link instead. This deletes only the link, not what it points to. " +
					"Then type the command again: sudo rm '/home/sam/HOPS/data/my icons' " + theLine}, saysNo: []string{"<", "dmesg"}},
		{name: "data-with-a-pipe", facts: change(facts(sams()), unfit("/home/sam/HOPS/data", &NotAFile{"/home/sam/HOPS/data/feed"})), want: Refuse,
			says: []string{"sudo rm /home/sam/HOPS/data/feed", "Nothing was changed"}, saysNo: []string{"disk", "dmesg"}},
		{name: "data-changing", facts: change(facts(sams()), unfit("/home/sam/HOPS/data", changed("/home/sam/HOPS/data/uploads", true))), want: Refuse,
			says: []string{"so something is still using this folder", "Nothing was changed"}, saysNo: []string{"dmesg"}},
		{name: "copy-never-finished", facts: change(facts(sams()), unfit("/var/lib/hops", neverFinished("/var/lib/hops"))), want: FinishCopy,
			says: []string{"/var/lib/hops", "cut off"}, saysNo: []string{"dmesg"}},
		{name: "data-folder-empty", facts: change(facts(stopped(sams())), empty("/home/sam/HOPS/data"), noTerminal), o: Options{Yes: true}, want: Refuse, says: []string{
			"HOPS is set to keep its data in /home/sam/HOPS/data", "hops.db isn't", "sudo systemctl restart hops.service", "Nothing was changed"}},
		{name: "data-folder-empty-in-place", facts: change(facts(installed()), empty("/var/lib/hops"), noTerminal), want: Refuse, says: []string{"HOPS is set to keep its data in /var/lib/hops"}},
		{name: "data-folder-empty-by-hand", facts: change(facts(byHand()), empty("/home/sam/hops/data")), want: Refuse, says: []string{"Start HOPS again"}, saysNo: []string{"systemctl"}},
		{name: "data-not-told", facts: change(facts(sams()), func(f *Facts) { delete(f.HasDatabase, "/home/sam/HOPS/data") }), want: Refuse, says: []string{"couldn't look in /home/sam/HOPS/data", "Nothing was changed"}},
		{name: "files-but-no-data-in-place", facts: change(facts(), dataOnly, func(f *Facts) { f.HasDatabase["/var/lib/hops"] = false }), want: Refuse,
			says: []string{"/var/lib/hops", "hops.db", "sudo mv -T /var/lib/hops /var/lib/hops-old-data", "Nothing was changed"}, saysNo: []string{"Found your HOPS data"}},
		{name: "data-not-readable", facts: change(facts(sams()), func(f *Facts) {
			f.Unfit["/home/sam/HOPS/data"] = couldnt("read", "/home/sam/HOPS/data/hops.db", errors.New("input/output error"))
		}), want: Refuse, says: []string{"input/output error", "Nothing was changed"}},
		{name: "data-inside-the-standard-folder", facts: facts(with(sams(), func(in *hopsfind.Install) { in.DataDir = "/var/lib/hops/data" })), want: Refuse,
			says: []string{"sudo systemctl disable --now hops.service", "sudo mv -T /var/lib/hops/data /var/lib/hops-old-data", theLine + " -s -- --from /var/lib/hops-old-data"}},

		{name: "data-in-a-home-folder", facts: facts(with(byHand(), func(in *hopsfind.Install) { in.DataDir = "/home/sam" })), want: Refuse,
			says: []string{"/home/sam", "holds other things too", "hops.db", "Nothing was changed", theLine + " -s -- --from /var/lib/hops-old-data"}},
		{name: "data-in-the-program-folder", facts: facts(with(installed(), func(in *hopsfind.Install) { in.DataDir = "/opt/hops" })), want: Refuse,
			says: []string{"/opt/hops", "holds other things too", "sudo systemctl disable --now hops.service", theLine + " -s -- --from /var/lib/hops-old-data"}},

		// --from and --port.
		{name: "from-a-folder", facts: facts(onlyFolder("/srv/old/data")), o: from("/srv/old/data"), want: Move, asks: true,
			says: []string{"/srv/old/data", "its version isn't known"}, saysNo: []string{"Stop HOPS"}},
		{name: "from-no-data-there", facts: change(facts(sams()), func(f *Facts) {
			f.Found.Looked = []string{"/srv/old (" + hopsfind.FromFolder + "): no hops.db"}
		}), o: from("/srv/old"), want: Refuse, says: []string{"There is no HOPS data in /srv/old", "Nothing was changed", sams2}},
		{name: "from-couldnt-look", facts: change(facts(), func(f *Facts) {
			f.Found.Blocked = []string{"/srv/old (" + hopsfind.FromFolder + "): cannot look inside (permission denied)"}
			f.Found.FromError = &fs.PathError{Op: "stat", Path: "/srv/old/hops.db", Err: syscall.EACCES}
		}), o: from("/srv/old"), want: Refuse, says: []string{"cannot look inside (permission denied)", "another computer", "Nothing was changed"}, saysNo: []string{"There is no HOPS data", "dmesg"}},
		{name: "from-used-by-another", facts: change(facts(unknownFolder, onlyFolder("/srv/hops/data")), unknownWhy), o: from("/srv/hops/data"), want: Refuse,
			says: []string{"sudo systemctl disable --now dashboards.service", theLine + " -s -- --from /srv/hops/data", "Nothing was changed"}},
		{name: "from-its-old-service-off", facts: change(facts(off(named(unknownFolder, "hops.service")), onlyFolder("/srv/hops/data")), unknownWhy), o: from("/srv/hops/data"),
			want: Move, asks: true, says: []string{"the service hops, which is off", "kept in /opt/hops/previous"}, saysNo: []string{"left alone"}},
		{name: "from-the-standard-folder", facts: change(facts(onlyFolder("/var/lib/hops")), dataOnly), o: from("/var/lib/hops"), want: UseDataInPlace, asks: true,
			says: []string{"but no HOPS program"}, saysNo: []string{"go back"}},
		{name: "from-the-standard-folder-old-service-off", facts: change(facts(off(with(sams(), func(in *hopsfind.Install) { in.Program, in.DataDir = "/usr/local/bin/hops", "" })),
			onlyFolder("/var/lib/hops")), dataOnly), o: from("/var/lib/hops"), want: UseDataInPlace, asks: true,
			says: []string{"the service hops, which is off", "file is kept in /opt/hops/previous"}, saysNo: []string{"left alone"}},
		{name: "from-the-standard-folder-disk-away", facts: change(facts(diskAway, onlyFolder("/var/lib/hops")), dataOnly, empty("/mnt/disk/hops")), o: from("/var/lib/hops"),
			want: UseDataInPlace, asks: true, says: []string{"the service hops, which is off", "/mnt/disk/hops", "file and the changes made to it are kept in /opt/hops/previous", "but no HOPS that uses it"}, saysNo: []string{"left alone", "no HOPS program"}},
		{name: "from-a-folder-disk-away", facts: change(facts(diskAway, onlyFolder("/srv/x")), empty("/mnt/disk/hops")), o: from("/srv/x"),
			want: Move, asks: true, says: []string{"the service hops, which is off", "/mnt/disk/hops", "file and the changes made to it are kept in /opt/hops/previous"}, saysNo: []string{"left alone"}},
		{name: "from-the-kept-copy", facts: facts(onlyFolder("/var/lib/hops.previous")), o: from("/var/lib/hops.previous"), want: Refuse,
			says: []string{"If it says that the folder is there already, that one is from before: use another name in place of /var/lib/hops-old-data, each time, here and in step 2: " +
				"sudo mkdir -m 700 /var/lib/hops-old-data && sudo cp -a /var/lib/hops.previous/. /var/lib/hops-old-data/ 2. ", theLine + " -s -- --from /var/lib/hops-old-data", "Nothing was changed"}},
		{name: "from-and-another-turned-off", facts: facts(with(unknownFolder, func(in *hopsfind.Install) { in.PID, in.Enabled = 0, false }), onlyFolder("/srv/hops/data")),
			o: from("/srv/hops/data"), want: Move, asks: true, says: []string{"left alone: HOPS in /srv/hops"}},
		{name: "from-and-a-container", facts: facts(onlyFolder("/srv/old/data"), container()), o: from("/srv/old/data"), want: Move, asks: true,
			says: []string{"If that one uses /srv/old/data, stop it before you go ahead"}},
		{name: "from-with-one-in-place", facts: change(facts(installed(), with(byHand(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) })),
			dataOnly), o: from("/home/sam/hops/data"), want: Refuse, says: []string{"Nothing was changed", "sudo systemctl disable --now hops.service"}, saysNo: []string{" rm "}},
		{name: "port-not-its-own", facts: facts(sams()), o: Options{Port: 9000}, want: Refuse,
			says: []string{"You asked for port 9000, but HOPS is set to 8080", "Nothing was changed"}, saysNo: []string{"--port", "configured"}},
		{name: "port-new-install", facts: facts(), o: Options{Port: 9000}, want: Refuse,
			says: []string{"You asked for port 9000, but a new HOPS always starts on 8080", "Nothing was changed"}, saysNo: []string{"--port"}},
		{name: "port-not-known", facts: change(facts(sams()), func(f *Facts) { delete(f.Ports, "/home/sam/HOPS/data") }), o: Options{Port: 9000}, want: Refuse,
			says: []string{"You asked for port 9000", "couldn't find out"}, saysNo: []string{"--port", "8080", " 0"}},
		{name: "host-given", facts: facts(withHost(sams())), o: Options{Host: "192.0.2.20"}, want: Move, asks: true,
			says: []string{"--host 192.0.2.20", "as you asked", "192.0.2.10"}},
		{name: "host-not-an-address", facts: facts(sams()), o: Options{Host: "192.0.2.300"}, want: Refuse,
			says: []string{"192.0.2.300", "change <address>", "--host <address>", "hostname -I", "Nothing was changed"}},
		{name: "old-host-not-an-address", facts: facts(with(sams(), func(in *hopsfind.Install) { in.Host = "my host" })), want: Refuse,
			says: []string{"my host", "change <address>", "Nothing was changed"}},
		{name: "host-in-the-line", facts: facts(withHost(startedBy("start.service", true, false))), want: Refuse,
			says: []string{theLine + " -s -- --host 192.0.2.10 --from /home/sam/hops/data", "keeps answering only on"}},

		// Other shapes of a move and an upgrade.
		{name: "move-by-hand", facts: facts(byHand()), want: Move, asks: true, says: []string{"It was started by hand", "as a service", "cron"}},
		{name: "move-not-running", facts: facts(stopped(sams())), want: Move, asks: true, says: []string{"can't be read until it runs", "isn't running"},
			saysNo: []string{"Stop HOPS"}},
		{name: "move-not-answering", facts: change(facts(sams()), func(f *Facts) { f.Versions = nil }), want: Move, asks: true, says: []string{"isn't answering"}},
		{name: "move-with-host-and-extra-lines", facts: change(facts(with(sams(), func(in *hopsfind.Install) {
			in.Args, in.Host = append(in.Args, "--host", "192.0.2.10", "--frontend", "/home/sam/HOPS/frontend/build", "--verbose"), "192.0.2.10"
		})), func(f *Facts) {
			f.Units["hops.service"] = strings.Replace(unitSams, "RestartSec=5\n", "RestartSec=5\nEnvironment=TZ=Europe/London\nEnvironment=API_KEY=abc123\nMemoryMax=300M\n", 1)
			tree := f.Sizes["/home/sam/HOPS/data"]
			tree.LeftOut = []string{"/home/sam/HOPS/data/lost+found"}
			f.Sizes["/home/sam/HOPS/data"] = tree
		}), want: Move, asks: true, says: []string{"192.0.2.10", "Environment=TZ=(not shown here)", "MemoryMax=300M", "--verbose", "/home/sam/HOPS/data/lost+found"},
			saysNo: []string{"--frontend", "abc123", "Europe/London", "RestartSec"}},
		{name: "move-service-not-readable", facts: change(facts(sams()), func(f *Facts) { f.Units = nil }), want: Move, asks: true, says: []string{"systemctl cat hops.service"}},
		{name: "move-and-a-container", facts: facts(sams(), container()), want: Move, asks: true, says: []string{"container"}},
		{name: "in-the-way-same-data", facts: facts(with(byHand(), func(in *hopsfind.Install) { in.DataDir = "/srv/hops/data" }), second()), want: Refuse,
			says: []string{"the same data", "sudo systemctl disable --now dashboards.service", "Nothing was changed"}, saysNo: []string{"mv -i"}},
	}
}

func inLondon(t *testing.T) {
	t.Helper()
	was := hopstime.Current()
	t.Cleanup(func() { hopstime.Restore(was) })
	hopstime.ApplyWith("", "Europe/London", "the test")
}

// shown is everything the admin sees of a plan.
func shown(p Plan) string {
	s := p.Screen
	for _, last := range []string{p.Refusal, p.Question} {
		if last == "" {
			continue
		}
		if s != "" {
			s += "\n"
		}
		s += strings.TrimSuffix(last, "\n") + "\n"
	}
	return s
}

// The HOPS in the standard place is off, and its port is taken: by another HOPS that was found, and then either may be the one that is meant; or by
// something else, and then it is refused as ever.
func TestDecide_OffInPlaceAndPortTaken(t *testing.T) {
	const data = "/var/lib/hops"
	taken := func(own, other hopsfind.Install) Facts {
		return change(facts(own, other), func(f *Facts) {
			f.PortHolder[data], f.PortHOPS = "hops (process 4242)", map[string]int{data: other.PID}
		})
	}
	noData := with(byHand(), func(in *hopsfind.Install) { in.DataDir = "" })
	for _, c := range []struct {
		name  string
		facts Facts
		o     Options
		want  Action
		says  []string
	}{
		{"another HOPS", taken(stopped(installed()), byHand()), Options{}, Choose, []string{"HOPS in /opt/hops", "It is the service hops, which isn't running", "in /home/sam/hops", "Which one do you want to upgrade?"}},
		{"the off one", taken(stopped(installed()), byHand()), Options{From: data}, Refuse, []string{"Another HOPS is in the way", "The new HOPS needs port 8080, which that one uses."}},
		{"its data folder can't be told", taken(stopped(installed()), noData), Options{}, Choose, []string{"Its data folder couldn't be told", "Its data is in " + data}},
		{"nobody to ask, its data folder can't be told", change(taken(stopped(installed()), noData), func(f *Facts) { f.HasTerminal = false }), Options{}, Refuse,
			[]string{"(Its data folder has to be found first.)", "--from " + data}},
		{"both run", taken(installed(), byHand()), Options{}, Refuse, []string{"Another program is using port 8080, the one HOPS is set to: hops (process 4242)."}},
		{"no HOPS", change(facts(stopped(installed()), byHand()), func(f *Facts) { f.PortHolder[data] = "nginx (process 700)" }), Options{}, Refuse,
			[]string{"Another program is using port 8080, the one HOPS is set to: nginx (process 700).", "Stop that program, or give it another port, and then type:"}},
	} {
		if c.o.From != "" {
			for i := range c.facts.Found.Installs {
				if in := &c.facts.Found.Installs[i]; in.DataDir == c.o.From {
					in.How = append(in.How, hopsfind.FromFolder)
				}
			}
		}
		p := Decide(c.facts, c.o)
		if p.Action != c.want {
			t.Errorf("%s: %s, want %s", c.name, p.Action, c.want)
		}
		saysAll(t, c.name, planText(p), c.says...)
	}
}

func TestDecide(t *testing.T) {
	inLondon(t)
	for _, c := range decisions() {
		t.Run(c.name, func(t *testing.T) {
			p := Decide(c.facts, c.o)
			text := strings.Join(strings.Fields(shown(p)), " ") // wherever the lines end
			if p.Action != c.want {
				t.Fatalf("%q, want %q:\n%s", p.Action, c.want, text)
			}
			if got := p.Question != ""; got != c.asks {
				t.Errorf("asks: %v, want %v", got, c.asks)
			}
			if got := p.Refusal != ""; got != (c.want == Refuse) {
				t.Errorf("refuses: %v", got)
			}
			if c.want == Refuse && !strings.Contains(text, "Nothing was changed") {
				t.Error("it doesn't say that nothing was changed")
			}
			if p.Old == nil && slices.Contains([]Action{Move, UpgradeInPlace, Repair}, c.want) {
				t.Error("it doesn't say which HOPS")
			}
			for _, w := range c.says {
				if !strings.Contains(text, w) {
					t.Errorf("%q isn't in it:\n%s", w, text)
				}
			}
			for _, w := range c.saysNo {
				if strings.Contains(text, w) {
					t.Errorf("%q is in it:\n%s", w, text)
				}
			}
		})
	}
}

// Every screen is kept in testdata/screens, to be read by a person. -update writes them anew.
func TestScreens(t *testing.T) {
	inLondon(t)
	want := map[string]bool{}
	for _, c := range decisions() {
		file := filepath.Join("testdata", "screens", c.name+".txt")
		if want[c.name+".txt"] {
			t.Errorf("2 screens are called %s", c.name)
		}
		want[c.name+".txt"] = true
		got := shown(Decide(c.facts, c.o))
		if *update {
			if err := os.WriteFile(file, []byte(got), 0o600); err != nil {
				t.Fatal(err)
			}
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		} else if got != string(b) {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, b)
		}
	}
	files, err := os.ReadDir(filepath.Join("testdata", "screens"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !want[f.Name()] && !strings.HasPrefix(f.Name(), "run-") && !strings.HasPrefix(f.Name(), "command-") { // those have tests of their own
			t.Errorf("%s is no decision's screen", f.Name())
		}
	}
}

// Nothing that a folder is called can do anything to the terminal, or end a line that is to be typed.
func TestDecide_OddNames(t *testing.T) {
	inLondon(t)
	odd := "/srv/my apps/it's\n\x1b[2Jrm"
	in := with(sams(), func(in *hopsfind.Install) { in.DataDir, in.Program = odd+"/data", odd+"/hops" })
	for _, c := range []struct {
		f Facts
		o Options
	}{
		{facts(in), Options{}},
		{change(facts(in, second()), noTerminal), Options{}},
		{facts(with(in, func(in *hopsfind.Install) { in.Kind = hopsfind.UserService })), Options{}},
		{facts(), Options{From: odd}},
		{change(facts(in), noTerminal), Options{From: odd}},
	} {
		c.f.Found.Installs = slices.Clone(c.f.Found.Installs)
		if c.o.From != "" && len(c.f.Found.Installs) > 0 {
			c.f.Found.Installs[0].How = append(slices.Clone(c.f.Found.Installs[0].How), hopsfind.FromFolder)
		}
		text := shown(Decide(c.f, c.o))
		if strings.ContainsAny(text, "\x1b\x00") || strings.Contains(text, "\nrm") {
			t.Errorf("%q", text)
		}
		if strings.Contains(text, "--from ") && !strings.Contains(text, "<data_folder>") && !strings.Contains(text, `--from $'/srv/my apps/it\'s\n\033[2Jrm`) {
			t.Errorf("the line to type doesn't name the folder:\n%s", text)
		}
	}
}

// A name with a space in it isn't broken over 2 lines.
func TestDecide_NameWithSpaces(t *testing.T) {
	inLondon(t)
	dir := "/srv/" + strings.Repeat("my own apps ", 9) + "hops"
	in := with(sams(), func(in *hopsfind.Install) { in.DataDir = dir })
	if text := Decide(facts(in), Options{}).Screen; !strings.Contains(text, dir) {
		t.Errorf("%s", text)
	}
}

// Measure's own refusal of a link is the one the screen knows.
func TestDecide_RealLinkOut(t *testing.T) {
	inLondon(t)
	data := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(data, "icons")); err != nil {
		t.Fatal(err)
	}
	_, err := Measure(data)
	if err == nil {
		t.Fatal("not refused")
	}
	p := Decide(change(facts(sams()), func(f *Facts) { f.Unfit["/home/sam/HOPS/data"] = err }), Options{})
	if p.Action != Refuse || !strings.Contains(p.Refusal, "sudo rm "+filepath.Join(data, "icons")) {
		t.Errorf("%s\n%s", p.Action, p.Refusal)
	}
}

// A folder with more in it than HOPS's data is never taken for HOPS's, nor any around it. All others are.
func TestDecide_HoldsMore(t *testing.T) {
	inLondon(t)
	for _, c := range []struct {
		data string
		ok   bool
	}{
		{"/home/sam", false}, {"/home", false}, {"/root", false}, {"/opt/hops", false}, {"/opt", false}, {"/", false}, {"/mnt/sam", false},
		{"/home/sam/hops", true}, {"/opt/hops/data", true}, {"/srv/hops", true}, {"/home/samson", true},
	} {
		f := facts(with(sams(), func(in *hopsfind.Install) { in.DataDir = c.data }))
		f.Real["/mnt/sam"] = "/home/sam"
		p := Decide(f, Options{})
		if refused := p.Action == Refuse && strings.Contains(strings.Join(strings.Fields(shown(p)), " "), "holds other things too"); refused == c.ok || p.OnlyHOPS != c.ok {
			t.Errorf("%s: %s, OnlyHOPS %v\n%s", c.data, p.Action, p.OnlyHOPS, shown(p))
		}
	}
	// The standard folder is HOPS's own, whoever has it as a home.
	if p := Decide(change(facts(installed()), func(f *Facts) { f.Homes = []string{"/var/lib/hops"} }), Options{}); p.Action != UpgradeInPlace {
		t.Errorf("the standard folder: %s", p.Action)
	}
	// When the accounts couldn't be read, it goes on, and nobody is told to delete the folder.
	if p := Decide(change(facts(sams()), func(f *Facts) { f.Homes = nil }), Options{}); p.Action != Move || p.OnlyHOPS {
		t.Errorf("not known: %s, OnlyHOPS %v", p.Action, p.OnlyHOPS)
	}
}

// Where there is nothing to do, the line for another HOPS leads to a move of its dashboards.
func TestDecide_AnothersDashboards(t *testing.T) {
	inLondon(t)
	inPlace := size(24)
	f := change(facts(installed(), byHand()), version("/var/lib/hops", "3.2.0"), func(f *Facts) { f.Healthy, f.DataInPlace = true, &inPlace })
	if n := followAll(t, "nothing to do", f, Options{}, Decide(f, Options{}).Screen, "", 1); n != 2 {
		t.Errorf("%d lines followed", n)
	}
	// One that isn't running can't be found: HOPS 3.1.0 doesn't start while this one has its port.
	f.Found.Installs = f.Found.Installs[:1]
	if n := followAll(t, "nothing to do, and nothing found", f, Options{}, Decide(f, Options{}).Screen, "/home/sam/hops/data", 1); n != 2 {
		t.Errorf("nothing found: %d lines followed", n)
	}
}

func TestDecide_StandardPlace(t *testing.T) {
	inLondon(t)
	program := func(p, data, service string) hopsfind.Install {
		return with(installed(), func(in *hopsfind.Install) { in.Program, in.DataDir, in.Service = p, data, service })
	}
	for _, c := range []struct {
		what  string
		found []hopsfind.Install
		want  Action
		data  string // of the one it is
	}{
		{"as install.sh sets it up", []hopsfind.Install{installed()}, UpgradeInPlace, "/var/lib/hops"},
		{"its data put elsewhere with systemctl edit", []hopsfind.Install{program("/opt/hops/hops", "/srv/data", "hops.service")}, UpgradeInPlace, "/srv/data"},
		{"the guide for 2.2.1", []hopsfind.Install{program("/opt/hops/hops-linux-amd64", "/opt/hops/data", "hops.service")}, Move, "/opt/hops/data"},
		{"the same, the program renamed", []hopsfind.Install{program("/opt/hops/hops", "/opt/hops/data", "hops.service")}, Move, "/opt/hops/data"},
		{"another program on the standard data", []hopsfind.Install{program("/usr/local/bin/hops", "/var/lib/hops", "hops.service")}, UpgradeInPlace, "/var/lib/hops"},
		{"2 services of the same program", []hopsfind.Install{program("/opt/hops/hops", "/srv/kids", "kids.service"), installed()}, UpgradeInPlace, "/var/lib/hops"},
		{"2 of the same program, neither the standard one", []hopsfind.Install{program("/opt/hops/hops", "/srv/kids", "kids.service"),
			program("/opt/hops/hops", "/srv/home", "home.service")}, Choose, ""},
	} {
		p := Decide(facts(c.found...), Options{})
		if p.Action != c.want || p.Old != nil && p.Old.DataDir != c.data {
			t.Errorf("%s: %q, %+v\n%s", c.what, p.Action, p.Old, shown(p))
		}
	}
	// The program of an old one that is where the new one goes is kept elsewhere.
	if p := Decide(facts(program("/opt/hops/hops", "/opt/hops/data", "hops.service")), Options{}); !strings.Contains(p.Screen, "your old HOPS is kept in /opt/hops/previous") {
		t.Errorf("%s", p.Screen)
	}
	// The kept copy is beside the data, wherever that is.
	if p := Decide(facts(program("/opt/hops/hops", "/srv/data", "hops.service")), Options{}); !strings.Contains(p.Screen, "/srv/data.previous (24 MB)") {
		t.Errorf("%s", p.Screen)
	}
	// What a computer's root is, everything else follows.
	f := facts(with(installed(), func(in *hopsfind.Install) { in.Program, in.DataDir = "/tmp/x/opt/hops/hops", "/tmp/x/var/lib/hops" }))
	f.Layout.Root = "/tmp/x"
	if p := Decide(f, Options{}); p.Action != UpgradeInPlace {
		t.Errorf("under a root: %q", p.Action)
	}
}

// The service on Linux can't see into anybody's home folder (ProtectHome), so data that is there is moved out of it. A Mac and
// Windows have no such rule.
func TestDecide_DataInAHome(t *testing.T) {
	inLondon(t)
	for _, c := range []struct {
		data, real string
		want       Action
	}{
		{"/home/sam/hops-data", "", Move},
		{"/root/hops-data", "", Move},
		{"/srv/data", "/home/sam/hops-data", Move}, // a link into one
		{"/home/sam/hops-data", "/mnt/disk", Move}, // and one out of one
		{"/srv/data", "", UpgradeInPlace},
		{"/srv/home/data", "", UpgradeInPlace},
		{"/homes/data", "", UpgradeInPlace},
	} {
		in := with(installed(), func(in *hopsfind.Install) { in.DataDir = c.data })
		f := facts(in)
		if c.real != "" {
			f.Real[c.data] = c.real
		}
		p := Decide(f, Options{})
		if p.Action != c.want {
			t.Errorf("%s, really %q: %q, want %q\n%s", c.data, c.real, p.Action, c.want, shown(p))
		}
		if text := strings.Join(strings.Fields(p.Screen), " "); c.want == Move && !strings.Contains(text, "Copy your data to /var/lib/hops (24 MB)") {
			t.Errorf("%s: it isn't moved to the standard folder:\n%s", c.data, p.Screen)
		}
		for _, other := range []System{Mac, Windows} {
			f.Layout.On = other
			f.Found.Installs = []hopsfind.Install{with(in, func(in *hopsfind.Install) { in.Program, in.Service = f.Layout.Program(), f.Layout.Service() })}
			if p := Decide(f, Options{}); p.Action != UpgradeInPlace {
				t.Errorf("%s, system %v: %q\n%s", c.data, other, p.Action, shown(p))
			}
		}
	}
}

// Whatever another HOPS uses of what this install writes over, it is never called left alone.
func TestDecide_InTheWay(t *testing.T) {
	inLondon(t)
	from := func(in hopsfind.Install) hopsfind.Install {
		in.How = append(slices.Clone(in.How), hopsfind.FromFolder)
		return in
	}
	dropIn := func(f *Facts) {
		f.Units["hops.service"] = strings.Replace(unitSams, "/etc/", "/usr/lib/", 1) + "\n# /etc/systemd/system/hops.service.d/a.conf\n[Service]\nNice=5\n"
	}
	sameData := with(second(), func(in *hopsfind.Install) { in.DataDir, in.Enabled = "/home/sam/hops/data", false })
	for _, c := range []struct {
		what string
		f    Facts
		o    Options
		want Action
		says string
	}{
		{"the one to upgrade is in the standard place", facts(sams(), with(installed(), func(in *hopsfind.Install) { in.Service = "home.service" })), Options{}, Refuse, "the service name hops"},
		{"its file is elsewhere", change(facts(sams(), second()), dropIn), Options{Pick: 2}, Refuse, "sudo mv -i /usr/lib/systemd/system/hops.service /usr/lib/systemd/system/hops.service.old"},
		{"the changes too", change(facts(sams(), second()), dropIn), Options{Pick: 2}, Refuse, "sudo mv -i /etc/systemd/system/hops.service.d /etc/systemd/system/hops.service.d.old"},
		{"an account's own service of that name", facts(from(second()), with(byHand(), func(in *hopsfind.Install) { in.Kind, in.Service = hopsfind.UserService, "hops.service" })),
			Options{From: "/srv/hops/data"}, Move, "left alone"},
		{"the same data, off, by another service", facts(byHand(), sameData), Options{}, Move, "Leave it off"},
		{"the same data, off, with the program that is replaced", facts(byHand(), with(sameData, func(in *hopsfind.Install) { in.Program = "/opt/hops/hops" })), Options{}, Refuse, "the program /opt/hops/hops"},
		{"its own service, off, at the end of a link", change(facts(byHand(), with(stopped(sams()), func(in *hopsfind.Install) { in.DataDir, in.Enabled = "/data", false })),
			func(f *Facts) { f.Real["/data"], f.Real["/home/sam/hops/data"] = "/mnt/ssd", "/mnt/ssd" }), Options{}, Move, "kept in /opt/hops/previous"},
	} {
		p := Decide(c.f, c.o)
		if text := strings.Join(strings.Fields(shown(p)), " "); p.Action != c.want || !strings.Contains(text, c.says) {
			t.Errorf("%s: %q\n%s", c.what, p.Action, shown(p))
		}
	}
	// What is kept is said to whoever does it, too.
	if p := Decide(facts(byHand(), with(stopped(sams()), func(in *hopsfind.Install) { in.DataDir, in.Enabled = "/home/sam/hops/data", false })), Options{}); !p.KeepUnit {
		t.Error("the old service's file isn't kept")
	}
	if p := Decide(facts(sams()), Options{}); p.KeepUnit {
		t.Error("the file of the HOPS that is moved is its own, not another's")
	}
	// The installed HOPS's own service, while its program runs by hand, is nothing to speak of.
	own := with(installed(), func(in *hopsfind.Install) { in.PID, in.Enabled = 0, false })
	hand := with(installed(), func(in *hopsfind.Install) { in.Service, in.Kind, in.Enabled = "", hopsfind.ByHand, false })
	if p := Decide(facts(hand, own), Options{}); p.Action != UpgradeInPlace || p.KeepUnit || strings.Contains(p.Screen, "previous, so") {
		t.Errorf("%s", shown(p))
	}
}

// 2 names of 1 folder are 1 folder.
func TestDecide_RealFolders(t *testing.T) {
	inLondon(t)
	inPlace := func(f *Facts) {
		d := size(24)
		f.DataInPlace, f.HasDatabase["/var/lib/hops"] = &d, true
		f.Real["/var/lib/hops"], f.Real["/mnt/ssd/hops"] = "/mnt/ssd/hops", "/mnt/ssd/hops"
		f.Fixed["/var/lib/hops"] = true
	}
	ssd := with(sams(), func(in *hopsfind.Install) { in.DataDir = "/mnt/ssd/hops" })
	for _, c := range []struct {
		what string
		f    Facts
		o    Options
		want Action
	}{
		{"--from the folder a link leads to", change(facts(onlyFolder("/mnt/ssd/hops")), inPlace), Options{From: "/mnt/ssd/hops"}, UseDataInPlace},
		{"a HOPS that uses it by its own name", change(facts(ssd), inPlace), Options{}, UpgradeInPlace},
		{"2 on 1 folder, both on", change(facts(ssd, with(second(), func(in *hopsfind.Install) { in.DataDir = "/var/lib/hops" })), inPlace), Options{}, Refuse},
		{"the kept copy by another name", change(facts(onlyFolder("/mnt/old")), func(f *Facts) { f.Real["/mnt/old"] = "/var/lib/hops.previous" }), Options{From: "/mnt/old"}, Refuse},
		{"a set-aside copy", facts(onlyFolder("/var/lib/hops.set-aside-20261227")), Options{From: "/var/lib/hops.set-aside-20261227"}, Move},
		{"inside the folder a link leads to", change(facts(with(sams(), func(in *hopsfind.Install) { in.DataDir = "/mnt/ssd/hops/data" })), inPlace), Options{}, Refuse},
	} {
		p := Decide(c.f, c.o)
		if p.Action != c.want {
			t.Errorf("%s: %q, want %q\n%s", c.what, p.Action, c.want, shown(p))
		}
		if c.want == UpgradeInPlace && !strings.Contains(p.Screen, "/var/lib/hops.previous") {
			t.Errorf("%s: the copy isn't beside the standard folder\n%s", c.what, p.Screen)
		}
	}
}

// No HOPS is upgraded unless its data is known to be there.
func TestDecide_NoDatabase(t *testing.T) {
	inLondon(t)
	dir := "/var/lib/hops"
	inPlace := func(f *Facts) { d := size(24); f.DataInPlace = &d }
	for what, f := range map[string]Facts{
		"move":     change(facts(sams()), empty("/home/sam/HOPS/data")),
		"upgrade":  change(facts(installed()), empty(dir)),
		"repair":   change(facts(stopped(installed())), version(dir, "3.2.0"), empty(dir)),
		"in place": change(facts(), inPlace, empty(dir)),
	} {
		for told := range 2 {
			if told == 1 {
				f = change(f, func(f *Facts) { clear(f.HasDatabase) })
			}
			for _, o := range []Options{{}, {Yes: true}} {
				if p := Decide(f, o); p.Action != Refuse || !strings.Contains(strings.Join(strings.Fields(p.Refusal), " "), "Nothing was changed") {
					t.Errorf("%s, told %d, %+v: %q\n%s", what, 1-told, o, p.Action, shown(p))
				}
			}
		}
	}
}

// One that somebody who had signed in started by hand is like any other started by hand.
func TestDecide_SignedIn(t *testing.T) {
	inLondon(t)
	for _, service := range []string{"ssh.service", "sshd.service", "sshd@3-192.0.2.1:22-192.0.2.9:5000.service", "getty@tty1.service"} {
		in := with(byHand(), func(in *hopsfind.Install) { in.StartedBy, in.StartedByEnabled = service, true })
		p := Decide(facts(in), Options{})
		if p.Action != Move || p.Old == nil || p.Old.StartedBy != "" || !strings.Contains(p.Screen, "It was started by hand") {
			t.Errorf("%s: %q, %+v\n%s", service, p.Action, p.Old, shown(p))
		}
	}
}

// A copy that was never finished is made complete first, by the same command.
func TestDecide_NeverFinished(t *testing.T) {
	inLondon(t)
	dir := "/var/lib/hops"
	never := func(f *Facts) { f.Unfit[dir] = neverFinished(dir) }
	for what, f := range map[string]Facts{
		"move":       change(facts(sams()), never),
		"in place":   change(facts(installed()), never, empty(dir)),
		"no program": change(facts(), never),
		"repair":     change(facts(stopped(installed())), version(dir, "3.2.0"), never),
	} {
		if p := Decide(f, Options{}); p.Action != FinishCopy || p.Settle != dir || p.Screen == "" {
			t.Errorf("%s: %q, %q\n%s", what, p.Action, p.Settle, shown(p))
		}
	}
}

// A % in a name is a % on the screen.
func TestDecide_Percent(t *testing.T) {
	inLondon(t)
	in := with(byHand(), func(in *hopsfind.Install) {
		in.Program, in.User, in.StartedBy = "/srv/100%s/hops", "sam%d", "a%s.service"
	})
	other := func(change func(*hopsfind.Install)) Facts {
		x := with(in, change)
		x.DataDir = "/var/lib/hops"
		return facts(with(second(), func(in *hopsfind.Install) { in.How = []string{hopsfind.FromFolder} }), x)
	}
	for _, f := range []Facts{
		facts(in),
		facts(with(in, func(in *hopsfind.Install) { in.StartedByUserService = true })),
		facts(with(in, func(in *hopsfind.Install) { in.Kind, in.Service = hopsfind.UserService, "a%s.service" })),
		other(func(*hopsfind.Install) {}),
		other(func(in *hopsfind.Install) { in.StartedByUserService = true }),
		other(func(in *hopsfind.Install) { in.Kind, in.Service = hopsfind.UserService, "a%s.service" }),
	} {
		o := Options{}
		if len(f.Found.Installs) > 1 {
			o.From = "/srv/hops/data"
		}
		if p := Decide(f, o); p.Action != Refuse || strings.Contains(shown(p), "%!") || !strings.Contains(shown(p), "100%s") {
			t.Errorf("%q\n%s", p.Action, shown(p))
		}
	}
}

// Every line that repeats this command has --yes when that was typed.
func TestDecide_YesIsRepeated(t *testing.T) {
	inLondon(t)
	full := func(f *Facts) { f.Free["/var/lib"] = 0 }
	for _, f := range []Facts{change(facts(sams()), full), change(facts(), full), change(facts(), func(f *Facts) { f.PortHolder[""] = "nginx" })} {
		if p := Decide(f, Options{Yes: true}); !strings.Contains(p.Refusal, theLine+" -s -- --yes\n") {
			t.Errorf("%s", shown(p))
		}
		if p := Decide(f, Options{}); strings.Contains(p.Refusal, "--yes") {
			t.Errorf("%s", shown(p))
		}
	}
}

// An address that was asked for is never passed over, also when there is nothing else to do.
func TestDecide_Host(t *testing.T) {
	inLondon(t)
	fine := func(f *Facts) { f.Versions["/var/lib/hops"], f.Healthy = "3.2.0", true }
	only := with(installed(), func(in *hopsfind.Install) { in.Host = "::1" })
	for _, c := range []struct {
		what string
		f    Facts
		o    Options
		want Action
		host string
	}{
		{"new", facts(), Options{Host: "192.0.2.20"}, FreshInstall, "192.0.2.20"},
		{"a name", facts(), Options{Host: "home.example"}, FreshInstall, "home.example"},
		{"IPv6 in brackets", facts(), Options{Host: "[2001:db8::1]"}, FreshInstall, "[2001:db8::1]"},
		{"an option instead", facts(), Options{Host: "--yes"}, Refuse, ""},
		{"it runs, on every address", change(facts(installed()), fine), Options{Host: "192.0.2.20"}, Repair, "192.0.2.20"},
		{"it runs, on that one", change(facts(only), fine), Options{Host: "[::1]"}, Nothing, "::1"},
		{"it runs, not asked", change(facts(only), fine), Options{}, Nothing, "::1"},
	} {
		if p := Decide(c.f, c.o); p.Action != c.want || p.Host != c.host && c.want != Nothing {
			t.Errorf("%s: %q, %q\n%s", c.what, p.Action, p.Host, shown(p))
		}
	}
}

// --yes answers "Go ahead?", but not a question about something the admin can't have known of.
func TestDecide_Yes(t *testing.T) {
	inLondon(t)
	yes := Options{Yes: true}
	for _, f := range []Facts{facts(), facts(sams()), facts(installed())} {
		if p := Decide(f, yes); p.Question != "" || p.Refusal != "" {
			t.Errorf("%s", shown(p))
		}
	}
	if p := Decide(change(facts(sams()), blocked), yes); p.Question == "" {
		t.Error("it couldn't look everywhere, and didn't ask")
	}
	if p := Decide(facts(sams(), second()), yes); p.Action != Choose || p.Question == "" {
		t.Errorf("2 found: %s", shown(p))
	}
}

func TestDecide_Needs(t *testing.T) {
	inLondon(t)
	const base = 270 * mb // the program and 200 MB
	other := func(f *Facts) { d := size(9); f.DataInPlace = &d }
	backups := func(dir string) func(*Facts) {
		return func(f *Facts) {
			s := size(2050)
			s.Backups = 2000 * mb
			f.Sizes[dir] = s
		}
	}
	fixed := func(target, beside string) func(*Facts) {
		return func(f *Facts) {
			f.Fixed["/var/lib/hops"] = true
			if target != "" {
				f.Disks["/var/lib/hops"], f.Disks["/var/lib"] = target, beside
			}
		}
	}
	free := func(folder string, n int64) func(*Facts) { return func(f *Facts) { f.Free[folder] = n } }
	for _, c := range []struct {
		what   string
		f      Facts
		need   int64
		folder string // where it is needed
	}{
		{"new", facts(), base, "/var/lib"},
		{"move", facts(sams()), 2*24*mb + base, "/var/lib"},
		{"upgrade", facts(installed()), 2*24*mb + base, "/var/lib"},
		{"move to a disk of its own", change(facts(sams()), fixed("/var/lib/hops", "/")), 2*24*mb + base, "/var/lib/hops"},
		{"the same, other data there", change(facts(sams()), fixed("/var/lib/hops", "/"), other), 2*24*mb + base, "/var/lib/hops"},
		{"a link to the same disk", change(facts(sams()), fixed("/", "/")), 3*24*mb + base, "/var/lib/hops"},
		{"a link to the same disk, other data there", change(facts(sams()), fixed("/", "/"), other), (3*24+9)*mb + base, "/var/lib/hops"},
		{"which disk isn't known", change(facts(sams()), fixed("", ""), other), (3*24+9)*mb + base, "/var/lib/hops"},
		{"upgrade on a disk of its own", change(facts(installed()), fixed("/var/lib/hops", "/")), 2*24*mb + base, "/var/lib/hops"},
		// HOPS doesn't write its old backups again; the copies on the way have them.
		{"move, many backups", change(facts(sams()), backups("/home/sam/HOPS/data")), (2050+50)*mb + base, "/var/lib"},
		{"upgrade, many backups", change(facts(installed()), backups("/var/lib/hops")), (2050+50)*mb + base, "/var/lib"},
		{"a link to the same disk, many backups", change(facts(installed()), backups("/var/lib/hops"), fixed("/", "/")), (2050+50+2*2050)*mb + base, "/var/lib/hops"},
	} {
		if p := Decide(change(c.f, free(c.folder, c.need)), Options{Yes: true}); p.NeedBytes != c.need || p.Refusal != "" {
			t.Errorf("%s: needs %d MB, want %d MB\n%s", c.what, p.NeedBytes/mb, c.need/mb, p.Refusal)
		}
		if p := Decide(change(c.f, free(c.folder, c.need-1)), Options{Yes: true}); p.Action != Refuse || !strings.Contains(p.Refusal, "holds "+c.folder+".") {
			t.Errorf("%s, 1 byte short: %s", c.what, shown(p))
		}
	}
	// A computer with 2,050 MB of data, 2,000 MB of it backups, and 3,339 MB free has room; one with 2,200 MB doesn't.
	many := change(facts(sams()), backups("/home/sam/HOPS/data"))
	if p := Decide(change(many, free("/var/lib", 3339*mb)), Options{}); p.Action != Move || p.Refusal != "" || p.DataSize != 2050*mb {
		t.Errorf("%s\nDataSize %d", shown(p), p.DataSize)
	}
	if p := Decide(change(many, free("/var/lib", 2200*mb)), Options{}); p.Action != Refuse || !strings.Contains(p.Refusal, "2,370 MB") {
		t.Errorf("%s", shown(p))
	}
	// Each folder's need has its own reason.
	if p := Decide(change(facts(sams()), free("/opt/hops", mb)), Options{}); strings.Contains(p.Refusal, "copy of your data") || !strings.Contains(p.Refusal, "/opt/hops") {
		t.Errorf("%s", shown(p))
	}
	// The folder beside such a disk needs room of its own, as every copy is made there first.
	for _, c := range []struct {
		what string
		f    Facts
		need int64
	}{
		{"upgrade", facts(installed()), 48},
		{"move", facts(sams()), 24},
		{"move, other data there", change(facts(sams()), other), 24 + 9},
	} {
		f := change(c.f, fixed("/var/lib/hops", "/"), free("/var/lib", c.need*mb-1))
		if p := Decide(f, Options{}); p.Action != Refuse || !strings.Contains(strings.Join(strings.Fields(p.Refusal), " "), "holds /var/lib. This needs "+strconv.FormatInt(c.need, 10)+" MB there") {
			t.Errorf("%s: %s", c.what, shown(p))
		}
		if p := Decide(change(f, free("/var/lib", c.need*mb)), Options{}); p.Action == Refuse {
			t.Errorf("%s, with just enough: %s", c.what, shown(p))
		}
	}
}

func TestNotCarried(t *testing.T) {
	inLondon(t)
	unit := func(text string) func(*Facts) { return func(f *Facts) { f.Units["hops.service"] = text } }
	dropIn := "\n# /etc/systemd/system/hops.service.d/override.conf\n[Service]\nExecStart=\nExecStart=/opt/hops/hops --data /var/lib/hops --host 127.0.0.1\nMemoryMax=300M\n"
	guide := strings.NewReplacer("User=sam", "User=hops", "/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data",
		"/opt/hops/hops-linux-amd64 --port 8080 --data /opt/hops/data --frontend /opt/hops/frontend/build", "/home/sam/HOPS/backend", "/opt/hops").Replace(unitSams)
	for _, c := range []struct {
		what string
		f    Facts
		want []string
	}{
		{"install-service.sh", facts(sams()), nil},
		{"install.sh", facts(installed()), nil},
		{"the guide for HOPS 1 and 2", change(facts(with(sams(), func(in *hopsfind.Install) {
			in.Program, in.DataDir = "/opt/hops/hops-linux-amd64", "/opt/hops/data"
			in.Args = strings.Fields("--port 8080 --data /opt/hops/data --frontend /opt/hops/frontend/build")
		})), unit(guide)), nil},
		{"another port for HOPS 1", facts(with(sams(), func(in *hopsfind.Install) { in.Args = append(in.Args, "--port", "9000") })), []string{"--port 9000"}},
		{"words of its own", facts(with(sams(), func(in *hopsfind.Install) { in.Args = append(in.Args, "--quiet=yes", "home") })), []string{"--quiet=yes", "home"}},
		{"our own, changed with systemctl edit", change(facts(installed()), unit(unitOurs+dropIn)), nil},
		{"our own, its data put elsewhere", change(facts(with(installed(), func(in *hopsfind.Install) { in.DataDir = "/srv/data" })),
			unit(unitOurs+strings.Replace(dropIn, "MemoryMax=300M", "ReadWritePaths=/srv/data", 1))), nil},
		{"our own, its file changed", change(facts(installed()), unit(strings.Replace(unitOurs, "UMask=0027", "UMask=0022\nNice=5", 1)+dropIn)), []string{"UMask=0022", "Nice=5"}},
		{"another's, changed with systemctl edit", change(facts(sams()), unit(unitSams+dropIn)), []string{"MemoryMax=300M"}},
		{"waits for a disk", change(facts(sams()), unit(strings.Replace(unitSams, "After=network.target", "After=network.target mnt-data.mount", 1))),
			[]string{"After=network.target mnt-data.mount"}},
		{"carried on over lines", change(facts(sams()), unit(strings.Replace(unitSams, "Restart=always", "ExecStartPre=/bin/sh \\\n  -c true\nRestart=always", 1))),
			[]string{"ExecStartPre=/bin/sh (not shown here)"}},
		{"taken back", change(facts(sams()), unit(unitSams+"[Service]\nNice=5\nNice=\n")), nil},
		{"a script", change(facts(sams()), unit(strings.Replace(unitSams, "ExecStart=/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data", "ExecStart=/home/sam/start.sh", 1))),
			[]string{"ExecStart=/home/sam/start.sh"}},
		{"a wrapper", change(facts(sams()), unit(strings.Replace(unitSams, "ExecStart=", `ExecStart=/bin/sh -c "mount /mnt/x; exec `, 1))),
			[]string{"ExecStart=/bin/sh (not shown here)"}},
		{"in quotes, with a sign before it", change(facts(sams()), unit(strings.Replace(unitSams, "ExecStart=/home/sam/HOPS/backend/hops", `ExecStart=-"/home/sam/HOPS/backend/hops"`, 1))), nil},
		{"passwords in the environment", change(facts(sams()), unit(strings.Replace(unitSams, "RestartSec=5\n",
			"RestartSec=5\nEnvironment=DB_PWD=hunter2 \"HTTPS_PROXY=http://sam:pw@192.0.2.1:3128\" 'A=b c' spare word\n", 1))),
			[]string{"Environment=DB_PWD=(not shown here) HTTPS_PROXY=(not shown here) A=(not shown here) (not shown here) (not shown here)"}},
		{"a password in an address", change(facts(sams()), unit(strings.Replace(unitSams, "RestartSec=5\n", "RestartSec=5\nExecStartPre=/usr/bin/curl http://sam:pw@192.0.2.1/x\n", 1))),
			[]string{"ExecStartPre=/usr/bin/curl (not shown here)"}},
		{"passwords in what else is run", change(facts(sams()), unit(strings.Replace(unitSams, "RestartSec=5\n", "RestartSec=5\nExecStartPre=/usr/bin/curl -u sam:pw http://192.0.2.1/x\nExecStopPost=-/usr/bin/mysql -ppw\nExecReload=\"/srv/my apps/x\" pw\n", 1))),
			[]string{"ExecStartPre=/usr/bin/curl (not shown here)", "ExecStopPost=-/usr/bin/mysql (not shown here)", `ExecReload="/srv/my apps/x" (not shown here)`}},
		{"a password in a word of its own", facts(with(sams(), func(in *hopsfind.Install) { in.Args = append(in.Args, "--proxy", "http://sam:pw@192.0.2.1") })),
			[]string{"--proxy http://(not shown here)@192.0.2.1"}},
		{"our own, as this program writes it", change(facts(installed()), unit(strings.Replace(unitOurs, "# Written by HOPS install.sh (unit template 2).", writtenByHOPS+` ("hops install", service file 3).`, 1)+dropIn)), nil},
	} {
		p := Decide(c.f, Options{})
		if !slices.Equal(p.NotCarried, c.want) {
			t.Errorf("%s: %q, want %q", c.what, p.NotCarried, c.want)
		}
		for _, w := range c.want {
			if !strings.Contains(p.Screen, "    "+w+"\n") {
				t.Errorf("%s: %q isn't on the screen:\n%s", c.what, w, p.Screen)
			}
		}
	}
	if p := Decide(facts(with(sams(), func(in *hopsfind.Install) { in.Host = "0.0.0.0" })), Options{}); p.Host != "0.0.0.0" || !strings.Contains(p.Screen, "every address") {
		t.Errorf("%q\n%s", p.Host, p.Screen)
	}
}

func TestNewer(t *testing.T) {
	order := []string{"2.2.1", "3.1.0", "3.2.0-dev.9", "3.2.0-dev.10", "3.2.0-rc1", "3.2.0-rc2", "3.2.0-rc10", "3.2.0", "3.2.1", "3.10.0", "10.0.0"}
	for i, a := range order {
		for j, b := range order {
			if newer, known := Newer(a, b); newer != (i > j) || !known {
				t.Errorf("Newer(%s, %s) = %v, %v", a, b, newer, known)
			}
		}
	}
	for _, same := range [][2]string{{"v3.2.0", "3.2.0"}, {"3.2.0+abc", "3.2.0"}} {
		if newer, known := Newer(same[0], same[1]); newer || !known {
			t.Errorf("%v: %v, %v", same, newer, known)
		}
	}
	for _, odd := range []string{"", "dev", "3.2", "3.2.0.1", "3.2.x", "99999999999.0.0", "3.2.0-", "3.2.0 beta"} {
		if newer, known := Newer(odd, "3.2.0"); newer || known {
			t.Errorf("Newer(%q, 3.2.0) = %v, %v", odd, newer, known)
		}
		if newer, known := Newer("3.2.0", odd); newer || known {
			t.Errorf("Newer(3.2.0, %q) = %v, %v", odd, newer, known)
		}
	}
	// A version that isn't one can't be called newer: HOPS itself refuses data it can't use.
	if p := Decide(change(facts(installed()), version("/var/lib/hops", "home-made")), Options{}); p.Action != UpgradeInPlace {
		t.Errorf("%s", shown(p))
	}
}

// Decide changes none of what it is given.
func TestDecide_LeavesFactsAlone(t *testing.T) {
	f := facts(sams(), second())
	before := slices.Clone(f.Found.Installs)
	free := maps.Clone(f.Free)
	Decide(f, Options{Pick: 1})
	for i, in := range f.Found.Installs {
		if in.DataDir != before[i].DataDir {
			t.Errorf("number %d changed", i+1)
		}
	}
	if !maps.Equal(free, f.Free) {
		t.Error("Free changed")
	}
}

// The service hops that was there never decides how the new HOPS starts: with a --data of its own it would open an empty
// folder. Only one that an installer wrote, for the data the new HOPS uses, stays.
func TestDecide_OldServiceNotInForce(t *testing.T) {
	inLondon(t)
	off := func(in hopsfind.Install) hopsfind.Install {
		in.PID, in.Enabled = 0, false
		return in
	}
	dataInPlace := func(f *Facts) {
		d := size(24)
		f.DataInPlace, f.HasDatabase["/var/lib/hops"] = &d, true
	}
	unknown := off(with(sams(), func(in *hopsfind.Install) {
		in.Program, in.DataDir, in.Args = "/usr/local/bin/hops", "", []string{"--data", "%h/x"}
	}))
	diskAway := off(with(installed(), func(in *hopsfind.Install) { in.DataDir = "/mnt/disk/hops" }))
	for _, c := range []struct {
		what string
		f    Facts
		from string
		want Action
		keep bool
	}{
		{"a: its folder is only filled in when it starts", change(facts(unknown, onlyFolder("/var/lib/hops")), dataInPlace), "/var/lib/hops", UseDataInPlace, true},
		{"b: its data is on a disk that is away, --from the standard folder", change(facts(diskAway, onlyFolder("/var/lib/hops")), dataInPlace, empty("/mnt/disk/hops")), "/var/lib/hops", UseDataInPlace, true},
		{"b: the same, --from another folder", change(facts(diskAway, onlyFolder("/srv/x")), empty("/mnt/disk/hops")), "/srv/x", Move, true},
		{"it is for the standard folder, which is empty", change(facts(off(installed()), onlyFolder("/srv/x")), empty("/var/lib/hops")), "/srv/x", Move, false},
	} {
		p := Decide(c.f, Options{From: c.from})
		text := strings.Join(strings.Fields(p.Screen), " ")
		if p.Action != c.want || p.KeepUnit != c.keep || strings.Contains(text, "left alone") || c.keep != strings.Contains(text, "kept in /opt/hops/previous") {
			t.Errorf("%s: %q, KeepUnit %v, want %q, %v\n%s", c.what, p.Action, p.KeepUnit, c.want, c.keep, shown(p))
		}
	}
}

// A line that has a --host nobody typed is followed by why, and nothing else is.
func TestDecide_HostIsSaidUnderItsLine(t *testing.T) {
	inLondon(t)
	seen := 0
	for _, c := range decisions() {
		if c.o.Host != "" {
			continue
		}
		c.facts.Found.Installs = slices.Clone(c.facts.Found.Installs)
		for i := range c.facts.Found.Installs {
			if in := &c.facts.Found.Installs[i]; in.Host == "" && in.Program != "" && in.Kind != hopsfind.InContainer {
				in.Host = "192.0.2." + strconv.Itoa(50+i)
			}
		}
		var parts []string // the lines to type, and the sentence
		for text := range strings.Lines(Decide(c.facts, c.o).Refusal) {
			at, said := strings.Index(text, "curl -fsSL"), strings.Contains(text, "The line has --host ")
			if said && (len(parts) == 0 || !strings.Contains(parts[len(parts)-1], " --host "+strings.Fields(text)[4]+" ")) {
				t.Errorf("%s: this isn't under its line: %s", c.name, text)
			}
			if said {
				seen++
			}
			if at >= 0 || said {
				parts = append(parts, strings.TrimSpace(text)+" ")
			}
		}
		for i, part := range parts {
			if strings.HasPrefix(part, "curl") && strings.Contains(part, " --host ") && !strings.Contains(part, "--host <address>") && !strings.Contains(part, "--host 0.0.0.0") &&
				(i+1 == len(parts) || strings.HasPrefix(parts[i+1], "curl")) {
				t.Errorf("%s: it doesn't say why this has a --host: %s", c.name, part)
			}
		}
	}
	if seen < 20 {
		t.Errorf("said %d times", seen)
	}
}

// A new HOPS is only installed when it is known that there is no data in the standard folder.
func TestDecide_NewOnlyWithoutData(t *testing.T) {
	inLondon(t)
	for what, change := range map[string]func(*Facts){
		"not told": func(f *Facts) { delete(f.HasDatabase, "/var/lib/hops") },
		"there":    func(f *Facts) { f.HasDatabase["/var/lib/hops"] = true },
	} {
		f := facts()
		change(&f)
		for _, o := range []Options{{}, {Yes: true}} {
			if p := Decide(f, o); p.Action != Refuse || !strings.Contains(p.Refusal, "Nothing was") {
				t.Errorf("%s: %q\n%s", what, p.Action, shown(p))
			}
		}
	}
}

func TestStartOf(t *testing.T) {
	for line, want := range map[string][2]string{
		"/opt/hops/hops --data /var/lib/hops":                           {"/opt/hops/hops", "/var/lib/hops"},
		`-"/opt/hops/hops" -data="/srv/my data" --host 192.0.2.1`:       {"/opt/hops/hops", "/srv/my data"},
		"/opt/hops/hops --data=/srv/a --data /srv/b":                    {"/opt/hops/hops", "/srv/b"},
		"/opt/hops/hops --data %h/data":                                 {"/opt/hops/hops", ""},
		"/opt/hops/hops --data ${WHERE}":                                {"/opt/hops/hops", ""},
		"/opt/hops/hops":                                                {"/opt/hops/hops", ""},
		"/opt/hops/hops --data":                                         {"/opt/hops/hops", ""},
		"/bin/true\nExecStart=\nExecStart=/opt/hops/hops --data /srv/a": {"/opt/hops/hops", "/srv/a"},
		"": {"", ""},
	} {
		if program, data := startOf("[Service]\nExecStart=" + line + "\n"); program != want[0] || data != want[1] {
			t.Errorf("%s: %q, %q", line, program, data)
		}
	}
}
