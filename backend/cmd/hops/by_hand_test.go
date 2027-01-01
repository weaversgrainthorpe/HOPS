package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// On Windows the "can't start" pages name the service HOPS server and give whole lines for PowerShell. On other systems they say what they
// always did.
func TestCantStart_WindowsWords(t *testing.T) {
	win := howByHand("windows")
	// Each says how to start HOPS again too, as the step often ends with that (R18-6). The lines are DEPLOY-DETAILS.md's.
	theGuideHas(t, "DEPLOY-DETAILS.md", "### Windows", "Stop-Service HOPSServer", "Start-Service HOPSServer")
	if want := "Stop HOPS the way you installed it (for the Windows service HOPS server: " + winOpen + ", and type Stop-Service HOPSServer; " +
		"to start that service after that, type Start-Service HOPSServer)"; win.stop != want {
		t.Errorf("stop:\n got %s\nwant %s", win.stop, want)
	}
	theGuideHas(t, "DEPLOY-DETAILS.md", "### Linux", "sudo systemctl stop hops", "sudo systemctl start hops")
	if want := "Stop HOPS the way you installed it (for a service on Linux: sudo systemctl stop hops; to start that service after that, type " +
		"sudo systemctl start hops)"; howByHand("linux").stop != want {
		t.Errorf("stop:\n got %s\nwant %s", howByHand("linux").stop, want)
	}
	for what, c := range map[string]struct{ got, line string }{"stop": {win.stop, "Stop-Service HOPSServer"}, "restart": {win.restart, "Restart-Service HOPSServer"}} {
		for _, want := range []string{"HOPS the way you installed it (for the Windows service HOPS server: " + winOpen + ", and type ", c.line} {
			if !strings.Contains(c.got, want) {
				t.Errorf("%s: %q isn't in %q", what, want, c.got)
			}
		}
	}
	steps := settingsSteps("windows", `C:\ProgramData\HOPS`, `C:\Program Files\HOPS\hops.exe`)
	all := strings.Join(steps, "\n")
	for _, want := range []string{"1. " + win.restart + ". ", "stop HOPS (Stop-Service HOPSServer)", "On the computer that runs HOPS, " + winOpen + " and unpack", `run & 'C:\Program Files\HOPS\hops.exe' unpack-backup followed by that file's full name, in quotes. It`,
		`run & 'C:\Program Files\HOPS\hops.exe' reset-password --data C:\ProgramData\HOPS and`, "6. Start HOPS (Start-Service HOPSServer) and sign in"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q isn't in\n%s", want, all)
		}
	}
	if strings.Contains(all, "Linux") || strings.Contains(all, "systemctl") {
		t.Errorf("a Windows computer is told about Linux:\n%s", all)
	}
	for _, goos := range []string{"linux", "darwin"} {
		if steps := settingsSteps(goos, "/var/lib/hops", "/opt/hops/hops"); slices.ContainsFunc(steps, func(s string) bool { return strings.Contains(s, "HOPSServer") }) {
			t.Errorf("%s: %q", goos, steps)
		}
	}
	l := selfinstall.Layout{On: selfinstall.Windows}
	if serviceName != l.Service() || serviceLogPath != l.ServiceLog() || !strings.HasPrefix(l.LogFile(), serviceLogFolder+`\`) {
		t.Errorf("HOPS runs as the service %s with its log in %s, and `hops install` makes %s and %s", serviceName, serviceLogPath, l.Service(), l.ServiceLog())
	}
}

// theGuideHas checks that the guide, in the section with that heading, has each line to type, character for character.
func theGuideHas(t *testing.T, guide, section string, lines ...string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", guide))
	if err != nil {
		t.Fatal(err)
	}
	_, in, found := strings.Cut(string(b), "\n"+section+"\n")
	if !found {
		t.Fatalf("%s has no section %q", guide, section)
	}
	in, _, _ = strings.Cut(in, "\n##") // up to the next heading
	for _, want := range lines {
		if !slices.ContainsFunc(strings.Split(in, "\n"), func(l string) bool {
			return strings.TrimSuffix(strings.TrimSpace(l), " &&") == want || strings.Contains(l, "`"+want+"`")
		}) {
			t.Errorf("%s, %q, doesn't have the line\n%s", guide, section, want)
		}
	}
}

const (
	winOpen     = `open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes)`
	macOpen     = "open Terminal (press Cmd+Space, type terminal and press Return)"
	macStop     = "sudo launchctl bootout system/lan.hops.server"
	macStart    = "sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist"
	macRestart  = "sudo launchctl kickstart -k system/lan.hops.server"
	macPassword = "; if a line asks for a password, type your Mac's: nothing shows as you type it)"
)

// On a Mac the "can't start" pages have the lines of DEPLOY-DETAILS.md › Mac (under Running as a system service), and nothing of
// Linux's or Windows's.
func TestCantStart_MacWords(t *testing.T) {
	theGuideHas(t, "DEPLOY-DETAILS.md", "### Mac", macStop, macStart, macRestart)
	mac := howByHand("darwin")
	if want := "Stop HOPS the way you installed it (for the Mac service lan.hops.server: " + macOpen + ", and type " + macStop +
		"; to start that service after that, type " + macStart + macPassword; mac.stop != want {
		t.Errorf("stop:\n got %s\nwant %s", mac.stop, want)
	}
	if want := "Restart HOPS the way you installed it (for the Mac service lan.hops.server: " + macOpen + ", and type " + macRestart + macPassword; mac.restart != want {
		t.Errorf("restart:\n got %s\nwant %s", mac.restart, want)
	}
	l := selfinstall.Layout{On: selfinstall.Mac}
	if !strings.HasSuffix(macStop, "/"+l.Service()) || !strings.HasSuffix(macStart, " "+l.Unit()) || !strings.HasSuffix(macRestart, "/"+l.Service()) {
		t.Errorf("`hops install` makes the service %s in %s", l.Service(), l.Unit())
	}
}

// keepIt is step 4's start for the line that keeps the old database in folder. The line stops at a folder that is there already
// (R16-7), and what to do then is said before the line, not after it. The words are DEPLOY-DETAILS.md's, Put a backup back by hand.
func keepIt(folder, line string) string {
	return "4. Keep the data HOPS can't read, as it may still hold what you changed since the backup. If the next line says that the folder is " +
		"there already, you have done this before, and it moved nothing: type it again with another name in place of " + folder + ", each time. Type " + line + "."
}

// The steps for the HOPS that the install command put on a Mac: its data folder opens only with sudo, and the backup that is
// put back has to be given to the account HOPS runs as.
func TestSettingsSteps_InstalledOnAMac(t *testing.T) {
	const (
		folder = `cd "/Library/Application Support/HOPS"`
		list   = "sudo ls -ltr data/backups"
		unpack = "sudo ./hops unpack-backup data/backups/<backup_name>.db.gz"
		aside  = "sudo mkdir -m 700 data.before"
		old    = "sudo sh -c 'mv data/hops.db* data.before/'"
		put    = "sudo mv data/backups/unpacked-<backup_name>.db data/hops.db"
		own    = "sudo chown _hops:_hops data/hops.db"
		reset  = `sudo ./hops reset-password --data "/Library/Application Support/HOPS/data"`
	)
	l := selfinstall.Layout{On: selfinstall.Mac}
	got := settingsSteps("darwin", l.Data(), l.Program())
	want := []string{
		"1. " + howByHand("darwin").restart + ". A database that was busy for a moment reads fine at the next start.",
		"2. If this page comes back, put back a backup by hand. First stop HOPS: in the same Terminal, type " + macStop + ". Then go to HOPS's folder: type " + folder + ".",
		"3. Type " + list + " to see your backups, the newest at the bottom. Unpack the newest one that ends in .db.gz: type " + unpack + ", with its name, without .db.gz, in place of <backup_name>. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else.",
		keepIt("data.before", aside+" && "+old) + " Then put the unpacked backup in its place, with the same name in place of <backup_name>: type " + put + ", then " + own + ".",
		"5. A backup holds no admin password. Type " + reset + " and note the temporary password it prints.",
		"6. Start HOPS: type " + macStart + ". Then open HOPS and sign in with the temporary password. HOPS asks you to choose a new password.",
	}
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			t.Fatalf("step %d:\n got %q\nwant %q", i+1, got, want)
		}
	}
}

// The steps for the HOPS that the install command, or the Proxmox script, put on Linux: its data folder opens only with full
// rights, and a container may have no sudo, so those come first, and the unpacked backup is made by the account HOPS runs as.
func TestSettingsSteps_InstalledOnLinux(t *testing.T) {
	const (
		rights    = "sudo -i"
		container = "pct enter <container_number>"
		stop      = "systemctl stop hops"
		start     = "systemctl start hops"
		list      = "ls -ltr /var/lib/hops/backups"
		unpack    = "runuser -u hops -- /opt/hops/hops unpack-backup /var/lib/hops/backups/<backup_name>.db.gz"
		aside     = "mkdir -m 700 /var/lib/hops-before" // closed, as the data folder is (Task 9.18, A18-4)
		old       = "mv /var/lib/hops/hops.db* /var/lib/hops-before/"
		put       = "mv /var/lib/hops/backups/unpacked-<backup_name>.db /var/lib/hops/hops.db"
		reset     = "/opt/hops/hops reset-password --data /var/lib/hops"
	)
	l := selfinstall.Layout{}
	got := settingsSteps("linux", l.Data(), l.Program())
	want := []string{
		"1. Restart HOPS. First get a terminal with full rights: on a Linux computer or virtual machine, open a terminal and type " + rights +
			"; for a Proxmox container, open the Proxmox server's Shell and type " + container + ", with the container's number, such as 105, in place of <container_number>. " +
			"Then type " + stop + ", then " + start + ". A database that was busy for a moment reads fine at the next start.",
		"2. If this page comes back, put back a backup by hand. First stop HOPS: in the same terminal, type " + stop + ".",
		"3. Type " + list + " to see your backups, the newest at the bottom. Unpack the newest one that ends in .db.gz: type " + unpack + ", with its name, without .db.gz, in place of <backup_name>. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else.",
		keepIt("hops-before", aside+" && "+old) + " Then put the unpacked backup in its place, with the same name in place of <backup_name>: type " + put + ".",
		"5. A backup holds no admin password. Type " + reset + " and note the temporary password it prints.",
		"6. Start HOPS: type " + start + ". Then open HOPS and sign in with the temporary password. HOPS asks you to choose a new password.",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	// Another data folder, or a program somewhere else, isn't that HOPS: it has its own places in the steps.
	for _, other := range [][2]string{{"/srv/hops", l.Program()}, {l.Data(), "/home/sam/hops-linux-amd64"}} {
		if all := strings.Join(settingsSteps("linux", other[0], other[1]), "\n"); strings.Contains(all, "runuser") || !strings.Contains(all, other[0]+"/hops.db") || !strings.Contains(all, other[1]+" reset-password --data "+other[0]+" and") ||
			!strings.Contains(all, "If a line is refused for lack of rights, type sudo and a space before it.") {
			t.Errorf("%q:\n%s", other, all)
		}
	}
}

// Task 9.18 (A18-7): a HOPS that somebody set up on Linux by hand: nothing of Windows's, and its program in quotes where it needs
// them, so that each line works as typed.
func TestSettingsSteps_SetUpByHandOnLinux(t *testing.T) {
	all := strings.Join(settingsSteps("linux", "/home/sam/my apps/data", "/home/sam/my apps/hops"), "\n")
	for _, want := range []string{"3. On the computer that runs HOPS, open a terminal and unpack", "run '/home/sam/my apps/hops' unpack-backup followed by that file's full name, in quotes. It",
		"run '/home/sam/my apps/hops' reset-password --data '/home/sam/my apps/data' and"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q isn't in\n%s", want, all)
		}
	}
	for _, never := range []string{"Windows", "PowerShell"} {
		if strings.Contains(all, never) {
			t.Errorf("%q is in\n%s", never, all)
		}
	}
}

// A HOPS that somebody starts on a Mac belongs to them: no sudo, and its own places, in quotes where they need it.
func TestSettingsSteps_StartedByHandOnAMac(t *testing.T) {
	const program = "/Users/sam/my hops/hops-darwin-arm64"
	all := strings.Join(settingsSteps("darwin", "/Users/sam/my hops/data", program), "\n")
	for _, want := range []string{"First stop HOPS, and copy /Users/sam/my hops/data/hops.db somewhere safe", "3. On the computer that runs HOPS, " + macOpen + " and unpack",
		"run '" + program + "' unpack-backup followed by that file's full name, in quotes. It", "run '" + program + "' reset-password --data '/Users/sam/my hops/data' and", "6. Start HOPS and sign in"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q isn't in\n%s", want, all)
		}
	}
	for _, never := range []string{"Linux", "systemctl", "PowerShell", "sudo '", "type sudo and a space", macStop, macStart} {
		if strings.Contains(all, never) {
			t.Errorf("%q is in\n%s", never, all)
		}
	}
}

// Task 9.59 (1): step 5 names the data folder of the HOPS that shows it, as another HOPS can be on the computer. It is a whole
// path even when HOPS was started with a part of one, as the line is typed in another folder; on Windows a folder with a space
// is in PowerShell's quotes, with no \ just before the last one.
func TestSettingsSteps_ThePasswordIsForThisHOPS(t *testing.T) {
	win := strings.Join(settingsSteps("windows", `D:\my hops\data`, `D:\my hops\hops.exe`), "\n")
	if want := `run & 'D:\my hops\hops.exe' reset-password --data 'D:\my hops\data' and`; !strings.Contains(win, want) {
		t.Errorf("%q isn't in\n%s", want, win)
	}
	aContainer(t, false)
	t.Chdir(t.TempDir())
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	e := settingsUnreadableAtStart("data"+string(filepath.Separator), filepath.Join(here, "hops"))
	if all := strings.Join(e.Steps, "\n"); !strings.Contains(all, "--data "+hopsfind.ShellQuote(filepath.Join(here, "data"))+" and") || e.Files[0] != filepath.Join(here, "data", "hops.db") {
		t.Errorf("the whole folder isn't in %q\n%s", e.Files, all)
	}
}
