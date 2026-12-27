//go:build !windows

package selfinstall

import (
	"errors"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

var update = flag.Bool("update", false, "write the screens in testdata/screens as they are now, to be read")

const (
	mb   = 1 << 20
	line = "curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash"
)

var lastChanged = time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC)

func size(n int64) Tree {
	return Tree{Files: 40, Bytes: (n - 1) * mb, Newest: lastChanged, Room: n * mb}
}

// The service files of the released HOPS versions, as "systemctl cat" shows them.
const (
	unitMoved = `# /etc/systemd/system/hops.service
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
	unitInstalled = `# /etc/systemd/system/hops.service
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
		Unfit: map[string]error{}, Units: map[string]string{}, Fixed: map[string]bool{}, Disks: map[string]string{},
		Free:  map[string]int64{"/var/lib": 9000 * mb, "/var/lib/hops": 9000 * mb, "/opt/hops": 9000 * mb},
		Ports: map[string]int{}, PortHolder: map[string]string{},
		Self: "3.2.0", SelfSize: 70 * mb, HasTerminal: true}
	for _, in := range found {
		if in.DataDir == "" {
			continue
		}
		f.Sizes[in.DataDir] = size(24)
		f.Ports[in.DataDir] = 8080
		if in.PID != 0 {
			f.Versions[in.DataDir] = "3.1.0"
		}
		if in.Service == "hops.service" && in.Program == "/opt/hops/hops" {
			f.Units[in.Service] = unitInstalled
		} else if in.Service == "hops.service" {
			f.Units[in.Service] = unitMoved
		} else if in.Service != "" {
			f.Units[in.Service] = strings.ReplaceAll(unitMoved, "/home/sam/HOPS/backend", "/srv/hops")
		}
	}
	return f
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

func unfinishedAt(kind Action, s Stage) func(*Facts) {
	return func(f *Facts) {
		r := Record{Kind: string(kind), FromVersion: "3.1.0", ToVersion: "3.2.0", Old: sams(), Data: "/var/lib/hops", Stage: s, At: lastChanged}
		if kind == FreshInstall || kind == UseDataInPlace {
			r.Old, r.FromVersion = hopsfind.Install{}, ""
		}
		f.Record = &r
	}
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
		f.DataInPlace = &other
	}
	dataOnly := func(f *Facts) { f.DataInPlace = &Tree{Files: 40, Newest: lastChanged, Room: 24 * mb} }
	broken := version("/var/lib/hops", "3.2.0")
	from := func(dir string) Options { return Options{From: dir} }

	return []decision{
		// The spec's 2 screens in full, then its table "The other screens, in short".
		{name: "move", facts: facts(sams()), want: Move, asks: true},
		{name: "nothing-to-do", facts: change(facts(installed()), broken, func(f *Facts) { f.Healthy = true }), want: Nothing},
		{name: "nothing-to-do-not-at-start", facts: change(facts(with(installed(), func(in *hopsfind.Install) { in.Enabled = false })), broken, func(f *Facts) { f.Healthy = true }),
			want: Nothing, says: []string{"sudo systemctl enable hops"}},
		{name: "upgrade", facts: facts(installed()), want: UpgradeInPlace, asks: true,
			says: []string{"Found HOPS 3.1.0 in /opt/hops", "Copy your data to /var/lib/hops.previous (24 MB)"}},
		{name: "repair-not-running", facts: change(facts(stopped(installed())), broken), want: Repair, asks: true,
			says: []string{"isn't running", "Your data isn't changed"}, saysNo: []string{"Copy your data", "Stop HOPS"}},
		{name: "repair-not-answering", facts: change(facts(installed()), broken), want: Repair, asks: true,
			says: []string{"isn't answering"}},
		{name: "repair-started-by-hand", facts: change(facts(with(installed(), func(in *hopsfind.Install) { in.Service, in.Kind, in.Enabled = "", hopsfind.ByHand, false })),
			broken, func(f *Facts) { f.Healthy = true }), want: Repair, asks: true, says: []string{"isn't run by the service hops"}},
		{name: "newer", facts: change(facts(installed()), version("/var/lib/hops", "3.3.0")), want: Refuse,
			says: []string{"This computer has HOPS 3.3.0, which is newer", "Nothing was changed", "sudo /opt/hops/hops go-back"}},
		{name: "newer-elsewhere", facts: change(facts(sams()), version("/home/sam/HOPS/data", "3.3.0")), want: Refuse,
			says: []string{"which is newer", "Nothing was changed"}, saysNo: []string{"go-back"}},
		{name: "new-install", facts: facts(), want: FreshInstall, asks: true,
			says: []string{"No HOPS was found on this computer, so this installs a new one."}},
		{name: "choose", facts: facts(sams(), second()), want: Choose, asks: true,
			says: []string{"1. HOPS 3.1.0 in /home/sam/HOPS/backend", "2. HOPS in /srv/hops", "last changed on 27 December 2026 at 14:05",
				"Type its number, or q to stop."}},
		{name: "choose-no-such-number", facts: facts(sams(), second()), o: Options{Pick: 5}, want: Choose, asks: true, says: []string{"no number 5"}},
		{name: "choose-picked-name-taken", facts: facts(sams(), second()), o: Options{Pick: 2}, want: Refuse, says: []string{
			"another HOPS already uses that name: HOPS 3.1.0 in /home/sam/HOPS/backend", "Nothing was changed", line + " -s -- --from /home/sam/HOPS/data",
			"sudo mv /etc/systemd/system/hops.service /etc/systemd/system/hops-other.service", "sudo systemctl enable --now hops-other.service",
			line + " -s -- --from /srv/hops/data"}, saysNo: []string{"hops.service.d"}},
		{name: "choose-picked", facts: facts(with(sams(), func(in *hopsfind.Install) { in.Service = "home.service" }), second()), o: Options{Pick: 2}, want: Move, asks: true,
			says: []string{"Found HOPS in /srv/hops", "left alone: HOPS 3.1.0 in /home/sam/HOPS/backend", "The new service is called hops"}},
		{name: "data-without-program", facts: change(facts(), dataOnly), want: UseDataInPlace, asks: true,
			says: []string{"Found your HOPS data in /var/lib/hops, last changed on 27 December 2026, but no HOPS program", "/var/lib/hops.previous"}},
		{name: "move-other-data-in-place", facts: change(facts(sams()), otherData), want: Move, asks: true,
			says: []string{"last changed on 5 March 2026 at 09:30", "hops.set-aside-", "until step 6 is done"}},
		{name: "upgrade-and-another", facts: facts(installed(), with(sams(), func(in *hopsfind.Install) { in.Service = "home.service" })), want: UpgradeInPlace, asks: true,
			says: []string{"Found HOPS 3.1.0 in /opt/hops", "left alone: HOPS 3.1.0 in /home/sam/HOPS/backend"}},
		{name: "upgrade-one-of-2-services", facts: facts(installed(), with(installed(), func(in *hopsfind.Install) {
			in.Service, in.DataDir, in.PID = "kids.service", "/srv/kids", 641
		})), want: UpgradeInPlace, asks: true, says: []string{"another HOPS that uses the same program, with its data in /srv/kids. It runs as the service kids. It is upgraded too"}},
		{name: "container", facts: facts(container()), want: Refuse,
			says: []string{"HOPS runs in a container on this computer.", "docker compose pull", "pct enter <container ID>", "Change <container ID>", "| bash"}},
		{name: "container-with-its-data-in-place", facts: change(facts(container()), dataOnly), want: Refuse},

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
		}), want: FreshInstall, asks: true, says: []string{"/mnt/disk/hops/hops", "connect the disk", "is replaced", "Go ahead anyway?"}},
		{name: "program-not-there-no-terminal", facts: change(facts(), noTerminal, func(f *Facts) {
			f.Found.Looked = []string{"service hops.service: its program isn't there (/mnt/disk/hops/hops)"}
		}), o: Options{Yes: true}, want: Refuse, says: []string{"/mnt/disk/hops/hops"}, saysNo: []string{"answer n"}},
		{name: "port-taken", facts: change(facts(), func(f *Facts) { f.PortHolder[""] = "nginx (process 700)" }), want: Refuse,
			says: []string{"nginx (process 700)", "8080", "Nothing was changed"}},
		{name: "port-taken-upgrade", facts: change(facts(stopped(sams())), func(f *Facts) {
			f.PortHolder["/home/sam/HOPS/data"], f.Ports["/home/sam/HOPS/data"] = "nginx (process 700)", 9000
		}), want: Refuse, says: []string{"nginx (process 700)", "9000", "Nothing was changed"}},

		// Nobody at the keyboard.
		{name: "move-no-terminal", facts: change(facts(sams()), noTerminal), want: Refuse, says: []string{"Nothing was changed", line + " -s -- --yes"}},
		{name: "move-no-terminal-yes", facts: change(facts(sams()), noTerminal), o: Options{Yes: true}, want: Move},
		{name: "choose-no-terminal", facts: change(facts(sams(), second()), noTerminal), o: Options{Yes: true}, want: Refuse,
			says: []string{line + " -s -- --from /home/sam/HOPS/data --yes", line + " -s -- --from /srv/hops/data --yes"}},
		{name: "choose-no-terminal-folder-unknown", facts: change(facts(sams(), unknownFolder), unknownWhy, noTerminal), want: Refuse,
			says: []string{line + " -s -- --from /home/sam/HOPS/data --yes", "data folder has to be found first"}},
		{name: "new-install-no-terminal", facts: change(facts(), noTerminal), want: FreshInstall, saysNo: []string{"answer n"}},
		{name: "upgrade-no-terminal", facts: change(facts(installed()), noTerminal), want: UpgradeInPlace},

		// A HOPS that this command can't stop, or whose data it can't know or copy.
		{name: "account-service", facts: facts(userService), want: Refuse, says: []string{"signed in as the account sam and without sudo",
			"systemctl --user disable --now hops.service", line + " -s -- --from /home/sam/hops/data", "Nothing was changed"}},
		{name: "started-by-a-service", facts: facts(startedBy("start.service", true, false)), want: Refuse, says: []string{
			"sudo systemctl disable --now start.service", "sudo kill 903", line + " -s -- --from /home/sam/hops/data", "Nothing was changed"}},
		{name: "started-by-an-account-service", facts: facts(startedBy("terminal.service", false, true)), want: Refuse, says: []string{
			"signed in as the account sam", "systemctl --user disable --now terminal.service", "Ctrl+C", line + " -s -- --from /home/sam/hops/data"}},
		{name: "started-by-cron", facts: facts(startedBy("cron.service", true, false)), want: Refuse, says: []string{
			"sudo crontab -u sam -e", "sudo kill 903", line + " -s -- --from /home/sam/hops/data"}, saysNo: []string{"systemctl disable"}},
		{name: "started-from-ssh", facts: facts(startedBy("ssh.service", true, false)), want: Refuse, says: []string{
			"sudo kill 903", line + " -s -- --from /home/sam/hops/data"}, saysNo: []string{"systemctl disable"}},
		{name: "data-folder-unknown", facts: change(facts(unknownFolder), unknownWhy), want: Refuse, says: []string{
			"only filled in when it starts (%h/data)", "Change <data_folder>", "--from <data_folder>", "sudo find /", "sudo systemctl disable --now dashboards.service"}},
		{name: "link-out", facts: change(facts(sams()), func(f *Facts) {
			f.Unfit["/home/sam/HOPS/data"] = &problem{`the link "/home/sam/HOPS/data/icons" points to "/mnt/pictures", outside the data folder "/home/sam/HOPS/data"`, errors.ErrUnsupported}
		}), want: Refuse, says: []string{`"/home/sam/HOPS/data/icons"`, "/mnt/pictures", "Nothing was changed"}},
		{name: "data-not-readable", facts: change(facts(sams()), func(f *Facts) {
			f.Unfit["/home/sam/HOPS/data"] = couldnt("read", "/home/sam/HOPS/data/hops.db", errors.New("input/output error"))
		}), want: Refuse, says: []string{"input/output error", "Nothing was changed"}},
		{name: "data-inside-the-standard-folder", facts: facts(with(sams(), func(in *hopsfind.Install) { in.DataDir = "/var/lib/hops/data" })), want: Refuse,
			says: []string{"sudo systemctl disable --now hops.service", "sudo mv -T /var/lib/hops/data /var/lib/hops-old-data", line + " -s -- --from /var/lib/hops-old-data"}},

		// --from and --port.
		{name: "from-a-folder", facts: facts(onlyFolder("/srv/old/data")), o: from("/srv/old/data"), want: Move, asks: true,
			says: []string{"/srv/old/data", "its version isn't known"}, saysNo: []string{"Stop HOPS"}},
		{name: "from-no-data-there", facts: change(facts(sams()), func(f *Facts) {
			f.Found.Looked = []string{"/srv/old (" + hopsfind.FromFolder + "): no hops.db"}
		}), o: from("/srv/old"), want: Refuse, says: []string{"There is no HOPS data in /srv/old", "Nothing was changed"}},
		{name: "from-couldnt-look", facts: change(facts(), func(f *Facts) {
			f.Found.Blocked = []string{"/srv/old (" + hopsfind.FromFolder + "): cannot look inside (permission denied)"}
		}), o: from("/srv/old"), want: Refuse, says: []string{"cannot look inside (permission denied)", "Nothing was changed"}, saysNo: []string{"There is no HOPS data"}},
		{name: "from-used-by-another", facts: change(facts(unknownFolder, onlyFolder("/srv/hops/data")), unknownWhy), o: from("/srv/hops/data"), want: Refuse,
			says: []string{"sudo systemctl disable --now dashboards.service", line + " -s -- --from /srv/hops/data", "Nothing was changed"}},
		{name: "from-and-another-turned-off", facts: facts(with(unknownFolder, func(in *hopsfind.Install) { in.PID, in.Enabled = 0, false }), onlyFolder("/srv/hops/data")),
			o: from("/srv/hops/data"), want: Move, asks: true, says: []string{"left alone: HOPS in /srv/hops"}},
		{name: "from-and-a-container", facts: facts(onlyFolder("/srv/old/data"), container()), o: from("/srv/old/data"), want: Move, asks: true,
			says: []string{"If that one uses /srv/old/data, stop it before you go ahead"}},
		{name: "from-with-one-in-place", facts: facts(installed(), with(byHand(), func(in *hopsfind.Install) { in.How = append(in.How, hopsfind.FromFolder) })),
			o: from("/home/sam/hops/data"), want: Refuse, says: []string{"Nothing was changed", "sudo systemctl disable --now hops.service"}},
		{name: "port-not-its-own", facts: facts(sams()), o: Options{Port: 9000}, want: Refuse,
			says: []string{"--port 9000, but HOPS is configured to listen on 8080", "Nothing was changed"}},
		{name: "port-new-install", facts: facts(), o: Options{Port: 9000}, want: Refuse,
			says: []string{"--port 9000: a new HOPS install always starts on 8080. Install without --port", "Nothing was changed"}},
		{name: "port-not-known", facts: change(facts(sams()), func(f *Facts) { delete(f.Ports, "/home/sam/HOPS/data") }), o: Options{Port: 9000}, want: Refuse,
			says: []string{"--port 9000"}},

		// Other shapes of a move and an upgrade.
		{name: "move-by-hand", facts: facts(byHand()), want: Move, asks: true, says: []string{"It was started by hand", "as a service", "cron"}},
		{name: "move-not-running", facts: facts(stopped(sams())), want: Move, asks: true, says: []string{"can't be read until it runs", "isn't running"},
			saysNo: []string{"Stop HOPS"}},
		{name: "move-not-answering", facts: change(facts(sams()), func(f *Facts) { f.Versions = nil }), want: Move, asks: true, says: []string{"isn't answering"}},
		{name: "move-with-host-and-extra-lines", facts: change(facts(with(sams(), func(in *hopsfind.Install) {
			in.Args, in.Host = append(in.Args, "--host", "192.0.2.10", "--frontend", "/home/sam/HOPS/frontend/build", "--verbose"), "192.0.2.10"
		})), func(f *Facts) {
			f.Units["hops.service"] = strings.Replace(unitMoved, "RestartSec=5\n", "RestartSec=5\nEnvironment=TZ=Europe/London\nEnvironment=API_KEY=abc123\nMemoryMax=300M\n", 1)
			tree := f.Sizes["/home/sam/HOPS/data"]
			tree.LeftOut = []string{"/home/sam/HOPS/data/lost+found"}
			f.Sizes["/home/sam/HOPS/data"] = tree
		}), want: Move, asks: true, says: []string{"192.0.2.10", "Environment=TZ=Europe/London", "MemoryMax=300M", "--verbose", "/home/sam/HOPS/data/lost+found"},
			saysNo: []string{"--frontend", "abc123", "RestartSec"}},
		{name: "move-service-not-readable", facts: change(facts(sams()), func(f *Facts) { f.Units = nil }), want: Move, asks: true, says: []string{"systemctl cat hops.service"}},
		{name: "move-and-a-container", facts: facts(sams(), container()), want: Move, asks: true, says: []string{"container"}},
		{name: "same-data-twice", facts: facts(with(byHand(), func(in *hopsfind.Install) { in.DataDir = "/srv/hops/data" }), second()), want: Refuse,
			says: []string{"sudo systemctl disable --now dashboards.service", "Nothing was changed"}},

		// An install that wasn't finished.
		{name: "unfinished-before-start", facts: change(facts(sams()), unfinishedAt(Move, StageCopied)), want: ContinueUnfinished,
			says: []string{"27 December 2026 at 14:05", "HOPS 3.1.0"}},
		{name: "unfinished-new-install", facts: change(facts(), unfinishedAt(FreshInstall, StagePlaced)), want: ContinueUnfinished},
		{name: "unfinished-with-data-only", facts: change(facts(), unfinishedAt(UseDataInPlace, StageStopped)), want: ContinueUnfinished,
			says: []string{"puts everything back"}},
		{name: "unfinished-started", facts: change(facts(sams()), unfinishedAt(Move, StageStarted)), want: ContinueUnfinished, says: []string{"without asking you"}},
		{name: "unfinished-checked", facts: change(facts(sams()), unfinishedAt(UpgradeInPlace, StageChecked)), want: ContinueUnfinished},
		{name: "unfinished-record-damaged", facts: change(facts(sams()), func(f *Facts) {
			f.RecordProblem = &problem{`"/opt/hops/install-record.json" is damaged, so it can't be read`, nil}
		}), want: Refuse, says: []string{"sudo mv /opt/hops/install-record.json /opt/hops/install-record.damaged", "Nothing was changed"}},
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
		if !want[f.Name()] {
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
	if p.Action != Refuse || !strings.Contains(p.Refusal, "Change <link>") || !strings.Contains(p.Refusal, filepath.Join(data, "icons")) {
		t.Errorf("%s\n%s", p.Action, p.Refusal)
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

// The service of a HOPS that is left alone is never written over: the new one is called hops.
func TestDecide_ServiceNameTaken(t *testing.T) {
	inLondon(t)
	off := with(stopped(sams()), func(in *hopsfind.Install) { in.Enabled = false })
	inOpt := with(installed(), func(in *hopsfind.Install) { in.Service = "home.service" })
	dropIn := func(f *Facts) {
		f.Units["hops.service"] = strings.Replace(unitMoved, "/etc/", "/usr/lib/", 1) + "\n# /etc/systemd/system/hops.service.d/a.conf\n[Service]\nNice=5\n"
	}
	for _, c := range []struct {
		what         string
		f            Facts
		o            Options
		says, saysNo string
	}{
		{"off", facts(off, second()), Options{Pick: 2}, "sudo systemctl daemon-reload", "enable --now"},
		{"the one to upgrade is in the standard place", facts(sams(), inOpt), Options{}, "hops-other.service", ""},
		{"changed with systemctl edit", change(facts(sams(), second()), dropIn), Options{Pick: 2},
			"sudo mv /usr/lib/systemd/system/hops.service /etc/systemd/system/hops-other.service", ""},
		{"the changes too", change(facts(sams(), second()), dropIn), Options{Pick: 2},
			"sudo mv /etc/systemd/system/hops.service.d /etc/systemd/system/hops-other.service.d", ""},
	} {
		p := Decide(c.f, c.o)
		if p.Action != Refuse || !strings.Contains(p.Refusal, c.says) || c.saysNo != "" && strings.Contains(p.Refusal, c.saysNo) {
			t.Errorf("%s: %q\n%s", c.what, p.Action, shown(p))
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
		{"a link to the same disk, other data there", change(facts(sams()), fixed("/", "/"), other), (3*24+9)*mb + base, "/var/lib/hops"},
		{"which disk isn't known", change(facts(sams()), fixed("", ""), other), (3*24+9)*mb + base, "/var/lib/hops"},
		{"upgrade on a disk of its own", change(facts(installed()), fixed("/var/lib/hops", "/")), 2*24*mb + base, "/var/lib/hops"},
	} {
		if p := Decide(change(c.f, free(c.folder, c.need)), Options{Yes: true}); p.NeedBytes != c.need || p.Refusal != "" {
			t.Errorf("%s: needs %d MB, want %d MB\n%s", c.what, p.NeedBytes/mb, c.need/mb, p.Refusal)
		}
		if p := Decide(change(c.f, free(c.folder, c.need-1)), Options{Yes: true}); p.Action != Refuse || !strings.Contains(p.Refusal, "holds "+c.folder+".") {
			t.Errorf("%s, 1 byte short: %s", c.what, shown(p))
		}
	}
	// The folder beside such a disk needs room of its own.
	f := change(facts(installed()), fixed("/var/lib/hops", "/"), free("/var/lib", 48*mb-1))
	if p := Decide(f, Options{}); p.Action != Refuse || !strings.Contains(p.Refusal, "48 MB") {
		t.Errorf("%s", shown(p))
	}
}

func TestNotCarried(t *testing.T) {
	inLondon(t)
	unit := func(text string) func(*Facts) { return func(f *Facts) { f.Units["hops.service"] = text } }
	dropIn := "\n# /etc/systemd/system/hops.service.d/override.conf\n[Service]\nExecStart=\nExecStart=/opt/hops/hops --data /var/lib/hops --host 127.0.0.1\nMemoryMax=300M\n"
	guide := strings.NewReplacer("User=sam", "User=hops", "/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data",
		"/opt/hops/hops-linux-amd64 --port 8080 --data /opt/hops/data --frontend /opt/hops/frontend/build", "/home/sam/HOPS/backend", "/opt/hops").Replace(unitMoved)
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
		{"our own, changed with systemctl edit", change(facts(installed()), unit(unitInstalled+dropIn)), nil},
		{"our own, its data put elsewhere", change(facts(with(installed(), func(in *hopsfind.Install) { in.DataDir = "/srv/data" })),
			unit(unitInstalled+strings.Replace(dropIn, "MemoryMax=300M", "ReadWritePaths=/srv/data", 1))), nil},
		{"our own, its file changed", change(facts(installed()), unit(strings.Replace(unitInstalled, "UMask=0027", "UMask=0022\nNice=5", 1)+dropIn)), []string{"UMask=0022", "Nice=5"}},
		{"another's, changed with systemctl edit", change(facts(sams()), unit(unitMoved+dropIn)), []string{"MemoryMax=300M"}},
		{"waits for a disk", change(facts(sams()), unit(strings.Replace(unitMoved, "After=network.target", "After=network.target mnt-data.mount", 1))),
			[]string{"After=network.target mnt-data.mount"}},
		{"carried on over lines", change(facts(sams()), unit(strings.Replace(unitMoved, "Restart=always", "ExecStartPre=/bin/sh \\\n  -c true\nRestart=always", 1))),
			[]string{"ExecStartPre=/bin/sh -c true"}},
		{"taken back", change(facts(sams()), unit(unitMoved+"[Service]\nNice=5\nNice=\n")), nil},
		{"a script", change(facts(sams()), unit(strings.Replace(unitMoved, "ExecStart=/home/sam/HOPS/backend/hops --data /home/sam/HOPS/data", "ExecStart=/home/sam/start.sh", 1))),
			[]string{"ExecStart=/home/sam/start.sh"}},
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
