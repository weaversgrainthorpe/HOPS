package selfinstall

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// The command's own line, on each system, with every option.
func TestLine_EachSystem(t *testing.T) {
	const latest = "https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install"
	const version = "https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.2.0/install"
	unix := func(options, script string) string {
		if options != "" {
			options = " -s --" + options
		}
		return "curl -fsSL " + script + " | sudo bash" + options
	}
	win := func(options, script string) string {
		if options == "" {
			return "irm " + script + " | iex"
		}
		return "& ([scriptblock]::Create((irm " + script + ")))" + options
	}
	for _, c := range []struct {
		name                 string
		l                    line
		unix, unixScript     string
		windows, windowsFrom string
	}{
		{"plain", line{}, "", latest + ".sh", "", latest + ".ps1"},
		{"yes", line{yes: true}, " --yes", latest + ".sh", " --yes", latest + ".ps1"},
		{"version", line{version: "v3.2.0"}, " --version v3.2.0", version + ".sh", " --version v3.2.0", version + ".ps1"},
		{"url", line{url: "http://192.0.2.7:8000/hops/"}, " --url http://192.0.2.7:8000/hops/", "http://192.0.2.7:8000/hops/install.sh",
			" --url http://192.0.2.7:8000/hops/", "http://192.0.2.7:8000/hops/install.ps1"},
		{"url with a space", line{url: "http://192.0.2.7/my hops"}, " --url 'http://192.0.2.7/my hops'", "'http://192.0.2.7/my hops/install.sh'",
			" --url 'http://192.0.2.7/my hops'", "'http://192.0.2.7/my hops/install.ps1'"},
		{"host", line{host: "192.168.1.20"}, " --host 192.168.1.20", latest + ".sh", " --host 192.168.1.20", latest + ".ps1"},
		{"host to fill in", line{host: anAddress}, " --host <address>", latest + ".sh", " --host <address>", latest + ".ps1"},
		{"folder to fill in", line{from: aFolder}, ` --from "<data_folder>"`, latest + ".sh", " --from '<data_folder>'", latest + ".ps1"},
		{"folder", line{from: `C:\hops\data`}, ` --from 'C:\hops\data'`, latest + ".sh", ` --from C:\hops\data`, latest + ".ps1"},
		{"all", line{version: "3.2.0", host: "192.168.1.20", from: "/home/sam/it's my data", yes: true},
			` --version 3.2.0 --host 192.168.1.20 --from '/home/sam/it'\''s my data' --yes`, version + ".sh",
			" --version 3.2.0 --host 192.168.1.20 --from '/home/sam/it''s my data' --yes", version + ".ps1"},
	} {
		for on, want := range map[System]string{Linux: unix(c.unix, c.unixScript), Mac: unix(c.unix, c.unixScript), Windows: win(c.windows, c.windowsFrom)} {
			if on != Windows && runtime.GOOS == "windows" {
				continue // hopsfind quotes for the system that it runs on
			}
			c.l.on = on
			if got := c.l.String(); got != want {
				t.Errorf("%s, system %d:\n%s\nwant\n%s", c.name, on, got, want)
			}
		}
	}
}

func TestPowerShellWords(t *testing.T) {
	for _, c := range [][2]string{
		{`C:\hops\data`, `C:\hops\data`},
		{`C:\Program Files\HOPS`, `'C:\Program Files\HOPS'`},
		{`C:\Users\sam\it's mine`, `'C:\Users\sam\it''s mine'`},
		{"C:\\Users\\sam\\it\u2019s", "'C:\\Users\\sam\\it\u2019\u2019s'"}, // PowerShell ends a text at a curved quote too
		{`C:\$hops`, `'C:\$hops'`},
		{`C:\a;b`, `'C:\a;b'`},
		{`C:\a,b`, `'C:\a,b'`},
		{"C:\\a`b", "'C:\\a`b'"},
		{`C:\a(1)`, `'C:\a(1)'`},
		{`C:\a&b`, `'C:\a&b'`},
		{`@home`, `'@home'`},
		{"", "''"},
		{"--data", "--data"},
		{`--data=.\data`, `'--data=.\data'`},
		{`-data:.\data`, `'-data:.\data'`}, // which it would cut in 2
		{`.\data`, `.\data`},
		{"HOPS", "HOPS"},
		{"HOPS server", "'HOPS server'"},
		{"a\nb", `'"a\nb"'`}, // on 1 line, whatever a name is
	} {
		if got := psWord(c[0]); got != c[1] {
			t.Errorf("%q: %s, want %s", c[0], got, c[1])
		}
	}
}

// oneLine is a text without its line ends.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// What is promised about a window that closes: Linux and a Mac go on, Windows can't.
func TestBegins_EachSystem(t *testing.T) {
	for on, says := range map[System][]string{
		Linux: {"If this window is closed or the connection is lost, it goes on to its end.", "press Ctrl+C", "/var/log/hops-install.log"},
		Mac:   {"If this window is closed or the connection is lost, it goes on to its end.", "press Ctrl+C", "/Library/Logs/HOPS/install.log"},
		Windows: {"Keep this window open until the end.", "HOPS may be left stopped: type the same command again then, and it carries on from what it finds. If you start HOPS yourself, start it first, so that it is found.",
			"To stop it and have everything put back, press Ctrl+C.", `C:\ProgramData\HOPS logs\install.log`},
	} {
		if on != Windows && runtime.GOOS == "windows" {
			continue // the place of the log is written with \ there
		}
		c := &Command{Layout: Layout{On: on}}
		text, still := oneLine(c.begins(Plan{})), oneLine(c.stillRunning())
		for _, s := range says {
			if !strings.Contains(text, s) {
				t.Errorf("system %d: %q isn't in:\n%s", on, s, text)
			}
		}
		for _, all := range []string{text, still} {
			if goesOn := strings.Contains(all, "goes on"); goesOn != (on != Windows) {
				t.Errorf("system %d says that it goes on, %v:\n%s", on, goesOn, all)
			}
		}
	}
}

// Who isn't an administrator gets a line that can be typed as it is, and on Windows the window to type it in.
func TestNotRoot_EachSystem(t *testing.T) {
	for on, want := range map[System]struct{ says, line, saysNo string }{
		Mac: {"Nothing was changed. Type:", "\n  sudo '/Users/sam/my apps/hops' install --from '/Users/sam/my data'\n", "PowerShell"},
		Windows: {`Nothing was changed. Open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes, or enter an ` +
			"administrator's name and password if it asks) and paste the command again. It is:", "\n  & 'C:\\Users\\sam\\my apps\\hops.exe' install --from 'C:\\my data'\n", "sudo"},
	} {
		if on != Windows && runtime.GOOS == "windows" {
			continue
		}
		c := &Command{Layout: Layout{On: on}, Line: on.Typed("/Users/sam/my apps/hops", "install", "--from", "/Users/sam/my data")}
		if on == Windows {
			c.Line = on.Typed(`C:\Users\sam\my apps\hops.exe`, "install", "--from", `C:\my data`)
		}
		if text := c.notRoot(); !strings.Contains(oneLine(text), want.says) || !strings.Contains(text, want.line) || strings.Contains(text, want.saysNo) {
			t.Errorf("system %d:\n%s", on, text)
		}
	}
}

// Every line that a Mac or a Windows computer gives to type, whole, and those of Linux that copy a folder.
func TestLinesToType(t *testing.T) {
	hops := aService{name: "lan.hops.server", file: "/Library/LaunchDaemons/lan.hops.server.plist"}
	old := &hopsfind.Install{Program: `C:\hops\hops-windows-amd64.exe`, Args: []string{"--data", `.\data`}, Kind: hopsfind.ByHand, PID: 4242}
	saved := &Owners{Saved: "O:BAG:SYD:PAI(A;OICI;FA;;;SY)"}
	linux, mac, win := Linux.words(), Mac.words(), Windows.words()
	macs, windows := Layout{On: Mac}, Layout{On: Windows}
	line := func(l typed, _ prose) typed { return l }
	see := func(_ prose, l typed) typed { return l }
	for _, c := range []struct {
		got  typed
		want string
	}{
		// A copy is never put inside a folder that is there already: a second one would be the older data, or a half of a copy.
		{linux.copyOf("/var/lib/hops.previous", "/var/lib/hops-old-data"), "sudo mkdir -m 700 /var/lib/hops-old-data && sudo cp -a /var/lib/hops.previous/. /var/lib/hops-old-data/"},
		{linux.inPlaceOf("/srv/data/icons", "/mnt/my icons"), "if sudo test -e /srv/data/icons.copy; then echo 'Not copied: there is already something at /srv/data/icons.copy'; " +
			"else sudo cp -a '/mnt/my icons' /srv/data/icons.copy && sudo rm /srv/data/icons && sudo mv /srv/data/icons.copy /srv/data/icons; fi"},
		{linux.removeCopy("/srv/data/my icons"), "sudo rm -r '/srv/data/my icons.copy'"},
		{mac.copyOf(Previous(macs.Data()), macs.OldData()), "sudo mkdir -m 700 '/Library/Application Support/HOPS-old-data' && " +
			"sudo cp -a '/Library/Application Support/HOPS/data.previous/.' '/Library/Application Support/HOPS-old-data/'"},
		{mac.inPlaceOf("/Users/sam/data/icons", "/Volumes/it's/icons"), "if sudo test -e /Users/sam/data/icons.copy; then echo 'Not copied: there is already something at /Users/sam/data/icons.copy'; " +
			`else sudo cp -a '/Volumes/it'\''s/icons' /Users/sam/data/icons.copy && sudo rm /Users/sam/data/icons && sudo mv /Users/sam/data/icons.copy /Users/sam/data/icons; fi`},

		{mac.service(startNow, hops), "{ sudo launchctl print system/lan.hops.server >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist; } && sudo launchctl kickstart system/lan.hops.server"},
		{mac.service(startNow, aService{name: "com.example.hops"}), "sudo launchctl kickstart system/com.example.hops"},
		{mac.service(startNow, aService{name: "com.example.hops", file: "/Library/LaunchDaemons/com.example.hops.plist", off: true}), "sudo launchctl enable system/com.example.hops && " +
			"{ sudo launchctl print system/com.example.hops >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/com.example.hops.plist; } && sudo launchctl kickstart system/com.example.hops && " +
			"sudo launchctl disable system/com.example.hops || { sudo launchctl disable system/com.example.hops; false; }"},
		{mac.service(startNow, serviceIn(&hopsfind.Install{Service: "com.example.hops", Kind: hopsfind.SystemService, Enabled: true})), "sudo launchctl kickstart system/com.example.hops"},
		{mac.service(stopNow, hops), "sudo launchctl bootout system/lan.hops.server"},
		{mac.service(restartNow, hops), "sudo launchctl kickstart -k system/lan.hops.server"},
		// launchd may not have the file of one that isn't running, and kickstart has nothing to start then.
		{mac.service(restartNow, serviceIn(&hopsfind.Install{Service: "lan.hops.server", File: "/Library/LaunchDaemons/lan.hops.server.plist", Kind: hopsfind.SystemService, Enabled: true})),
			"{ sudo launchctl print system/lan.hops.server >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist; } && sudo launchctl kickstart system/lan.hops.server"},
		{mac.service(bootOn, hops), "sudo launchctl enable system/lan.hops.server"},
		{mac.service(bootOnNow, hops), "sudo launchctl enable system/lan.hops.server && { sudo launchctl print system/lan.hops.server >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist; } && sudo launchctl kickstart system/lan.hops.server"},
		{mac.service(bootOffNow, hops), "sudo launchctl disable system/lan.hops.server && sudo launchctl bootout system/lan.hops.server"},
		{mac.service(bootOffNow, aService{name: "com.example.hops", own: true}), `launchctl disable "user/$(id -u)/"com.example.hops && if launchctl print "gui/$(id -u)/"com.example.hops >/dev/null 2>&1; then launchctl bootout "gui/$(id -u)/"com.example.hops; elif launchctl print "user/$(id -u)/"com.example.hops >/dev/null 2>&1; then launchctl bootout "user/$(id -u)/"com.example.hops; fi`},
		{mac.serviceLog(macs, macs.Service(), false), "sudo tail -n 50 /Library/Logs/HOPS/hops.log"},
		{mac.serviceLog(macs, macs.Service(), true), "sudo tail -n 50 -f /Library/Logs/HOPS/hops.log"},
		{mac.serviceLog(macs, "com.example.hops", false), "sudo launchctl print system/com.example.hops"},
		{mac.holder(8080), "sudo lsof -nP -iTCP:8080 -sTCP:LISTEN"},
		{mac.accountGone(macs), "sudo dscl . -delete /Users/_hops; sudo dseditgroup -o delete _hops"},
		{mac.move("/Users/sam/data", macs.OldData()), `if [ -e '/Library/Application Support/HOPS-old-data' ]; then echo "Not moved: there is already something at "'/Library/Application Support/HOPS-old-data'; else sudo mv /Users/sam/data '/Library/Application Support/HOPS-old-data'; fi`},
		{mac.swap("/a b", "/a b.away", "/a b.previous"), `sudo mkdir -m 700 '/a b.away' && sudo find '/a b/' -mindepth 1 -maxdepth 1 -exec mv {} '/a b.away/' \; && sudo cp -a '/a b.previous/.' '/a b/'`},
		{mac.findData(Previous(macs.Data())), `sudo find / -path /System/Volumes -prune -o -name hops.db -not -path "*/backups/*" -not -path "/Library/Application Support/HOPS/data.previous/*" ` +
			`-exec stat -f "%Sm  %N" -t "%Y-%m-%d %H:%M" {} + 2>/dev/null | sed 's|/hops.db$||' | sort -r`},

		{win.service(startNow, windows.itsService()), "Start-Service HOPSServer"},
		{win.service(startNow, serviceIn(&hopsfind.Install{Service: "HOPSServer", Kind: hopsfind.SystemService, TurnedOff: true})), "Set-Service HOPSServer -StartupType Automatic; Start-Service HOPSServer"},
		{win.service(startNow, serviceIn(&hopsfind.Install{Service: "HOPS", Kind: hopsfind.SystemService})), "Start-Service HOPS"},
		{win.service(restartNow, serviceIn(&hopsfind.Install{Service: "HOPSServer", Kind: hopsfind.SystemService, TurnedOff: true})), "Set-Service HOPSServer -StartupType Automatic; Restart-Service HOPSServer"},
		{win.service(stopNow, windows.itsService()), "Stop-Service HOPSServer"},
		{win.service(restartNow, windows.itsService()), "Restart-Service HOPSServer"},
		{win.service(bootOn, windows.itsService()), "Set-Service HOPSServer -StartupType Automatic"},
		{win.service(bootOnNow, aService{name: "my HOPS"}), "Set-Service 'my HOPS' -StartupType Automatic; Start-Service 'my HOPS'"},
		{win.service(bootOffNow, aService{name: "HOPS"}), "Set-Service HOPS -StartupType Disabled; Stop-Service HOPS"},
		{win.kill(4242), "Stop-Process -Id 4242 -Force"},
		{win.serviceLog(windows, windows.Service(), false), `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50`},
		{win.serviceLog(windows, windows.Service(), true), `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\hops.log' -Encoding UTF8 -Tail 50 -Wait`},
		{win.serviceLog(windows, "HOPS", false), "Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='nssm'} -MaxEvents 20 | Format-List TimeCreated, Message"},
		{line(win.addresses()), "(Get-NetIPConfiguration | Where-Object IPv4DefaultGateway).IPv4Address.IPAddress"},
		{see(win.disks()), "Get-Volume"},
		{win.holder(8080), "Get-Process -Id (Get-NetTCPConnection -LocalPort 8080 -State Listen).OwningProcess"},
		{win.move(`C:\hops\it's`, `C:\ProgramData\HOPS-old-data`), `[IO.Directory]::Move('C:\hops\it''s', 'C:\ProgramData\HOPS-old-data')`},
		{win.copyOf(`C:\ProgramData\HOPS.previous`, `C:\ProgramData\HOPS-old-data`), `if (New-Item -ItemType Directory -Path 'C:\ProgramData\HOPS-old-data') { ` +
			`icacls 'C:\ProgramData\HOPS-old-data' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; robocopy 'C:\ProgramData\HOPS.previous' 'C:\ProgramData\HOPS-old-data' /E /R:2 /W:2 }`},
		{win.remove(`C:\ProgramData\HOPS\icons`), `(Get-Item -LiteralPath 'C:\ProgramData\HOPS\icons' -Force).Delete()`},
		{win.inPlaceOf(`C:\hops\data\icons`, `D:\icons`), `if (Test-Path -LiteralPath 'C:\hops\data\icons.copy') { 'Not copied: there is already something at C:\hops\data\icons.copy' } ` +
			`else { Copy-Item -LiteralPath 'D:\icons' -Destination 'C:\hops\data\icons.copy' -Recurse -Force -ErrorAction Stop; ` +
			`(Get-Item -LiteralPath 'C:\hops\data\icons' -Force).Delete(); Rename-Item -LiteralPath 'C:\hops\data\icons.copy' -NewName 'icons' }`},
		{win.removeCopy(`C:\hops\data\icons`), `Remove-Item -LiteralPath 'C:\hops\data\icons.copy' -Recurse -Force`},
		{win.intoNew(`C:\new`, []string{`C:\a\hops.db`, `C:\a\icons`}), `if (New-Item -ItemType Directory -Path 'C:\new') { icacls 'C:\new' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; ` +
			`Move-Item -LiteralPath 'C:\a\hops.db','C:\a\icons' -Destination 'C:\new' }`},
		{win.swap(`C:\d`, `C:\d.away`, `C:\d.previous`), `New-Item -ItemType Directory -Path 'C:\d.away' -ErrorAction Stop; ` +
			`icacls 'C:\d.away' /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' /grant '*S-1-5-18:(OI)(CI)F'; Get-ChildItem -LiteralPath 'C:\d' -Force | Move-Item -Destination 'C:\d.away' -ErrorAction Stop; ` +
			`robocopy 'C:\d.previous' 'C:\d' /E /R:2 /W:2`},
		{win.giveBack(`C:\d`, saved)[0], `$rights = Get-Acl -LiteralPath 'C:\d'; $rights.SetSecurityDescriptorSddlForm('O:BAG:SYD:PAI(A;OICI;FA;;;SY)', 'Access'); Set-Acl -LiteralPath 'C:\d' -AclObject $rights`},
		{win.giveBack(`C:\d`, &Owners{})[0], `$rights = Get-Acl -LiteralPath 'C:\d'; $rights.SetSecurityDescriptorSddlForm('` + sharedWith(serviceSID("HOPSServer")).top + `', 'Access'); Set-Acl -LiteralPath 'C:\d' -AclObject $rights`},
		{win.accountGone(windows), "Remove-NetFirewallRule -DisplayName 'HOPS server'"},
		{win.programBack(`C:\Program Files\HOPS\previous\hops.exe`, windows.Program()), `Move-Item -LiteralPath 'C:\Program Files\HOPS\previous\hops.exe' -Destination 'C:\Program Files\HOPS\hops.exe' -Force`},
		{win.list(`C:\hops\data\hops.db`), `Get-Item -LiteralPath 'C:\hops\data\hops.db' -Force`},
		{win.read(windows.FailedLog()), `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\failed-start.log' -Encoding UTF8`},
		{win.follow(windows.LogFile()), `Get-Content -LiteralPath 'C:\ProgramData\HOPS logs\install.log' -Encoding UTF8 -Tail 50 -Wait`},
		{win.findData(Previous(windows.Data())), `Get-PSDrive -PSProvider FileSystem | ForEach-Object { Get-ChildItem -LiteralPath $_.Root -Filter hops.db -File -Recurse -Force -ErrorAction SilentlyContinue } | ` +
			`Where-Object { $_.FullName -notlike '*\backups\*' -and $_.FullName -notlike 'C:\ProgramData\HOPS.previous\*' } | Sort-Object LastWriteTime -Descending | ` +
			`ForEach-Object { $_.LastWriteTime.ToString('yyyy-MM-dd HH:mm') + '  ' + $_.DirectoryName }`},
		{typed(win.startLine(old)), `cd 'C:\hops'; & 'C:\hops\hops-windows-amd64.exe' --data .\data`},
	} {
		if runtime.GOOS == "windows" && strings.Contains(c.want, "sudo") {
			continue
		}
		if string(c.got) != c.want {
			t.Errorf("got\n  %s\nwant\n  %s", c.got, c.want)
		}
	}
	for _, c := range [][3]string{{`C:\hops.exe`, `C:\`, "hops.exe"}, {`C:\a\b`, `C:\a`, "b"}, {"b", "", "b"}} {
		if folder, name := winSplit(c[0]); folder != c[1] || name != c[2] {
			t.Errorf("%s: %s and %s", c[0], folder, name)
		}
	}
}

// A HOPS that has to stop: what is wrong, and what to do on that system.
func TestStillRunning_EachSystem(t *testing.T) {
	byHand := hopsfind.Install{Program: `C:\hops\hops.exe`, Kind: hopsfind.ByHand, PID: 4242}
	service := hopsfind.Install{Program: `C:\hops\hops.exe`, Kind: hopsfind.SystemService, Service: "HOPS", PID: 4242}
	const close = "close the window it runs in, or click in that window and press Ctrl+C. If it has no window, type: Stop-Process -Id 4242 -Force"
	for _, c := range []struct {
		s    StillRunning
		says string
	}{
		{StillRunning{On: Windows, HOPS: byHand, Other: true}, "To stop it, " + close},
		{StillRunning{On: Windows, HOPS: service, Other: true}, "does nothing but start HOPS, type: Set-Service HOPS -StartupType Disabled; Stop-Service HOPS. If that service does other things too, " +
			"take HOPS out of what it starts, and then type: Stop-Process -Id 4242 -Force"},
		{StillRunning{On: Windows, HOPS: byHand}, "If the window it runs in is still open, close it."},
		{StillRunning{On: Windows, HOPS: service}, "It may be finishing a backup."},
		{StillRunning{On: Windows, HOPS: byHand, Again: true}, "(a task in Task Scheduler, a script or another service)"},
		{StillRunning{On: Mac, HOPS: byHand, Other: true}, "To stop it, type: sudo kill 4242"},
		{StillRunning{On: Mac, HOPS: byHand, Again: true}, "turn off what starts it (a login item in System Settings › General › Login Items, a script or a job of launchd). Then"},
	} {
		if text := c.s.Error(); !strings.Contains(text, c.says) {
			t.Errorf("%q isn't in:\n%s", c.says, text)
		}
	}
	var p page
	p.steps(turnOff(Windows, &byHand, oldOne)...)
	if text := oneLine(p.done()); text != "Stop your old HOPS. C"+strings.TrimPrefix(close, "c") {
		t.Errorf("got %s", text)
	}
}

// A HOPS that is started by hand again can find its port still taken for a while, but only on a Mac.
func TestToStart_EachSystem(t *testing.T) {
	const again = "type this. If it says that the port or the address is already in use, wait a minute and type it again:"
	for on, want := range map[System][3]string{
		Linux: {"To start it, type:", "To start it, sign in as sam and type:", "To start it, type sudo -i and press Enter, then type:"},
		Mac:   {"To start it, " + again, "To start it, sign in as sam and " + again, "To start it, type sudo -i and press Enter, then " + again},
	} {
		w := on.words()
		if got := [3]string{plainText(w.toStart("")), plainText(w.toStart("sam")), plainText(w.toStart("root"))}; got != want {
			t.Errorf("system %d: %q", on, got)
		}
	}
}

func TestAnswersText_EachSystem(t *testing.T) {
	n := &NotReady{Address: "http://192.0.2.4:8080", Last: Health{Status: "ok", Version: "3.2.0"}}
	for on, want := range map[System]string{Linux: "systemd", Mac: "this Mac", Windows: "Windows"} {
		if got := answersText(on, n, "3.2.0", quietLimit); got != "HOPS answers at \"http://192.0.2.4:8080\", but "+want+" doesn't say that its service is running" {
			t.Errorf("system %d: %s", on, got)
		}
	}
}

// On a Mac and Windows the old service isn't read for what else it set, so that is said.
func TestOldService_SaysWhatIsLeft(t *testing.T) {
	for on, name := range map[System]string{Mac: "com.example.hops", Windows: "HOPS"} {
		in := hopsfind.Install{Kind: hopsfind.SystemService, Service: name}
		d := decider{Facts: Facts{Layout: Layout{On: on}}}
		var p page
		d.aboutStart(&p, &in, []lostLine{{"", "--colour blue"}})
		text := oneLine(p.done())
		for _, s := range []string{"The new service is called " + d.Layout.ServiceShown() + ". The old one, " + name + ", stays where it is, turned off.",
			"Anything else that it set, such as a log file or another account, isn't carried over.", "--colour blue"} {
			if !strings.Contains(text, s) {
				t.Errorf("%q isn't in:\n%s", s, text)
			}
		}
	}
}

// The log's folder isn't there on a first install. One that can't be made is said, and there is no work without a log.
func TestStartLog_MakesItsFolder(t *testing.T) {
	for _, on := range []System{Mac, Windows} {
		l := Layout{Root: t.TempDir(), On: on}
		var screen strings.Builder
		c := &Command{Sys: &trialClock{}, Layout: l, Version: "3.2.0", Out: &screen}
		folder := filepath.Dir(l.LogFile())
		must(t, os.MkdirAll(filepath.Dir(filepath.Dir(folder)), 0o700))
		must(t, os.WriteFile(filepath.Dir(folder), nil, 0o600)) // a file where a folder has to be
		err := c.startLog(Facts{}, Plan{Action: FreshInstall})
		if err == nil || c.log != nil {
			t.Fatalf("system %d: there is a log", on)
		}
		if text := oneLine(c.noLog(err)); !strings.Contains(text, "HOPS 3.2.0 wasn't installed. Nothing was changed.") || !strings.Contains(text, "ouldn't make the folder") ||
			!strings.Contains(text, filepath.Base(folder)) {
			t.Errorf("system %d:\n%s", on, text)
		}
		must(t, os.Remove(filepath.Dir(folder)))
		if err := c.startLog(Facts{}, Plan{Action: FreshInstall}); runtime.GOOS == "windows" {
			continue // a file can't be locked there yet
		} else if err != nil {
			t.Fatalf("system %d: %v", on, err)
		}
		info, err := os.Stat(folder)
		must(t, err)
		if info.Mode().Perm() != 0o755 || !strings.Contains(screen.String(), "The work begins.") { // the Mac's; Windows makes its own there
			t.Errorf("system %d: the folder is %v, and the screen says:\n%s", on, info.Mode(), screen.String())
		}
		if info, err = os.Stat(l.LogFile()); err != nil || on == Mac && info.Mode().Perm() != 0o644 {
			t.Errorf("system %d: the log is %v, %v", on, info.Mode(), err)
		}
		must(t, c.log.Close())
	}
}

// trialClock is a computer that only knows the time.
type trialClock struct{ Sys }

func (*trialClock) Now() time.Time { return time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC) }

// What 1 system has the admin type is in that system's own file, never in what all of them share.
func TestSharedTextNamesNoSystem(t *testing.T) {
	own := regexp.MustCompile(`(?i)\bsudo\b|systemctl|journalctl|systemd|\bcron|launchctl|launchd|powershell|hostname -I|dmesg|\.service\b|/etc/|/srv/|/var/|install\.sh|install\.ps1|C:\\`)
	allowed := map[string]string{ // and why
		`(?m)(^|[ \t])sudo(?: |(\n))`:                                                    "takes sudo out again, for a container",
		"%s. In a terminal, signed in as %s and without sudo, type:":                     "Windows has no service of an account",
		"signed in as %s and without sudo, type:":                                        "the same",
		" and type, without sudo: ":                                                      "the same",
		"It was started by cron":                                                         "only Linux's finder knows cron",
		"this computer doesn't use systemd, which is what starts HOPS with the computer": "about a Linux computer",
		"This computer doesn't use systemd, which is what starts HOPS with the computer, so HOPS can't be installed here by this command. Nothing was changed.":                         "the same",
		"To install HOPS here, follow those under Binary download or under Docker. To upgrade a HOPS that you start yourself, follow Steps for Linux without systemd, under Upgrading.": "the same",
		"hops.service":     "the name on Linux, which a Layout gives",
		"unneeded.service": "the name of a file that Linux alone has",
	}
	seen := 0
	for _, name := range []string{"text.go", "run_text.go", "sys.go", "command.go", "health.go", "run.go", "undo.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		must(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "ShellQuote" {
				t.Errorf("%s quotes for a shell", name)
			}
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			must(t, err)
			seen++
			if allowed[text] == "" && own.MatchString(text) {
				t.Errorf("%s: %q is 1 system's own", name, text)
			}
			return true
		})
	}
	if seen < 500 || !own.MatchString("type: sudo kill 1") {
		t.Errorf("only %d texts were looked at", seen)
	}
}

// A list of 1 step has no number, and 1 line isn't "these lines, one at a time".
func TestPage_OneStep(t *testing.T) {
	again := step{prose("Run this command again:"), typed("hops")}
	var one, two page
	one.steps(again)
	two.steps(step{prose("Stop it:"), typed("stop")}, again)
	if want := "  Run this command again:\n    hops\n"; one.done() != want {
		t.Errorf("1 step is %q, want %q", one.done(), want)
	}
	if want := "  1. Stop it:\n       stop\n  2. Run this command again:\n       hops\n"; two.done() != want {
		t.Errorf("2 steps are %q, want %q", two.done(), want)
	}
	for _, c := range []struct {
		on    System
		lines int
		says  string
	}{{Linux, 2, "Type these lines, one at a time:"}, {Mac, 1, "Type this line:"}, {Windows, 1, "Type this line:"}} {
		l := Layout{On: c.on}
		s := (&decider{Facts: Facts{Layout: l}}).putServiceAway(&hopsfind.Install{Service: l.Service(), Kind: hopsfind.SystemService}, "the HOPS")
		if text := string(s[0].(prose)); len(s)-1 != c.lines || !strings.HasSuffix(text, c.says) {
			t.Errorf("system %d has %d lines after %q", c.on, len(s)-1, text)
		}
	}
}

// Task 8.35: a computer without systemd is sent to the document that has the steps, by that document's title, and each part that
// is named is a heading of it.
func TestNoComputer_WithoutSystemdNamesWhatTheGuideHas(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "DEPLOY-DETAILS.md"))
	must(t, err)
	doc := string(b)
	if !strings.HasPrefix(doc, "# HOPS Installation & Deployment: the details\n") {
		t.Errorf("another title: %.80s", doc)
	}
	for _, heading := range []string{"## Binary download", "## Docker", "## Upgrading", "### Steps for Linux without systemd"} {
		if !strings.Contains(doc, "\n"+heading+"\n") {
			t.Errorf("DEPLOY-DETAILS.md has no %q", heading)
		}
	}
	_, upgrading, _ := strings.Cut(doc, "\n## Upgrading\n")
	if upgrading, _, _ = strings.Cut(upgrading, "\n## "); !strings.Contains(upgrading, "\n### Steps for Linux without systemd\n") {
		t.Error("the steps for Linux without systemd aren't under Upgrading")
	}
	text := strings.Join(strings.Fields(NoComputer(ErrNoSystemd)), " ")
	const want = "You can still run HOPS by hand, or in Docker. Installation & Deployment: the details has the steps: " +
		"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md " +
		"To install HOPS here, follow those under Binary download or under Docker. " +
		"To upgrade a HOPS that you start yourself, follow Steps for Linux without systemd, under Upgrading."
	if !strings.Contains(text, want) {
		t.Errorf("got %s\nwant %s", text, want)
	}
}

// Task 8.54: the last screen of a new HOPS on Linux says where the guide has the line for the firewall. The line itself is only in
// the guide.
func TestLinuxFirewall_SaysWhereTheGuideHasIt(t *testing.T) {
	first, lines, then := Linux.words().firewall(Layout{On: Linux}, 8123)
	const want = "If it opens on this computer but not on another one, the firewall of this computer may be keeping the others out: " +
		"let port 8123 through it. The guide has the line to type, under Linux's firewall:"
	if got := strings.Join(strings.Fields(string(first)), " "); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if len(lines) != 1 || string(lines[0]) != guideLinuxFirewall || then != "" {
		t.Errorf("after it: %q, then %q", lines, then)
	}
	for _, own := range []string{"ufw", "firewall-cmd"} {
		if strings.Contains(fmt.Sprint(first, lines, then), own) {
			t.Errorf("%s belongs in the guide alone", own)
		}
	}
}

// Task 8.54: the address of a part of the guide leads to that part, so renaming the heading there fails here.
func TestGuide_AddressesLeadToAHeading(t *testing.T) {
	const documents = "https://github.com/weaversgrainthorpe/HOPS/blob/main/"
	for _, c := range []struct{ address, heading string }{
		{guideLinuxFirewall, "Linux's firewall"},
		{guideDocker, "Upgrade with Docker"},
	} {
		name, part, _ := strings.Cut(strings.TrimPrefix(c.address, documents), "#")
		b, err := os.ReadFile(filepath.Join("..", "..", "..", name))
		must(t, err)
		if at := headings(string(b))[part]; at != c.heading {
			t.Errorf("%s leads to the heading %q of %s, want %q", c.address, at, name, c.heading)
		}
	}
}

// headings are those of a document, by the part of an address that GitHub gives each: in lower case, with a hyphen for a space, and
// without punctuation. The first of 2 that are alike has it. A # in a block of code is no heading.
func headings(doc string) map[string]string {
	all, code := map[string]string{}, false
	for line := range strings.Lines(doc) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			code = !code
		}
		marks, text, is := strings.Cut(strings.TrimSpace(line), " ")
		if code || !is || strings.Trim(marks, "#") != "" {
			continue
		}
		part := strings.Map(func(r rune) rune {
			switch {
			case r == ' ':
				return '-'
			case r == '-', r == '_', unicode.IsLetter(r), unicode.IsDigit(r):
				return unicode.ToLower(r)
			}
			return -1
		}, text)
		if _, taken := all[part]; !taken {
			all[part] = text
		}
	}
	return all
}
