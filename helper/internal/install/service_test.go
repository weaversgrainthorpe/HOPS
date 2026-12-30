package install

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeCommands records each command and answers from a script.
type fakeCommands struct {
	calls  []string
	answer func(call string) ([]byte, error)
}

func (f *fakeCommands) run(name string, args ...string) ([]byte, error) {
	call := filepath.Base(strings.ReplaceAll(name, `\`, "/")) + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if f.answer != nil {
		return f.answer(call)
	}
	return nil, nil
}

func TestSystemdInstallStopRemove(t *testing.T) {
	unit := filepath.Join(t.TempDir(), unitName)
	fc := &fakeCommands{}
	s := &systemd{UnitPath: unit, Systemctl: "/usr/bin/systemctl", Run: fc.run}

	// Nothing installed: stop and remove do nothing.
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if len(fc.calls) != 0 {
		t.Errorf("calls %q", fc.calls)
	}

	spec := ServiceSpec{Binary: "/usr/local/bin/hops-helper", Account: "jo", SettingsPath: "/etc/hops-helper/settings.json"}
	if err := s.Install(spec); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(unit)
	if string(b) != unitText(spec) {
		t.Errorf("unit %q", b)
	}
	if st, _ := os.Stat(unit); unixModes && st.Mode().Perm() != 0o644 {
		t.Errorf("unit mode %v", st.Mode())
	}
	// restart, not "enable --now": an update must run the new program.
	want := []string{"systemctl daemon-reload", "systemctl enable hops-helper.service", "systemctl restart hops-helper.service"}
	if !reflect.DeepEqual(fc.calls, want) {
		t.Errorf("calls %q, want %q", fc.calls, want)
	}

	fc.calls = nil
	s.Stop()
	if !reflect.DeepEqual(fc.calls, []string{"systemctl stop hops-helper.service"}) {
		t.Errorf("stop calls %q", fc.calls)
	}
	fc.calls = nil
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fc.calls, []string{"systemctl disable --now hops-helper.service", "systemctl daemon-reload"}) {
		t.Errorf("remove calls %q", fc.calls)
	}
	if _, err := os.Stat(unit); !os.IsNotExist(err) {
		t.Error("unit left")
	}
}

// A failing systemctl says what it printed.
func TestSystemdFailureSaysWhy(t *testing.T) {
	fc := &fakeCommands{answer: func(call string) ([]byte, error) {
		if strings.Contains(call, "enable") {
			return []byte("Access denied\n"), errors.New("exit status 1")
		}
		return nil, nil
	}}
	s := &systemd{UnitPath: filepath.Join(t.TempDir(), unitName), Systemctl: "systemctl", Run: fc.run}
	err := s.Install(ServiceSpec{Binary: "/b", Account: "jo", SettingsPath: "/s"})
	if err == nil || !strings.Contains(err.Error(), "systemctl enable") || !strings.Contains(err.Error(), "Access denied") {
		t.Errorf("err %v", err)
	}
}

func TestSystemdRunning(t *testing.T) {
	for _, c := range []struct {
		out     string
		err     error
		running bool
		bad     bool
	}{
		{"ActiveState=active\nNRestarts=0\n", nil, true, false},
		{"ActiveState=inactive\nNRestarts=0\n", nil, false, false},
		{"ActiveState=failed\nNRestarts=3\n", nil, false, false},
		{"ActiveState=activating\nNRestarts=1\n", nil, false, false},
		{"", errors.New("exec: systemctl: not found"), false, true},
		{"Failed to connect to bus\n", errors.New("exit status 1"), false, true},
		{"nonsense\n", nil, false, true},
	} {
		fc := &fakeCommands{answer: func(string) ([]byte, error) { return []byte(c.out), c.err }}
		s := &systemd{Systemctl: "systemctl", Run: fc.run}
		running, err := s.Running()
		if running != c.running || (err != nil) != c.bad {
			t.Errorf("%q %v: running %v err %v", c.out, c.err, running, err)
		}
		if len(fc.calls) != 1 || fc.calls[0] != "systemctl show hops-helper.service --property=ActiveState,NRestarts" {
			t.Errorf("calls %q", fc.calls)
		}
	}
}

// A helper that keeps failing and being restarted is "active" now and
// then; a restart between two looks means it isn't running.
func TestSystemdRestartedIsNotRunning(t *testing.T) {
	answers := []string{"ActiveState=active\nNRestarts=2\n", "ActiveState=active\nNRestarts=3\n", "ActiveState=active\nNRestarts=3\n"}
	fc := &fakeCommands{}
	fc.answer = func(string) ([]byte, error) { a := answers[0]; answers = answers[1:]; return []byte(a), nil }
	s := &systemd{Systemctl: "systemctl", Run: fc.run}
	for i, want := range []bool{true, false, true} {
		if ok, err := s.Running(); ok != want || err != nil {
			t.Errorf("look %d: %v %v, want %v", i, ok, err, want)
		}
	}
}

// waitRunning wants two good looks in a row: one look that happens to
// catch a failing helper up isn't enough.
func TestWaitRunningNeedsTwoLooks(t *testing.T) {
	f := linuxBox(t)
	seq := &seqService{answers: []bool{true, false, true, false, true}}
	if ok, _ := waitRunning(seq, f); ok {
		t.Error("a flapping service was taken as running")
	}
	seq = &seqService{answers: []bool{false, true, true}}
	if ok, _ := waitRunning(seq, f); !ok {
		t.Error("a service that came up wasn't seen")
	}
}

type seqService struct {
	fakeService
	answers []bool
}

func (s *seqService) Running() (bool, error) {
	if len(s.answers) == 0 {
		return false, nil
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	return a, nil
}

func TestSystemdQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/local/bin/hops-helper": "/usr/local/bin/hops-helper",
		"/opt/my helper/h":           `"/opt/my helper/h"`,
		`/a"b$c%d`:                   `"/a\"b$$c%%d"`,
	} {
		if got := systemdQuote(in); got != want {
			t.Errorf("systemdQuote(%s) = %s, want %s", in, got, want)
		}
	}
}

// schtasks: the state comes from Get-ScheduledTask; an install ends a
// running copy, creates the task from a UTF-16 XML file, and runs it.
func TestSchtasksInstallStopRemove(t *testing.T) {
	state := "Missing"
	var xmlSeen []byte
	fc := &fakeCommands{}
	fc.answer = func(call string) ([]byte, error) {
		switch {
		case strings.HasPrefix(call, "powershell.exe"):
			return []byte(state + "\r\n"), nil
		case strings.HasPrefix(call, "schtasks.exe /Create"):
			f := strings.Fields(call)
			for i, a := range f {
				if a == "/XML" {
					xmlSeen, _ = os.ReadFile(f[i+1])
				}
			}
			state = "Ready"
		case strings.HasPrefix(call, "schtasks.exe /Run"):
			state = "Running"
		case strings.HasPrefix(call, "schtasks.exe /End"):
			state = "Ready"
		case strings.HasPrefix(call, "schtasks.exe /Delete"):
			state = "Missing"
		}
		return nil, nil
	}
	tmp := t.TempDir()
	s := &schtasks{Schtasks: `C:\Windows\System32\schtasks.exe`,
		PowerShell: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, Run: fc.run}

	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Running(); ok || err != nil {
		t.Errorf("running %v %v", ok, err)
	}
	spec := ServiceSpec{Binary: `C:\Program Files\HOPS helper\hops-helper.exe`, Account: `DESKTOP\jo`,
		SettingsPath: `C:\ProgramData\HOPS helper\settings.json`, StageDir: tmp}
	fc.calls = nil
	if err := s.Install(spec); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range fc.calls {
		names = append(names, strings.Join(strings.Fields(c)[:2], " "))
	}
	if !reflect.DeepEqual(names, []string{"powershell.exe -NoProfile", "schtasks.exe /Create", "schtasks.exe /Run"}) {
		t.Errorf("calls %q", fc.calls)
	}
	if !strings.Contains(fc.calls[0], "Get-ScheduledTask -TaskPath '\\' -TaskName 'HOPS helper'") {
		t.Errorf("state query %q", fc.calls[0])
	}
	if !strings.Contains(fc.calls[1], "/TN HOPS helper /XML ") || !strings.HasSuffix(fc.calls[1], " /F") {
		t.Errorf("create %q", fc.calls[1])
	}
	if !reflect.DeepEqual(xmlSeen, utf16File(taskXML(spec))) {
		t.Error("the task XML given to schtasks isn't the UTF-16 definition")
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("temporary XML left: %v", left)
	}
	if ok, err := s.Running(); !ok || err != nil {
		t.Errorf("running %v %v", ok, err)
	}

	// An update ends the running copy first.
	fc.calls = nil
	s.Install(spec)
	if len(fc.calls) < 2 || !strings.HasPrefix(fc.calls[1], "schtasks.exe /End /TN HOPS helper") {
		t.Errorf("update calls %q", fc.calls)
	}

	fc.calls = nil
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if len(fc.calls) != 3 || !strings.HasPrefix(fc.calls[1], "schtasks.exe /End") || fc.calls[2] != "schtasks.exe /Delete /TN HOPS helper /F" {
		t.Errorf("remove calls %q", fc.calls)
	}
}

// M3: the task XML is staged in the folder the install gives (the
// settings folder, which only administrators may change), never in a
// temporary folder others can write to, and is removed after.
func TestSchtasksStagesXMLInStageDir(t *testing.T) {
	stage := t.TempDir()
	var xmlPath string
	var seen []byte
	fc := &fakeCommands{answer: func(call string) ([]byte, error) {
		switch {
		case strings.HasPrefix(call, "powershell.exe"):
			return []byte("Missing\r\n"), nil
		case strings.HasPrefix(call, "schtasks.exe /Create"):
			f := strings.Fields(call)
			for i, a := range f {
				if a == "/XML" {
					xmlPath = f[i+1]
					seen, _ = os.ReadFile(xmlPath)
				}
			}
		}
		return nil, nil
	}}
	s := &schtasks{Schtasks: "schtasks.exe", PowerShell: "powershell.exe", Run: fc.run}
	spec := ServiceSpec{Binary: `C:\Program Files\HOPS helper\hops-helper.exe`, Account: `DESKTOP\jo`,
		SettingsPath: `C:\ProgramData\HOPS helper\settings.json`, StageDir: stage}
	if err := s.Install(spec); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(xmlPath) != stage || !strings.HasPrefix(filepath.Base(xmlPath), "hops-helper-task-") || len(seen) == 0 {
		t.Errorf("XML staged at %q (%d bytes), want in %s", xmlPath, len(seen), stage)
	}
	if _, err := os.Stat(xmlPath); !os.IsNotExist(err) {
		t.Errorf("staged XML left: %v", err)
	}
}

// No folder to stage the XML in: refused before schtasks is run.
func TestSchtasksRefusesEmptyStageDir(t *testing.T) {
	fc := &fakeCommands{}
	s := &schtasks{Schtasks: "schtasks.exe", PowerShell: "powershell.exe", Run: fc.run}
	err := s.Install(ServiceSpec{Binary: `C:\x\hops-helper.exe`, Account: `DESKTOP\jo`})
	if err == nil || !strings.Contains(err.Error(), "no administrator-only folder to stage the task in") {
		t.Errorf("err %v", err)
	}
	if len(fc.calls) != 0 {
		t.Errorf("calls %q", fc.calls)
	}
}

// A state that can't be read is an error, never "not running".
func TestSchtasksStateUnreadable(t *testing.T) {
	fc := &fakeCommands{answer: func(string) ([]byte, error) {
		return []byte("Get-ScheduledTask : Access is denied\r\n"), errors.New("exit status 1")
	}}
	s := &schtasks{Schtasks: "schtasks.exe", PowerShell: "powershell.exe", Run: fc.run}
	if _, err := s.Running(); err == nil {
		t.Error("no error")
	}
	if err := s.Remove(); err == nil {
		t.Error("remove: no error")
	}
}

// launchctl's answers, as a Mac gives them.
const (
	lcNotFound = "Bad request.\nCould not find service \"lan.hops.helper\" in domain for system\n"
	lcRunning  = "system/lan.hops.helper = {\n\tactive count = 1\n\tpath = /Library/LaunchDaemons/lan.hops.helper.plist\n\tstate = running\n\n\tprogram = /usr/local/bin/hops-helper\n\targuments = {\n\t\tstate = nested\n\t}\n\truns = %s\n\tpid = 412\n}\n"
	lcWaiting  = "system/lan.hops.helper = {\n\tstate = not running\n\truns = 3\n\tlast exit code = 1\n}\n"
)

func lcAnswer(loaded *bool, runs string) func(string) ([]byte, error) {
	return func(call string) ([]byte, error) {
		switch {
		case strings.HasPrefix(call, "launchctl print"):
			if !*loaded {
				return []byte(lcNotFound), errors.New("exit status 113")
			}
			return []byte(fmt.Sprintf(lcRunning, runs)), nil
		case strings.HasPrefix(call, "launchctl bootout"):
			*loaded = false
		case strings.HasPrefix(call, "launchctl bootstrap"):
			*loaded = true
		}
		return nil, nil
	}
}

func TestLaunchdInstallStopRemove(t *testing.T) {
	plist := filepath.Join(t.TempDir(), launchdLabel+".plist")
	loaded := false
	fc := &fakeCommands{answer: lcAnswer(&loaded, "1")}
	l := &launchd{PlistPath: plist, Launchctl: "/bin/launchctl", Run: fc.run, Sleep: func(time.Duration) {}}

	// Nothing installed: stop and remove do nothing but look.
	if err := l.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := l.Remove(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fc.calls, []string{"launchctl print system/lan.hops.helper"}) {
		t.Errorf("calls %q", fc.calls)
	}

	fc.calls = nil
	spec := ServiceSpec{Binary: "/usr/local/bin/hops-helper", Account: "jo", SettingsPath: "/etc/hops-helper/settings.json",
		StatePath: "/Library/Logs/HOPS helper/state", StderrPath: "/Library/Logs/HOPS helper/stderr.log", Group: "hops-helper"}
	if err := l.Install(spec); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(plist)
	if string(b) != plistText(spec) {
		t.Errorf("plist %q", b)
	}
	if st, _ := os.Stat(plist); unixModes && st.Mode().Perm() != 0o644 {
		t.Errorf("plist mode %v", st.Mode())
	}
	want := []string{"launchctl enable system/lan.hops.helper", "launchctl print system/lan.hops.helper",
		"launchctl bootstrap system " + plist}
	if !reflect.DeepEqual(fc.calls, want) {
		t.Errorf("calls %q, want %q", fc.calls, want)
	}

	// Installed again (an update): the old one is booted out first.
	fc.calls = nil
	if err := l.Install(spec); err != nil {
		t.Fatal(err)
	}
	want = []string{"launchctl enable system/lan.hops.helper", "launchctl print system/lan.hops.helper",
		"launchctl bootout system/lan.hops.helper", "launchctl print system/lan.hops.helper", "launchctl bootstrap system " + plist}
	if !reflect.DeepEqual(fc.calls, want) {
		t.Errorf("update calls %q, want %q", fc.calls, want)
	}

	fc.calls = nil
	if err := l.Stop(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fc.calls, []string{"launchctl print system/lan.hops.helper", "launchctl bootout system/lan.hops.helper",
		"launchctl print system/lan.hops.helper"}) {
		t.Errorf("stop calls %q", fc.calls)
	}
	if _, err := os.Stat(plist); err != nil {
		t.Error("stop removed the plist: it would not start at boot")
	}
	loaded = true
	fc.calls = nil
	if err := l.Remove(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fc.calls, []string{"launchctl print system/lan.hops.helper", "launchctl bootout system/lan.hops.helper",
		"launchctl print system/lan.hops.helper"}) {
		t.Errorf("remove calls %q", fc.calls)
	}
	if _, err := os.Stat(plist); !os.IsNotExist(err) {
		t.Error("plist left")
	}
}

// Start (after a failed update) starts the service that is set up, and
// leaves one that is running alone.
func TestStartAgain(t *testing.T) {
	fc := &fakeCommands{}
	if err := (&systemd{Systemctl: "systemctl", Run: fc.run}).Start(); err != nil || !reflect.DeepEqual(fc.calls, []string{"systemctl start hops-helper.service"}) {
		t.Errorf("systemd: %v %q", err, fc.calls)
	}

	state := "Ready"
	fc = &fakeCommands{answer: func(call string) ([]byte, error) {
		if strings.HasPrefix(call, "powershell") {
			return []byte(state), nil
		}
		return nil, nil
	}}
	s := &schtasks{Schtasks: "schtasks.exe", PowerShell: "powershell.exe", Run: fc.run}
	if err := s.Start(); err != nil || len(fc.calls) != 2 || fc.calls[1] != "schtasks.exe /Run /TN HOPS helper" {
		t.Errorf("schtasks: %v %q", err, fc.calls)
	}
	state, fc.calls = "Running", nil
	if err := s.Start(); err != nil || len(fc.calls) != 1 {
		t.Errorf("schtasks, running: %v %q", err, fc.calls)
	}

	loaded := false
	fc = &fakeCommands{answer: lcAnswer(&loaded, "1")}
	l := &launchd{PlistPath: "/x.plist", Launchctl: "launchctl", Run: fc.run, Sleep: func(time.Duration) {}}
	want := []string{"launchctl print system/lan.hops.helper", "launchctl bootstrap system /x.plist"}
	if err := l.Start(); err != nil || !reflect.DeepEqual(fc.calls, want) {
		t.Errorf("launchd: %v %q, want %q", err, fc.calls, want)
	}
	fc.calls = nil
	if err := l.Start(); err != nil || !reflect.DeepEqual(fc.calls, want[:1]) {
		t.Errorf("launchd, loaded: %v %q", err, fc.calls)
	}
}

// launchctl bootout returns at once; Stop waits until launchd no longer
// has the helper (it may be stopping its scripts), and says so if it never
// goes.
func TestLaunchdStopWaitsForTheHelper(t *testing.T) {
	plist := filepath.Join(t.TempDir(), "x.plist")
	os.WriteFile(plist, nil, 0o644)
	stillThere := 3
	fc := &fakeCommands{answer: func(call string) ([]byte, error) {
		if strings.HasPrefix(call, "launchctl print") {
			if stillThere == 0 {
				return []byte(lcNotFound), errors.New("exit status 113")
			}
			if stillThere < 99 {
				stillThere--
			}
			return []byte(fmt.Sprintf(lcRunning, "1")), nil
		}
		return nil, nil
	}}
	slept := 0
	l := &launchd{PlistPath: plist, Launchctl: "launchctl", Run: fc.run, Sleep: func(time.Duration) { slept++ }}
	if err := l.Stop(); err != nil || slept != 2 {
		t.Errorf("err %v, slept %d", err, slept)
	}
	stillThere, slept = 99, 0
	if err := l.Stop(); err == nil || !strings.Contains(err.Error(), "still stopping") || slept != bootoutWait {
		t.Errorf("err %v, slept %d", err, slept)
	}
}

// launchd may still be letting go of the old helper: bootstrap is tried
// again, and a bootstrap that never works says what launchctl printed.
func TestLaunchdBootstrapRetries(t *testing.T) {
	fails := 2
	fc := &fakeCommands{answer: func(call string) ([]byte, error) {
		switch {
		case strings.HasPrefix(call, "launchctl print"):
			return []byte(lcNotFound), errors.New("exit status 113")
		case strings.HasPrefix(call, "launchctl bootstrap") && fails > 0:
			fails--
			return []byte("Bootstrap failed: 5: Input/output error\n"), errors.New("exit status 5")
		}
		return nil, nil
	}}
	slept := 0
	l := &launchd{PlistPath: filepath.Join(t.TempDir(), "x.plist"), Launchctl: "launchctl", Run: fc.run, Sleep: func(time.Duration) { slept++ }}
	if err := l.Install(ServiceSpec{Binary: "/b", Account: "jo"}); err != nil || slept != 2 {
		t.Errorf("err %v, slept %d", err, slept)
	}
	fails = 99
	err := l.Install(ServiceSpec{Binary: "/b", Account: "jo"})
	if err == nil || !strings.Contains(err.Error(), "launchctl bootstrap") || !strings.Contains(err.Error(), "Input/output error") {
		t.Errorf("err %v", err)
	}
}

func TestLaunchdRunning(t *testing.T) {
	for _, c := range []struct {
		out     string
		err     error
		running bool
		bad     bool
	}{
		{fmt.Sprintf(lcRunning, "1"), nil, true, false},
		{lcWaiting, nil, false, false},
		{lcNotFound, errors.New("exit status 113"), false, false},
		{"Unrecognized target specifier.\n", errors.New("exit status 1"), false, true},
		{"", errors.New("exec: launchctl: not found"), false, true},
		{"nonsense\n", nil, false, true},
	} {
		fc := &fakeCommands{answer: func(string) ([]byte, error) { return []byte(c.out), c.err }}
		l := &launchd{Launchctl: "launchctl", Run: fc.run}
		running, err := l.Running()
		if running != c.running || (err != nil) != c.bad {
			t.Errorf("%q %v: running %v err %v", c.out, c.err, running, err)
		}
	}
	// Started again between two looks (a helper that keeps failing): not running.
	runs := []string{"2", "3", "3"}
	fc := &fakeCommands{}
	fc.answer = func(string) ([]byte, error) {
		r := runs[0]
		runs = runs[1:]
		return []byte(fmt.Sprintf(lcRunning, r)), nil
	}
	l := &launchd{Launchctl: "launchctl", Run: fc.run}
	for i, want := range []bool{true, false, true} {
		if ok, err := l.Running(); ok != want || err != nil {
			t.Errorf("look %d: %v %v, want %v", i, ok, err, want)
		}
	}
}

// The plist runs the helper as the account with the group, at load, kept
// alive only after a failure, with paths escaped as XML.
func TestPlistText(t *testing.T) {
	spec := ServiceSpec{Binary: "/usr/local/bin/hops-helper", Account: "jo", SettingsPath: "/etc/hops-helper/settings.json",
		StatePath: "/Library/Logs/HOPS helper/state", StderrPath: "/Library/Logs/HOPS helper/stderr.log", Group: "hops-helper"}
	p := plistText(spec)
	for _, w := range []string{
		"<key>Label</key>\n\t<string>lan.hops.helper</string>",
		"<array>\n\t\t<string>/usr/local/bin/hops-helper</string>\n\t\t<string>run</string>\n\t\t<string>--settings</string>\n\t\t<string>/etc/hops-helper/settings.json</string>\n\t\t<string>--state</string>\n\t\t<string>/Library/Logs/HOPS helper/state</string>\n\t\t<string>--stderr</string>\n\t\t<string>/Library/Logs/HOPS helper/stderr.log</string>\n\t</array>",
		"<key>UserName</key>\n\t<string>jo</string>",
		"<key>GroupName</key>\n\t<string>hops-helper</string>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>",
		"<key>AbandonProcessGroup</key>\n\t<false/>",
		"<key>EnvironmentVariables</key>\n\t<dict>\n\t\t<key>PATH</key>\n\t\t<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>\n\t</dict>",
		"<key>StandardErrorPath</key>\n\t<string>/Library/Logs/HOPS helper/stderr.log</string>",
	} {
		if !strings.Contains(p, w) {
			t.Errorf("plist lacks %q:\n%s", w, p)
		}
	}
	var v struct {
		XMLName xml.Name `xml:"plist"`
	}
	if err := xml.Unmarshal([]byte(plistText(ServiceSpec{Binary: "/a&b/<c>", Account: "j&o"})), &v); err != nil {
		t.Errorf("escaped plist doesn't parse: %v", err)
	}
	if p := plistText(ServiceSpec{Binary: "/b"}); strings.Contains(p, "StandardErrorPath") || strings.Contains(p, "--stderr") {
		t.Error("a spec with no stderr file names one")
	}
	if strings.Contains(plistText(ServiceSpec{Binary: "/a&b"}), "/a&b<") {
		t.Error("& not escaped")
	}
}

// The hops-helper group through dscl and dseditgroup.
func TestDSGroups(t *testing.T) {
	answers := map[string]struct {
		out string
		err error
	}{}
	fc := &fakeCommands{answer: func(call string) ([]byte, error) {
		a := answers[call]
		return []byte(a.out), a.err
	}}
	d := dsGroups{Run: fc.run}
	read := "dscl . -read /Groups/hops-helper PrimaryGroupID GroupMembership"

	answers[read] = struct {
		out string
		err error
	}{"<dscl_cmd> DS Error: -14136 (eDSRecordNotFound)\n", errors.New("exit status 56")}
	if _, _, found, err := d.lookup(ServiceGroupName); found || err != nil {
		t.Errorf("missing: found %v err %v", found, err)
	}
	if err := d.remove(ServiceGroupName); err != nil || len(fc.calls) != 2 {
		t.Errorf("remove of a missing group: %v %q", err, fc.calls)
	}
	answers[read] = struct {
		out string
		err error
	}{"eDSPermissionError\n", errors.New("exit status 1")}
	if _, _, _, err := d.lookup(ServiceGroupName); err == nil {
		t.Error("a failed read was taken as no group")
	}
	answers[read] = struct {
		out string
		err error
	}{"PrimaryGroupID: 501\nNo such key: GroupMembership\n", nil}
	if gid, members, found, err := d.lookup(ServiceGroupName); gid != 501 || len(members) != 0 || !found || err != nil {
		t.Errorf("no members: %d %q %v %v", gid, members, found, err)
	}
	fc.calls = nil
	if gid, err := d.create(ServiceGroupName); gid != 501 || err != nil {
		t.Errorf("create: %d %v", gid, err)
	}
	if fc.calls[0] != "dseditgroup -o create -r HOPS helper hops-helper" {
		t.Errorf("create calls %q", fc.calls)
	}
	fc.calls = nil
	if err := d.remove(ServiceGroupName); err != nil || fc.calls[1] != "dseditgroup -o delete hops-helper" {
		t.Errorf("remove: %v %q", err, fc.calls)
	}
	answers[read] = struct {
		out string
		err error
	}{"GroupMembership: root jo\nPrimaryGroupID: 80\n", nil}
	if gid, members, _, _ := d.lookup(ServiceGroupName); gid != 80 || strings.Join(members, ",") != "root,jo" {
		t.Errorf("members: %d %q", gid, members)
	}
	answers[read] = struct {
		out string
		err error
	}{"No such key: PrimaryGroupID\n", nil}
	if _, _, _, err := d.lookup(ServiceGroupName); err == nil {
		t.Error("an answer with no id was taken as a group")
	}
}
