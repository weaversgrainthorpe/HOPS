//go:build !windows

package selfinstall

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// saysAll sees that a screen has each of these, whichever line it is on, and none of those after "NOT ".
func saysAll(t *testing.T, name, text string, all ...string) {
	t.Helper()
	line := oneLine(text)
	for _, want := range all {
		not, unwanted := strings.CutPrefix(want, "NOT ")
		if strings.Contains(line, not) == unwanted {
			t.Errorf("%s: %q in\n%s", name, want, text)
		}
	}
}

// A HOPS that a task of Task Scheduler starts: Windows has it as started by its service Schedule, which nobody may turn off.
func TestTaskScheduler(t *testing.T) {
	c := facts()
	c.Layout.On = Windows
	old := hopsfind.Install{Program: `C:\hops\hops.exe`, DataDir: c.Layout.at("/hops/data"), Kind: hopsfind.ByHand, PID: 4242, StartedBy: "Schedule", StartedByEnabled: true}
	d := &decider{Facts: c}
	where := []string{"Task Scheduler", "NOT the service", "NOT Set-Service", "NOT Stop-Service"}
	steps := []string{"Click Start, type Task Scheduler and press Enter", "Task Scheduler Library", "Disable", "Stop-Process -Id 4242 -Force"}
	saysAll(t, "found", d.found(&old), append(where, "It was started by Task Scheduler")...)
	saysAll(t, "refused", d.startedByAnother(&old), append(append(where, steps...), "This command can't turn that one off by itself. Nothing was changed.", "Upgrade it: & ([scriptblock]::Create((irm ", "--from ")...)
	if d.upgrade(&old).Action != Refuse {
		t.Error("it is upgraded all the same")
	}
	saysAll(t, "stopped", refuseStop(Windows, old, nil).Error(), append(where, "it can't be stopped from here")...)
	for _, still := range []StillRunning{{On: Windows, HOPS: old}, {On: Windows, HOPS: old, Again: true}} {
		saysAll(t, "still running", still.Error(), where...)
	}
	starting := &StillRunning{On: Windows, HOPS: hopsfind.Install{Program: `C:\Program Files\HOPS\hops.exe`, Service: "HOPSServer", PID: 2620}, Starting: true}
	saysAll(t, "still starting", starting.Error(), `HOPS is still starting, and Windows can't stop it before it has started: process 2620 ("C:\Program Files\HOPS\hops.exe"). To end it, and keep it from starting again, `+
		"type Set-Service HOPSServer -StartupType Disabled; Stop-Process -Id 2620 -Force. Then run this command again", "NOT backup")
	starting.HOPS.PID = 0
	saysAll(t, "still starting, without a number", starting.Error(), "type Set-Service HOPSServer -StartupType Disabled. Then", "NOT process", "NOT Stop-Process")
	saysAll(t, "another", (&StillRunning{On: Windows, HOPS: old, Other: true}).Error(), append(where, steps...)...)
}

// HOPS's own service is called as the Services window has it, with the name to type beside it. Of another one only that name is known.
func TestFound_ItsServiceOnWindows(t *testing.T) {
	d := &decider{Facts: facts()}
	d.Layout.On = Windows
	in := hopsfind.Install{Program: `C:\Program Files\HOPS\hops.exe`, DataDir: `C:\ProgramData\HOPS`, Kind: hopsfind.SystemService, Service: "HOPSServer", PID: 4242}
	saysAll(t, "its own", d.found(&in), `It runs as the service "HOPS server" (HOPSServer), and its data is in C:\ProgramData\HOPS`)
	in.PID = 0
	saysAll(t, "its own, off", d.found(&in), `It is the service "HOPS server" (HOPSServer), which isn't running`)
	in.Service = "HOPS"
	saysAll(t, "NSSM's", d.found(&in), "It is the service HOPS, which isn't running")
	d.Layout.On, in.Service = Mac, "lan.hops.server"
	saysAll(t, "a Mac's", d.found(&in), "It is the service lan.hops.server, which isn't running")
}

// Whoever has HOPS in a window is asked to close that, and knows it before the y.
func TestWindow_AskedToBeClosed(t *testing.T) {
	d := &decider{Facts: facts()}
	d.Layout.On = Windows
	in := hopsfind.Install{Program: `C:\hops\hops.exe`, DataDir: `C:\hops\data`, Kind: hopsfind.ByHand, PID: 4242}
	service := in
	service.Kind, service.Service = hopsfind.SystemService, "HOPS"
	saysAll(t, "a window", d.willDo(Move, &in, `C:\ProgramData\HOPS`, Tree{}), "1. Ask you to close the window that HOPS runs in. Your dashboards can't be opened until step 5 is done.", "NOT Stop HOPS.")
	saysAll(t, "a service", d.willDo(Move, &service, `C:\ProgramData\HOPS`, Tree{}), "1. Stop HOPS. Your dashboards can't be opened until step 5 is done.", "NOT window")
	w := Windows.words()
	saysAll(t, "then", plainText(w.stopping("your HOPS 3.1.0", &in)), "Now close the window that your HOPS 3.1.0 runs in, or click in that window and press Ctrl+C.", "NOT goes on by itself", "This goes on as soon as HOPS has stopped, and waits up to 2 minutes for that. If HOPS still runs then, nothing is changed and this command ends.", "Stop-Process -Id 4242 -Force")
	saysAll(t, "then, a service", string(w.stopping("your HOPS 3.1.0", &service)), "Stopping your HOPS 3.1.0.", "NOT window")
	saysAll(t, "too late", (&StillRunning{On: Windows, HOPS: in}).Error(), "close it", "If it has no window", "Stop-Process -Id 4242 -Force")
}

// The lines that put HOPS's service back make it as service.txt says, and never let another account at the data.
func TestServiceBack(t *testing.T) {
	l := Layout{Root: t.TempDir(), On: Windows}
	w := &work{l: l}
	if lines := w.system().serviceBack(w); lines != nil {
		t.Errorf("there is nothing to put back: %q", lines)
	}
	text, err := winUnitText(l, UnitOptions{Data: l.at("/my data")})
	must(t, err)
	must(t, os.MkdirAll(w.keeping(), 0o700))
	must(t, os.WriteFile(w.keptUnit(), []byte(text), 0o600))
	u, err := readWinUnit(text)
	must(t, err)
	want := []string{
		"Move-Item -LiteralPath " + psText(w.keptUnit()) + " -Destination " + psText(l.Unit()) + " -Force",
		"if (Get-Service HOPSServer -ErrorAction SilentlyContinue) { sc.exe delete HOPSServer }",
		"New-Service -Name HOPSServer -DisplayName 'HOPS server' -StartupType Manual -BinaryPathName " + psText(u.Line),
		`sc.exe config HOPSServer obj= 'NT SERVICE\HOPSServer'`,
		"sc.exe failure HOPSServer reset= 86400 actions= restart/5000; sc.exe failureflag HOPSServer 1",
	}
	got := w.system().serviceBack(w)
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if string(got[i]) != want[i] {
			t.Errorf("got\n%s\nwant\n%s", got[i], want[i])
		}
	}
}

// What couldn't be cleaned up on Windows is the firewall's rule, never an account.
func TestLeftBehind_Windows(t *testing.T) {
	w := &work{l: Layout{Root: t.TempDir(), On: Windows}, made: Made{Account: true}, sys: &trialClock{}, p: Plan{Action: FreshInstall}}
	u := &undone{failed: map[string]error{stepAccount: errors.New("netsh ended with the number 1"), stepStart: errors.New("no")}}
	var p page
	w.leftBehind(&p, u)
	saysAll(t, "left", p.done(), "If you don't want the rule HOPS server of the firewall of Windows, which this command made, type: Remove-NetFirewallRule -DisplayName 'HOPS server'", "NOT account")
	p = page{}
	p.steps(w.byHandSteps(u)...)
	saysAll(t, "by hand", p.done(), "Take the rule HOPS server of the firewall of Windows away, which this command made: Remove-NetFirewallRule -DisplayName 'HOPS server'", "NOT account")
}

// When there is nothing that HOPS wrote, the screen still says where Windows wrote why.
func TestItsLog_Windows(t *testing.T) {
	w := &work{l: Layout{Root: t.TempDir(), On: Windows}, with: With{Version: "3.2.0"}}
	var p page
	w.itsLog(&p)
	saysAll(t, "nothing", p.done(), "click Start, type eventvwr and press Enter", "Service Control Manager", `What HOPS itself wrote, if it got that far, is in C:\ProgramData\HOPS logs\hops.log`, "NOT under Application", "NOT Get-Content")
	put(t, w.l.Root, "ProgramData/HOPS logs/failed-start.log", "it is broken", 0o600, longAgo)
	p = page{}
	w.itsLog(&p)
	saysAll(t, "something", p.done(), "click Start, type eventvwr and press Enter", `C:\ProgramData\HOPS logs\hops.log`, "NOT under Application", "Get-Content")
}

// The line that deletes a service is only ever for the old one: never for HOPS's own, which has the old one's place when they had the same name.
func TestWinDeletableService(t *testing.T) {
	for _, c := range []struct {
		on   System
		old  hopsfind.Install
		says string
	}{
		{Windows, hopsfind.Install{Kind: hopsfind.SystemService, Service: "My dashboards"}, "sc.exe delete 'My dashboards'"},
		{Windows, hopsfind.Install{Kind: hopsfind.SystemService, Service: "hopsserver", RunBy: `C:\hops\nssm.exe`}, ""},
		{Windows, hopsfind.Install{Kind: hopsfind.ByHand}, ""},
		{Linux, hopsfind.Install{Kind: hopsfind.SystemService, Service: "dashboards.service"}, ""},
		{Mac, hopsfind.Install{Kind: hopsfind.SystemService, Service: "com.example.dash"}, ""},
	} {
		var p page
		w := &work{l: Layout{On: c.on}, old: c.old}
		w.deletableService(&p)
		if said := p.done(); (said == "") != (c.says == "") || !strings.Contains(said, c.says) {
			t.Errorf("%v, %+v: %q", c.on, c.old, said)
		}
	}
}
