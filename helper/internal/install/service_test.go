package install

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
		PowerShell: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, TempDir: tmp, Run: fc.run}

	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Running(); ok || err != nil {
		t.Errorf("running %v %v", ok, err)
	}
	spec := ServiceSpec{Binary: `C:\Program Files\HOPS helper\hops-helper.exe`, Account: `DESKTOP\jo`,
		SettingsPath: `C:\ProgramData\HOPS helper\settings.json`}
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
