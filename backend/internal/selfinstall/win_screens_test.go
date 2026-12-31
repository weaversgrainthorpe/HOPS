//go:build !windows

package selfinstall

import (
	"errors"
	"flag"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

var updateWindows = flag.Bool("update-windows", false, "write the screens in testdata/screens-windows as they are now, to be read")

// winErr is an answer of Windows's, as errors.Is has it there.
type winErr struct {
	syscall.Errno
	text string
	is   error
}

func (e *winErr) Error() string        { return e.text }
func (e *winErr) Unwrap() error        { return e.Errno }
func (e *winErr) Is(target error) bool { return e.is != nil && target == e.is }

var (
	denied   = &winErr{winDenied, "Access is denied.", fs.ErrPermission}
	hasVirus = &winErr{winVirus, "Operation did not complete successfully because the file contains a virus or potentially unwanted software.", nil}
	noRoom   = &winErr{112, "There is not enough space on the disk.", syscall.ENOSPC}
)

// winWindow is a PowerShell window on the pretended computer, in which `hops install` is typed.
type winWindow struct {
	*winRun
	screen  strings.Builder
	answer  string
	signals chan os.Signal
	ctrlC   string // Ctrl+C is pressed at the first call that has this in it
	notRoot bool
}

func (w *winWindow) Write(b []byte) (int, error) { return w.screen.Write(b) }
func (w *winWindow) Forget() error               { return nil }
func (w *winWindow) ReadLine() (string, error) {
	if w.answer == "" {
		return "", io.EOF
	}
	w.screen.WriteString(w.answer + "\n") // as the window shows it
	return w.answer, nil
}

// adminOrNot is the computer for somebody who may not be an administrator.
type adminOrNot struct {
	*winSys
	no bool
}

func (a adminOrNot) Root() bool { return !a.no }

// aPlace is a file or folder of the pretended computer, in a text.
var aPlace = regexp.MustCompile(`C:(?:/(?:Program Files|HOPS logs|[A-Za-z0-9_.*-]+))+`)

// asOnWindows is a text with the places as they are on a real computer.
func (r *pretendWindows) asOnWindows(text string) string {
	text = strings.ReplaceAll(text, r.layout.Root, "C:")
	return aPlace.ReplaceAllStringFunc(text, func(place string) string { return strings.ReplaceAll(place, "/", `\`) })
}

// typed is the whole command, typed in that window. It gives the exit code.
func (w *winWindow) typed() int {
	disk, was := do, wide
	defer func() { do, wide = disk, was }()
	wide = func(text string) int { return utf8.RuneCountInString(w.asOnWindows(text)) }
	fails := w.fail
	pressed := false
	w.fail = func(call string) error {
		if w.ctrlC != "" && !pressed && strings.Contains(call, w.ctrlC) {
			pressed = true
			w.signals <- os.Interrupt
			w.signals <- os.Interrupt // it is taken once the first has done its work
		}
		if fails != nil {
			return fails(call)
		}
		return nil
	}
	c := &Command{Sys: adminOrNot{w.sys(), w.notRoot}, Search: w.search(), Layout: w.layout, Options: w.options, Version: "3.2.0", Address: "192.0.2.10",
		Line: `& 'C:\Users\sam\AppData\Local\Temp\hops-install\hops.exe' install`, Terminal: w, Out: &w.screen, Signals: w.signals}
	code := c.Run()
	if c.log != nil {
		must(w.t, c.log.Close())
	}
	return code
}

// junction makes one in the data folder, to a folder with a file in it: here a link that is taken for one.
func (w *winWindow) junction(name, to string) {
	to = w.layout.at(to)
	put(w.t, to, "one.png", "a picture", 0o644, longAgo)
	must(w.t, os.Symlink(to, filepath.Join(w.layout.Data(), name)))
	was := isJunction
	w.t.Cleanup(func() { isJunction = was })
	isJunction = func(info fs.FileInfo) bool { return info.Name() == name && info.Mode()&fs.ModeSymlink != 0 }
}

// ownService is what can be left of HOPS's own when it was taken away: the service, which goes once no window shows it any more, or its file.
func (w *winWindow) ownService(service bool) {
	text, err := winUnitText(w.layout, UnitOptions{Data: w.layout.Data()})
	must(w.t, err)
	if !service {
		put(w.t, w.layout.ProgramDir(), "service.txt", text, 0o644, longAgo)
		return
	}
	u, err := readWinUnit(text)
	must(w.t, err)
	w.services["HOPSServer"] = &pretendService{unit: u, start: askedStart, state: svcStopped, going: true}
}

// failing has each call with this in it fail.
func failing(what string, err error) func(string) error {
	return func(call string) error {
		if strings.Contains(call, what) {
			return err
		}
		return nil
	}
}

type winScreen struct {
	name, before string
	code         int
	changed      bool // something on the computer is another than before
	do           func(w *winWindow)
	says         []string
}

func winScreens() []winScreen {
	undone := []string{"is back as it was, with all your data, and it is running", "To try again, type: irm https://"}
	and := func(more ...string) []string { return append(more, undone...) }
	nssm := "NSSM's service"
	return []winScreen{
		{"new-install", "nothing", exitOK, true, nil, []string{"HOPS 3.2.0 is installed and running."}},
		{"move-service", nssm, exitOK, true, nil, []string{"Go ahead? [y/N] y", "The old one, HOPS, stays where it is, turned off.", "It was started by the service HOPS.",
			`you can delete the file C:\hops\hops-windows-amd64.exe and the folder C:\hops\data. Once you are sure of that, you can also delete its service, HOPS.`,
			"First close the Services window, Task Manager and Event Viewer: Windows keeps a service for as long as a window shows it. In PowerShell, opened as administrator, type: sc.exe delete HOPS ",
			`If no other service uses C:\hops\nssm.exe, which ran that one, you can delete that file after that.`, "NOT service.txt.old"}},
		{"move-service-and-one-taken-away", nssm, exitOK, true, func(w *winWindow) { // as the screen of a service in the way has it done, after its NSSM went
			must(w.t, os.Remove(w.layout.at("/hops/nssm.exe")))
			put(w.t, w.layout.ProgramDir(), "service.txt.old", "of before", 0o644, longAgo)
		}, []string{"type: sc.exe delete HOPS ", `The file of the service that was taken away by hand is now C:\Program Files\HOPS\service.txt.old. Nothing uses it now. If you don't need it, you can delete it.`, "NOT nssm.exe"}},
		{"move-window", "in a window, and other data in place", exitOK, true, nil, []string{"1. Ask you to close the window that HOPS runs in.", "Now close the window that your HOPS 3.1.0 runs in"}},
		{"upgrade", "installed", exitOK, true, nil, []string{"HOPS 3.2.0 is installed and running, with all your data."}},
		{"data-in-place", "data without a HOPS", exitOK, true, nil, []string{"Found your HOPS data in C:\\ProgramData\\HOPS"}},
		{"data-and-program", "installed", exitOK, true, func(w *winWindow) { // as after Stop-Service and sc.exe delete, which the screen of what is in the way gives
			w.turnedOff("HOPSServer")
			delete(w.services, "HOPSServer")
		}, []string{`Found your HOPS data in C:\ProgramData\HOPS, last changed on 4 March 2026, and a HOPS program in C:\Program Files\HOPS, but no service that starts it. This installs`,
			`The HOPS program that is in C:\Program Files\HOPS now is kept in C:\Program Files\HOPS\previous.`, `C:\Program Files\HOPS\service.txt is left from a HOPS that was here before.`, "NOT no HOPS program",
			"HOPS 3.2.0 is installed and running, with all your data.", `The program that was in C:\Program Files\HOPS\hops.exe before is now C:\Program Files\HOPS\previous\hops.exe.`}},
		{"already-installed", "installed", exitOK, false, func(w *winWindow) {
			put(w.t, w.layout.ProgramDir(), "hops.exe", "HOPS 3.2.0", 0o755, longAgo)
		}, []string{"HOPS 3.2.0 is already installed and running, so nothing was changed."}},
		{"not-administrator", nssm, exitNot, false, func(w *winWindow) { w.notRoot = true }, []string{"Open PowerShell as administrator (click Start, type powershell,", "Nothing was changed."}},
		{"answered-no", nssm, exitNot, false, func(w *winWindow) { w.answer = "n" }, []string{"Nothing was changed. To run this command again, type:"}},

		{"service-not-made", nssm, exitNot, false, func(w *winWindow) { w.fail = failing("MakeService", denied) },
			and("HOPS 3.2.0 wasn't installed.", `Couldn't make the service "HOPS server": this computer doesn't allow it.`)},
		{"service-goes-away", nssm, exitNot, false, func(w *winWindow) { w.fail = failing("MakeService", winGoesAway) }, and("Close the Services window, Task Manager and Event Viewer")},
		{"service-goes-away-new-install", "nothing", exitNot, false, func(w *winWindow) { w.ownService(true) }, []string{"HOPS 3.2.0 wasn't installed.",
			"Close the Services window, Task Manager and Event Viewer", "Everything that this command had put on this computer is gone again", "To try again, type: irm https://", "NOT couldn't be put back",
			"NOT disk that isn't connected", "NOT There is already a service"}},
		{"service-not-taken-away", "nothing", exitNot, true, func(w *winWindow) { w.works, w.fail = false, failing("DeleteService", denied) }, []string{
			"Take the service of HOPS 3.2.0 away. First close the Services window, Task Manager and Event Viewer: Windows keeps a service for as long as a window shows it: sc.exe delete HOPSServer",
			`These folders are left over. Once the service of HOPS is gone, you can delete them: C:\Program Files\HOPS`}},
		{"new-install-stops-again", "nothing", exitNot, false, func(w *winWindow) { w.works = false }, []string{
			`is gone again, except its log, C:\ProgramData\HOPS logs\install.log, and what HOPS wrote, in C:\ProgramData\HOPS logs\failed-start.log and C:\ProgramData\HOPS logs\hops.log.`}},
		{"new-install-stopped", "nothing", exitNot, false, func(w *winWindow) {
			w.works = false
			w.after = func(call string) {
				if call == "StartService HOPSServer" { // not before: Health is also asked at the first look
					w.ctrlC = "Health"
				}
			}
		}, []string{
			`and what HOPS wrote, in C:\ProgramData\HOPS logs\hops.log.`, "NOT failed-start.log"}},
		{"only-an-old-service-file", "nothing", exitNot, false, func(w *winWindow) {
			w.ownService(false)
			w.works = false
		}, []string{`C:\Program Files\HOPS\service.txt is left from a HOPS that was here before. There is no service of it any more. The file is kept in C:\Program Files\HOPS\previous.`,
			"NOT There is already a service", "NOT disk that isn't connected", "Everything that this command had put on this computer is gone again"}},
		{"only-an-old-service-file-installed", "nothing", exitOK, true, func(w *winWindow) { w.ownService(false) }, []string{"HOPS 3.2.0 is installed and running.",
			`C:\Program Files\HOPS\service.txt was left from a HOPS that was here before. It is now C:\Program Files\HOPS\previous\service.txt. If you don't need it, you can delete it.`,
			"NOT that was on this computer before, and was off"}},
		{"service-without-its-program", "nothing", exitNot, false, func(w *winWindow) {
			w.ownService(true)
			w.services["HOPSServer"].going = false
			w.answer = "n"
		}, []string{"service HOPSServer: its program isn't there", "The new HOPS takes the place of the service HOPS server.", "NOT file is kept"}},
		{"account-not-let-in", nssm, exitNot, false, func(w *winWindow) { w.fail = failing("SetRights "+Incoming(w.layout.Data()), denied) },
			and("HOPS 3.2.0 wasn't installed.", "Couldn't set who may open")},
		{"rights-not-taken", nssm, exitNot, false, func(w *winWindow) {
			w.after = func(call string) { // Windows says yes, and does nothing
				if dir := Incoming(w.layout.Data()); call == "SetRights "+dir {
					w.rights[dir] = ofDataDir
				}
			}
		}, and("HOPS 3.2.0 wasn't installed.", "Windows did as it was asked, but says that these can still open it: every account of this computer.")},
		{"stops-again", nssm, exitNot, false, func(w *winWindow) { w.works = false }, and("it didn't work, so it was taken out again.", `C:\ProgramData\HOPS logs\failed-start.log`, "eventvwr", `is in C:\ProgramData\HOPS logs\hops.log`, "NOT under Application")},
		{"no-answer", nssm, exitNot, false, func(w *winWindow) {
			w.fail = func(call string) error {
				if s := w.services["HOPSServer"]; call == "Health" && s != nil && s.state == svcRunning {
					return errors.New("nothing answers")
				}
				return nil
			}
		}, and("HOPS didn't answer at http://127.0.0.1:8080", `C:\ProgramData\HOPS logs\failed-start.log`)},
		{"cant-start", nssm, exitNot, false, func(w *winWindow) { w.fail = failing("StartService HOPSServer", denied) },
			and(`Couldn't start the service "HOPS server"`, "A security program, such as Windows Security or Bitdefender, may have locked or removed hops.exe.", "type eventvwr and press Enter", `is in C:\ProgramData\HOPS logs\hops.log`, "NOT under Application")},
		{"port-taken", nssm, exitNot, false, func(w *winWindow) {
			w.programs[990] = &pretendProgram{name: "nginx.exe"}
			w.ports = []listener{{8080, 990}}
		}, []string{`"nginx.exe" (process 990)`, "Nothing was changed."}},
		{"firewall", "nothing", exitOK, true, func(w *winWindow) {
			w.fail = failing("Netsh add", errors.New("netsh, the tool for it, ended with the number 1"))
		},
			[]string{"HOPS 3.2.0 is installed and running.", "Other computers may not be able to open HOPS", "Allow another app", `choose C:\Program Files\HOPS\hops.exe and click Add`, "Tick Private"}},
		{"old-not-turned-off", nssm, exitNot, false, func(w *winWindow) { w.fail = failing("StartType 4 HOPS", denied) },
			[]string{`Couldn't stop the service "HOPS" from starting with the computer: this computer doesn't allow it.`, "is running", "with all your data"}},
		{"old-starts-again", nssm, exitNot, true, func(w *winWindow) {
			w.after = func(call string) {
				if call == "StopService HOPS" { // something starts it by hand, a script say
					w.programs[6001] = &pretendProgram{name: "hops-windows-amd64.exe", in: hopsfind.Install{Program: w.layout.at("/hops/hops-windows-amd64.exe"), DataDir: w.layout.at("/hops/data"),
						Kind: hopsfind.ByHand}}
				}
			}
		}, []string{"something started it again: process 6001", "To install HOPS 3.2.0 after all:", "Stop-Process -Id 6001 -Force"}},
		{"left-turned-off", "installed", exitNot, false, func(w *winWindow) { // by a window that was closed in the middle
			w.turnedOff("HOPSServer")
			w.fail = failing("create "+w.layout.Data()+".previous.incoming.new/hops.db", noRoom)
		}, []string{"It wasn't running before, so it isn't running now. To start it, type: Set-Service HOPSServer -StartupType Automatic; Start-Service HOPSServer"}},
		{"answered-no-left-turned-off", "installed", exitNot, false, func(w *winWindow) {
			w.turnedOff("HOPSServer")
			w.answer = "n"
		}, []string{"Your HOPS was off already, and it won't start with this computer either.", "type: Set-Service HOPSServer -StartupType Automatic; Start-Service HOPSServer To run this command again, type: irm"}},
		{"hangs-while-starting", "installed", exitNot, false, func(w *winWindow) {
			w.hangs = true
			w.after = func(call string) {
				if call == "StartService HOPSServer" {
					w.ctrlC = "Health"
				}
			}
		}, and("Stopping. Everything is put back first", "Stopped, as you asked.", "NOT process 0")},
		{"hangs-and-isnt-ended", "installed", exitNot, true, func(w *winWindow) {
			w.hangs, w.fail = true, failing("End", denied)
		}, []string{"Couldn't end the new HOPS, which is still starting (process 5001): this computer doesn't allow it. To end it, type Stop-Process -Id 5001 -Force", "NOT process 0",
			"HOPS didn't answer at http://127.0.0.1:8080 for 1 minute (nothing answers). Windows says that its service is still starting.", "NOT service isn't running"}},
		{"still-starting", "installed", exitNot, false, func(w *winWindow) { // put there by a run whose window was closed; so this one may not end it
			put(w.t, w.layout.ProgramDir(), "hops.exe", "HOPS 3.2.0", 0o755, longAgo)
			s := w.services["HOPSServer"]
			s.state, s.pid, w.ports, w.hangs = svcStarting, 2620, nil, true
			w.programs[2620] = w.programs[4242]
			delete(w.programs, 4242)
		}, []string{`HOPS is still starting, and Windows can't stop it before it has started: process 2620 ("C:\Program Files\HOPS\hops.exe").`,
			"is as it was, with all your data. It wasn't stopped, but it isn't answering yet.",
			"1. End the HOPS that is still starting, and keep it from starting again: Set-Service HOPSServer -StartupType Disabled; Stop-Process -Id 2620 -Force 2. Run this command again: irm https://",
			"NOT finishing a backup", "NOT started again", "NOT Wait a few minutes", "NOT Couldn't"}},
		{"junction-in-the-data", "installed", exitNot, false, func(w *winWindow) { w.junction("aside", "/pictures") },
			[]string{`"C:\ProgramData\HOPS\aside" is a junction, which leads to "C:\pictures", and what is there isn't copied`, "Nothing was changed.",
				"Put a copy in the place of the junction.", "This deletes it, and then you type the line above again: Remove-Item", `Copy-Item -LiteralPath 'C:\pictures' -Destination 'C:\ProgramData\HOPS\aside.copy'`,
				"delete the junction instead. This deletes only the junction, not what it leads to.", "NOT There is no data in it"}},
		{"junction-in-data-without-a-hops", "data without a HOPS", exitNot, false, func(w *winWindow) { w.junction("aside", "/pictures") },
			[]string{`"C:\ProgramData\HOPS\aside" is a junction, which leads to "C:\pictures"`, "Nothing was changed.", "Put a copy in the place of the junction.", "This deletes it, and then you type the line above again: Remove-Item", "Run this command again:", "NOT There is no data in it"}},
		{"junction-to-somewhere-unreadable", "installed", exitNot, false, func(w *winWindow) {
			w.junction("aside", "/pictures")
			was := readJunction
			w.t.Cleanup(func() { readJunction = was })
			readJunction = func(*os.Root, string) (string, error) { return "", denied }
		}, []string{`"C:\ProgramData\HOPS\aside" is a junction, which leads to another place. Where to couldn't be read: this computer doesn't allow it`, "Nothing was changed.",
			`To see where it leads, type: Get-Item -LiteralPath 'C:\ProgramData\HOPS\aside' -Force | Format-List FullName, LinkType, Target`, "NOT There is no data in it"}},
		{"window-not-closed", "in a window, and other data in place", exitNot, false, func(w *winWindow) { w.onSleep = nil },
			[]string{"HOPS was asked to stop, but it is still running: process 4242", "Stop-Process -Id 4242 -Force"}},
		{"copy-fails", nssm, exitNot, false, func(w *winWindow) { w.fail = failing("create "+Incoming(w.layout.Data())+".new/hops.db", noRoom) }, and("the disk is full", "Make room on the disk first.", "Get-Volume")},
		{"program-locked", nssm, exitNot, false, func(w *winWindow) { w.fail = failing(w.layout.Program()+".new to "+w.layout.Program(), denied) },
			and("A security program, such as Windows Security or Bitdefender, may have locked or removed hops.exe.", "Protection history")},
		{"program-has-a-virus", "installed", exitNot, false, func(w *winWindow) { w.fail = failing(w.layout.Program()+".new to "+w.layout.Program(), hasVirus) },
			and("Windows says that a security program takes it for something harmful", "A security program, such as Windows Security or Bitdefender")},
		{"stopped", nssm, exitNot, false, func(w *winWindow) { w.ctrlC = "create " + Incoming(w.layout.Data()) + ".new/hops.db" }, and("Stopping. Everything is put back first", "Stopped, as you asked.")},
		{"couldnt-look", "nothing", exitNot, false, func(w *winWindow) {
			w.answer = "n"
			w.unread = denied
		}, []string{"Couldn't look everywhere, so a HOPS could have been missed here:", "couldn't list the running programs (Access is denied.)", "NOT No HOPS was found on this computer"}},
		{"service-not-told", "installed", exitNot, false, func(w *winWindow) { w.fail = failing("StopService", denied) },
			[]string{`Couldn't stop the service "HOPS server": this computer doesn't allow it.`, "is running", "NOT isn't there"}},
		{"started-by-a-task", "in a window, and other data in place", exitNot, false, func(w *winWindow) {
			w.services["Schedule"] = &pretendService{unit: winUnit{"Schedule", "Task Scheduler", "LocalSystem", `"C:\Windows\system32\svchost.exe" -k netsvcs`}, start: bootStart, state: svcRunning, pid: 1200}
			w.programs[4242].in.StartedBy = "Schedule"
		}, []string{"It was started by Task Scheduler", "Nothing was changed.", "Task Scheduler Library", "NOT Set-Service"}},
		{"data-folder-of-its-own", "in a window, and other data in place", exitNot, false, func(w *winWindow) {
			w.answer = "n"
			w.programs[4242].in.Args = []string{"--data", "./data"}
		}, []string{`It was started by hand, and its data is in C:\hops\data`, "Nothing was changed."}},
		{"data-folder-not-told", "in a window, and other data in place", exitNot, false, func(w *winWindow) {
			w.programs[4242].in.Args = []string{"--data", "./other"}
		}, []string{"This command couldn't tell where that one keeps its data", "Nothing was changed.", "--from '<data_folder>'"}},
		{"data-folder-of-another-account", "data without a HOPS", exitNot, false, func(w *winWindow) {
			w.rights[w.layout.Data()] = "O:" + samsNumber + "D:AI(A;OICIID;FA;;;SY)(A;OICIID;FA;;;BA)(A;OICIID;0x1200a9;;;BU)"
		}, []string{`"C:\ProgramData\HOPS" belongs to the account "sam", and not to the administrators, so that account could always let itself in, whatever rights are set here.`, "NOT ordinary", "Nothing was changed.", "If you trust what is in that folder:",
			`Give it to the administrators: icacls 'C:\ProgramData\HOPS' /setowner '*S-1-5-32-544' /T /C /Q`, "Run this command again: irm https://", "NOT Go ahead?", "NOT Copying"}},
		{"data-folder-of-an-unnamed-account", "installed", exitNot, false, func(w *winWindow) {
			w.rights[w.layout.Data()] = strings.Replace(w.rights[w.layout.Data()], "O:BA", "O:"+samsNumber, 1)
			w.options.Yes, w.fail = true, failing("AccountName", denied)
		}, []string{"belongs to an account whose name isn't known (its number is " + samsNumber + "), and not to the administrators, so that account could always let itself in", "NOT ordinary", "Nothing was changed.", "NOT Stopping"}},
		{"not-back", "installed", exitNot, true, func(w *winWindow) {
			w.works = false
			w.fail = func(call string) error {
				if (strings.HasPrefix(call, "ChangeService") || strings.HasPrefix(call, "MakeService")) && w.started > 0 {
					return denied
				}
				return nil
			}
		}, []string{"Your data isn't lost", "Put it back:", "sc.exe config HOPSServer obj= 'NT SERVICE\\HOPSServer'", "Start it, now and whenever this computer starts: Set-Service HOPSServer -StartupType Automatic; Start-Service HOPSServer"}},
	}
}

// An administrator may look inside every program, but only a program that switches that on does: started from a cmd window or by a task, hops.exe
// is the one that has to. Where that fails, what couldn't be looked into is said, and nothing goes ahead without an answer.
func TestWinCommand_SeesEveryProgram(t *testing.T) {
	inLondon(t)
	for _, fails := range []bool{false, true} {
		w := &winWindow{winRun: newWinRun(t, "nothing"), signals: make(chan os.Signal)}
		w.shut, w.options.Yes = true, true
		if fails {
			w.fail = failing("SeeAll", denied)
		}
		code := w.typed()
		text := oneLine(w.screen.String())
		if fails {
			if code != exitNot || !slices.ContainsFunc(w.notes, func(n string) bool {
				return strings.Contains(n, "look inside the other programs: this computer doesn't allow it")
			}) {
				t.Errorf("exit code %d, and the notes are %q", code, w.notes)
			}
			saysAll(t, "it can't be switched on", text, "Couldn't look everywhere", "csrss.exe (process 664): cannot look inside (Access is denied.)", "Go ahead anyway? [y/N]")
			continue
		}
		if code != exitOK {
			t.Errorf("exit code %d", code)
		}
		saysAll(t, "switched on", text, "HOPS 3.2.0 is installed and running.", "NOT Couldn't look everywhere", "NOT Go ahead")
	}
}

// Whoever went back to the old HOPS by hand and types the command again is asked which one to upgrade, and each line leads to its own.
func TestWinCommand_AfterGoingBack(t *testing.T) {
	inLondon(t)
	back := func() (w *winWindow, types func(says ...string)) {
		w = &winWindow{winRun: newWinRun(t, "NSSM's service"), answer: "y", signals: make(chan os.Signal)}
		types = func(says ...string) {
			t.Helper()
			w.screen.Reset()
			w.typed()
			saysAll(t, "typed", w.asOnWindows(w.screen.String()), append(says, "NOT nother program")...)
		}
		types("HOPS 3.2.0 is installed and running, with all your data.")
		w.turnedOff("HOPSServer")
		w.services["HOPS"].start = bootStart
		must(t, w.begin(w.services["HOPS"]))
		return w, types
	}
	const old, new, off = `HOPS 3.1.0 in C:\hops`, `HOPS 3.2.0 in C:\Program Files\HOPS`, `It is the service "HOPS server" (HOPSServer), which isn't running`
	w, types := back()
	w.answer = "q"
	types("Found 2 copies of HOPS on this computer:", old+" It runs as the service HOPS", new+" "+off, `Its data is in C:\hops\data`, `Its data is in C:\ProgramData\HOPS`, "Which one do you want to upgrade?")
	w.options.From, w.answer = w.layout.at("/hops/data"), "y"
	types("Another HOPS is in the way: "+new+". "+off, "sc.exe delete HOPSServer", `--from C:\hops\data`)
	delete(w.services, "HOPSServer") // as it says
	types("Found "+old, "HOPS 3.2.0 is installed and running, with all your data.")

	w, types = back()
	w.options.From = w.layout.Data()
	types("Another HOPS is in the way: "+old, "The new HOPS needs port 8080, which that one uses. Nothing was changed.", `--from C:\ProgramData\HOPS`)
	w.turnedOff("HOPS") // as it says
	types("Found "+new, "HOPS 3.2.0 works again, with all your data.")
}

// The line to try again, typed as it is, finds the HOPS of before, also when that one was started in a window and is off now.
func TestWinCommand_TriesAgain(t *testing.T) {
	inLondon(t)
	for name, do := range map[string]func(w *winWindow){
		"it didn't work":            func(w *winWindow) { w.works = false },
		"its window wasn't closed":  func(w *winWindow) { w.onSleep = nil },
		"Ctrl+C while it is copied": func(w *winWindow) { w.ctrlC = "create " + Incoming(w.layout.Data()) + ".new/hops.db" },
	} {
		t.Run(name, func(t *testing.T) {
			w := &winWindow{winRun: newWinRun(t, "in a window, and other data in place"), answer: "y", signals: make(chan os.Signal)}
			do(w)
			w.clock = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
			if code := w.typed(); code != exitNot {
				t.Errorf("exit code %d", code)
			}
			_, line, _ := strings.Cut(w.screen.String(), "To try again, type:\n")
			line, _, _ = strings.Cut(strings.TrimSpace(line), "\n")
			from, is := strings.CutPrefix(line, "& ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) --from ")
			if data := w.layout.at("/hops/data"); !is || from != data {
				t.Fatalf("the line is %q, and the data is in %s", line, data)
			}
			w.works, w.ctrlC, w.onSleep, w.ports, w.options.From = true, "", nil, nil, from
			delete(w.programs, 4242)
			w.screen.Reset()
			if code := w.typed(); code != exitOK || !strings.Contains(w.screen.String(), "Found HOPS data in "+from) {
				t.Errorf("exit code %d, and it says\n%s", code, w.screen.String())
			}
			if !isThere(filepath.Join(w.layout.Data(), "3.1.0.txt")) {
				t.Error("the data isn't the old data")
			}
		})
	}
}

// Each way that it ends on Windows is in testdata/screens-windows, to be read as the admin sees it: the whole command, on a computer that is
// pretended. What is refused or fails has left the computer as it was.
func TestWinScreens(t *testing.T) {
	inLondon(t)
	folder := filepath.Join("testdata", "screens-windows")
	want := map[string]bool{}
	for _, s := range winScreens() {
		t.Run(s.name, func(t *testing.T) {
			w := &winWindow{winRun: newWinRun(t, s.before), answer: "y", signals: make(chan os.Signal)}
			if s.do != nil {
				s.do(w)
			}
			before := w.is()
			w.clock = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
			if code := w.typed(); code != s.code {
				t.Errorf("exit code %d, want %d", code, s.code)
			}
			w.fail = nil
			same := true
			now := w.is()
			for path := range now {
				same = same && now[path] == before[path]
			}
			if same = same && len(now) == len(before); same == s.changed {
				t.Errorf("changed: %v, want %v", !same, s.changed)
				for path := range now {
					if now[path] != before[path] {
						t.Logf("%s is\n%s\nand was\n%s", path, now[path], before[path])
					}
				}
				for path := range before {
					if _, there := now[path]; !there {
						t.Logf("%s is gone", path)
					}
				}
			}
			text := w.asOnWindows(w.screen.String())
			saysAll(t, s.name, text, append(s.says, "NOT /tmp", "NOT C:/", "NOT sudo", "NOT "+heldSpace)...)
			for line := range strings.Lines(text) {
				if line = strings.TrimRight(line, "\n"); utf8.RuneCountInString(line) > widest && !strings.HasPrefix(line, "  ") {
					t.Errorf("this line is too long for the window: %s", line)
				}
			}
			file := filepath.Join(folder, s.name+".txt")
			want[s.name+".txt"] = true
			if *updateWindows {
				must(t, os.WriteFile(file, []byte(text), 0o600))
				return
			}
			b, err := os.ReadFile(file)
			must(t, err)
			if text != string(b) {
				t.Errorf("got\n%s\nwant\n%s", text, b)
			}
		})
	}
	files, err := os.ReadDir(folder)
	must(t, err)
	for _, f := range files {
		if !want[f.Name()] {
			t.Errorf("%s is no screen", f.Name())
		}
	}
}
