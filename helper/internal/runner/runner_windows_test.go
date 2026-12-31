//go:build windows

package runner

// The runner on real Windows: .bat, .cmd, .ps1 and .exe actions, exit codes,
// the order of output, Stop ending the whole process tree (the run's job
// object), the time limit, large output, and names with spaces, & and %.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
)

// winScript writes an action named file into dir (made if needed).
func winScript(t *testing.T, dir, file, body string) actions.Action {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return actions.Action{Name: strings.TrimSuffix(file, filepath.Ext(file)), File: file}
}

// bat is a batch file's text with Windows line ends.
func bat(lines ...string) string { return strings.Join(lines, "\r\n") + "\r\n" }

// winAlive reports whether process pid is still running. Only "no such
// process" counts as gone: any other error fails the test, so a check that
// couldn't look never passes as a dead process.
func winAlive(t *testing.T, pid int) bool {
	t.Helper()
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err == windows.ERROR_INVALID_PARAMETER {
		return false
	}
	if err != nil {
		t.Fatalf("checking process %d: %v", pid, err)
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		t.Fatalf("reading process %d's exit code: %v", pid, err)
	}
	return code == 259 // STILL_ACTIVE
}

func winKill(pid int) {
	if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
		windows.TerminateProcess(h, 1)
		windows.CloseHandle(h)
	}
}

// readPid waits for a pid file a script writes.
func readPid(t *testing.T, file string) int {
	t.Helper()
	for i := 0; i < 200; i++ {
		b, _ := os.ReadFile(file)
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(b))); pid > 0 {
			return pid
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s was never written", file)
	return 0
}

func TestWindowsBatExitCodeAndOrder(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	// Lines on the two streams keep their order: each stream in itself, and
	// across them when a moment passes between (they are two pipes).
	a := winScript(t, dir, "Fails with 3.bat", bat(
		"@echo off",
		"echo first",
		"echo second",
		"ping -n 2 127.0.0.1 >nul",
		">&2 echo problem one",
		">&2 echo problem two",
		"ping -n 2 127.0.0.1 >nul",
		"echo last",
		"exit /b 3",
	))
	id, err := r.Start(a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 20*time.Second)
	end := endOf(t, ev)
	if end.Status != StatusFailed || end.ExitCode == nil || *end.ExitCode != 3 {
		t.Errorf("end = %+v, want failed exit 3", end)
	}
	var got []string
	for i, e := range ev {
		if e.Seq != uint64(i+1) {
			t.Errorf("event %d has Seq %d", i, e.Seq)
		}
		if e.Kind != "end" {
			got = append(got, e.Kind+":"+e.Line)
		}
	}
	want := "out:first|out:second|err:problem one|err:problem two|out:last"
	if strings.Join(got, "|") != want {
		t.Errorf("output %q, want %q", strings.Join(got, "|"), want)
	}

	ok := winScript(t, dir, "Fine.cmd", bat("@echo off", "echo fine"))
	id, err = r.Start(ok, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev = collect(t, r, id, 20*time.Second)
	if end := endOf(t, ev); end.Status != StatusFinished || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf(".cmd end = %+v", end)
	}
	if got := lines(ev, "out"); strings.Join(got, "|") != "fine" {
		t.Errorf(".cmd out = %q", got)
	}
}

func TestWindowsPs1ExitCodeAndStreams(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	a := winScript(t, dir, "Exit four.ps1", strings.Join([]string{
		"[Console]::Out.WriteLine('from ps1')",
		"[Console]::Error.WriteLine('ps1 problem')",
		"exit 4",
	}, "\r\n"))
	id, err := r.Start(a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 30*time.Second)
	if end := endOf(t, ev); end.Status != StatusFailed || end.ExitCode == nil || *end.ExitCode != 4 {
		t.Errorf("end = %+v, want failed exit 4", end)
	}
	if got := lines(ev, "out"); strings.Join(got, "|") != "from ps1" {
		t.Errorf("out = %q", got)
	}
	if got := lines(ev, "err"); strings.Join(got, "|") != "ps1 problem" {
		t.Errorf("err = %q", got)
	}
}

// £ and ° from PowerShell and from cmd, in this computer's console character
// set, arrive as letters. (Its set must hold them: 437, 850 and 1252 do.)
func TestWindowsConsoleCharacters(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	a := winScript(t, dir, "Cost.ps1", "Write-Output ('Cost ' + [char]0xA3 + '5, 21' + [char]0xB0 + 'C')")
	id, err := r.Start(a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := lines(collect(t, r, id, 30*time.Second), "out"); strings.Join(got, "|") != "Cost £5, 21°C" {
		t.Errorf("out = %q", got)
	}
}

// An .exe action runs as it is (here a copy of Windows' hostname.exe).
func TestWindowsExe(t *testing.T) {
	r := New(testCap)
	dir := filepath.Join(t.TempDir(), "HOPS actions")
	os.MkdirAll(dir, 0o755)
	src, err := os.Open(filepath.Join(os.Getenv("SystemRoot"), "System32", "hostname.exe"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.Create(filepath.Join(dir, "Who is this.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	dst.Close()
	id, err := r.Start(actions.Action{Name: "Who is this", File: "Who is this.exe"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 20*time.Second)
	if end := endOf(t, ev); end.Status != StatusFinished {
		t.Errorf("end = %+v", end)
	}
	host, _ := os.Hostname()
	if got := lines(ev, "out"); len(got) != 1 || !strings.EqualFold(got[0], host) {
		t.Errorf("out = %q, want %q", got, host)
	}
}

// The examples leftProgramWords gives, with a quoted path: the program starts
// and runs on after the run, which needs no word about it (R21-5, R22-5). The
// program is a PowerShell that writes its process id down. (It starts in the
// Windows folder, so the test's own can be deleted while it runs.) This file is
// only built for Windows, so anywhere else this proves nothing: a check there
// (go vet) shows at most that it compiles.
func TestWindowsLeftProgramExamplesWork(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	const ps = `\System32\WindowsPowerShell\v1.0\powershell.exe"`
	batPid, ps1Pid := filepath.Join(dir, "bat.pid"), filepath.Join(dir, "ps1.pid")
	batChild := filepath.Join(dir, "child.ps1")
	winScript(t, dir, "child.ps1", "Set-Content -LiteralPath '"+batPid+"' -Value $PID; Start-Sleep 300\r\n")
	for _, c := range []struct {
		action  actions.Action
		pidFile string
	}{
		{winScript(t, dir, "left.bat", bat("@echo off", `cd /d "%SystemRoot%"`,
			`powershell -Command "Start-Process '%SystemRoot%`+strings.TrimSuffix(ps, `"`)+`' -ArgumentList '-NoProfile -ExecutionPolicy Bypass -File `+batChild+`'"`)), batPid},
		{winScript(t, dir, "left too.ps1", "Set-Location $env:SystemRoot\r\n"+
			`Start-Process "$env:SystemRoot`+ps+` -ArgumentList '-NoProfile -Command "Set-Content -LiteralPath ''`+ps1Pid+`'' -Value $PID; Start-Sleep 300"'`+"\r\n"), ps1Pid},
	} {
		id, err := r.Start(c.action, dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		ev := collect(t, r, id, 30*time.Second)
		if end := endOf(t, ev); end.Status != StatusFinished || end.Reason != "" || len(lines(ev, "err")) != 0 {
			t.Errorf("%s: end %+v (err %q), want finished, no reason and no error", c.action.File, end, lines(ev, "err"))
		}
		pid := readPid(t, c.pidFile)
		if !winAlive(t, pid) {
			t.Errorf("%s: the program it started doesn't run on", c.action.File)
		}
		winKill(pid)
	}
}

// Names with spaces, & and % (in the folder and the file) reach the script
// whole, for .bat and .ps1.
func TestWindowsAwkwardNames(t *testing.T) {
	r := New(testCap)
	dir := filepath.Join(t.TempDir(), "My HOPS actions & 50% more")
	b := winScript(t, dir, "Name with spaces & 100% done.bat", bat(
		"@echo off",
		`echo "%~nx0"`,
		`echo "%~dp0"`,
	))
	id, err := r.Start(b, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 20*time.Second)
	if end := endOf(t, ev); end.Status != StatusFinished {
		t.Errorf(".bat end = %+v (err %q)", end, lines(ev, "err"))
	}
	want := `"Name with spaces & 100% done.bat"|"` + dir + `\"`
	if got := strings.Join(lines(ev, "out"), "|"); !strings.EqualFold(got, want) {
		t.Errorf(".bat out = %q, want %q", got, want)
	}

	p := winScript(t, dir, "Also & 100% here.ps1", "[Console]::Out.WriteLine($MyInvocation.MyCommand.Path)\r\n")
	id, err = r.Start(p, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev = collect(t, r, id, 30*time.Second)
	if end := endOf(t, ev); end.Status != StatusFinished {
		t.Errorf(".ps1 end = %+v (err %q)", end, lines(ev, "err"))
	}
	if got := lines(ev, "out"); len(got) != 1 || !strings.EqualFold(got[0], filepath.Join(dir, p.File)) {
		t.Errorf(".ps1 out = %q", got)
	}
}

// Stop ends the whole tree at once: the .bat and the PowerShell it started
// in the background, which would otherwise run on for minutes.
func TestWindowsStopKillsTree(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	childPid := filepath.Join(dir, "child.pid")
	a := winScript(t, dir, "Starts a child.bat", bat(
		"@echo off",
		`start "" /b powershell -NoProfile -Command "Set-Content -LiteralPath '%~dp0child.pid' -Value $PID; Start-Sleep 300"`,
		"echo started",
		"ping -n 300 127.0.0.1 >nul",
	))
	id, err := r.Start(a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, childPid)
	if !winAlive(t, pid) {
		t.Fatal("the child isn't running")
	}
	defer winKill(pid)

	t0 := time.Now()
	if err := r.Stop(id); err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 10*time.Second)
	end := endOf(t, ev)
	if el := time.Since(t0); el > 5*time.Second {
		t.Errorf("stop took %s", el)
	}
	if end.Status != StatusStopped || end.ExitCode != nil || end.Reason != "" {
		t.Errorf("end = %+v, want stopped, no exit code, no reason", end)
	}
	for i := 0; i < 40 && winAlive(t, pid); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if winAlive(t, pid) {
		t.Errorf("the child %d survived the stop", pid)
	}
	if got := lines(ev, "out"); len(got) == 0 || got[0] != "started" {
		t.Errorf("out = %q", got)
	}
}

// The time limit ends the run (and its tree) as timed-out.
func TestWindowsTimeLimit(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	childPid := filepath.Join(dir, "child.pid")
	a := winScript(t, dir, "Slow.bat", bat(
		"@echo off",
		`start "" /b powershell -NoProfile -Command "Set-Content -LiteralPath '%~dp0child.pid' -Value $PID; Start-Sleep 300"`,
		"ping -n 60 127.0.0.1 >nul",
	))
	t0 := time.Now()
	id, err := r.Start(a, dir, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, childPid)
	defer winKill(pid)
	end := endOf(t, collect(t, r, id, 20*time.Second))
	if end.Status != StatusTimedOut {
		t.Errorf("end = %+v, want timed-out", end)
	}
	if el := time.Since(t0); el < 3*time.Second || el > 10*time.Second {
		t.Errorf("timed out after %s", el)
	}
	if end.DurationMs < 3000 {
		t.Errorf("durationMs = %d", end.DurationMs)
	}
	for i := 0; i < 40 && winAlive(t, pid); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if winAlive(t, pid) {
		t.Errorf("the child %d survived the time limit", pid)
	}
}

// Output well over the cap: the run finishes, the newest lines are kept in
// order, and what was dropped is declared once.
func TestWindowsLargeOutput(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	const n = 40000
	a := winScript(t, dir, "Lots of output.ps1", strings.Join([]string{
		"$o = [Console]::Out",
		"$pad = 'x' * 90",
		fmt.Sprintf("for ($i = 1; $i -le %d; $i++) { $o.WriteLine(\"line $i $pad\") }", n),
		"$o.Flush()",
	}, "\r\n"))
	id, err := r.Start(a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, skipped := gather(t, r, id, 60*time.Second)
	end := got[len(got)-1].End
	if end == nil || end.Status != StatusFinished {
		t.Fatalf("end = %+v", end)
	}
	out := lines(got, "out")
	if len(out) == 0 || !strings.HasPrefix(out[len(out)-1], fmt.Sprintf("line %d ", n)) {
		t.Fatalf("last line %q", out[len(out)-1:])
	}
	// Followed live, every line arrives (or a declared gap), in order.
	if len(out)+skipped != n {
		t.Errorf("%d seen + %d trimmed = %d lines, want %d", len(out), skipped, len(out)+skipped, n)
	}
	first, _ := strconv.Atoi(strings.Fields(out[0])[1])
	for i, l := range out {
		if !strings.HasPrefix(l, fmt.Sprintf("line %d ", first+i)) {
			t.Fatalf("line %d is %q, want line %d", i, l, first+i)
		}
	}
	// A late viewer gets the trimmed note, then the newest lines in order.
	replay, _, cancel, ok := r.Subscribe(id)
	cancel()
	if !ok || len(replay) < 3 || !strings.HasPrefix(replay[0].Line, "… earlier output trimmed (") {
		t.Fatalf("replay starts %+v", replay[:min(len(replay), 1)])
	}
	rest := lines(replay[1:], "out")
	from, _ := strconv.Atoi(strings.Fields(rest[0])[1])
	if from <= 1 || from+len(rest)-1 != n || replay[len(replay)-1].Kind != "end" {
		t.Errorf("replay keeps lines %d..%d of %d", from, from+len(rest)-1, n)
	}
	for i, l := range rest {
		if !strings.HasPrefix(l, fmt.Sprintf("line %d ", from+i)) {
			t.Fatalf("replay line %d is %q, want line %d", i, l, from+i)
		}
	}
	_, _, cost, _ := kept(r, id)
	if cost > testCap {
		t.Errorf("kept cost %d is over the cap %d", cost, testCap)
	}
}

// Scripts run with the account's ordinary rights, whatever the helper has
// (Task 5.A8h): run this from an administrator's window, or as the helper's
// startup task, to prove it. The script says what it may do, what it can't
// (write where only administrators may), and who owns what it makes.
func TestWindowsScriptsRunWithOrdinaryRights(t *testing.T) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &self); err != nil {
		t.Fatal(err)
	}
	defer self.Close()
	full, err := elevated(self)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("this test itself has administrator rights: %v", full)

	r := New(testCap)
	dir := t.TempDir()
	outside := filepath.Join(os.Getenv("SystemRoot"), "hops-rights-test.txt")
	defer os.Remove(outside)
	a := winScript(t, dir, "Rights.ps1", strings.Join([]string{
		"$me = [Security.Principal.WindowsIdentity]::GetCurrent()",
		"'admin ' + (New-Object Security.Principal.WindowsPrincipal($me)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)",
		"'medium ' + [bool](whoami /groups | Select-String -SimpleMatch 'S-1-16-8192')",
		"'powers ' + @(whoami /priv | Select-String 'SeDebug|SeBackup|SeRestore|SeTakeOwnership|SeLoadDriver|SeImpersonate').Count",
		"try { Set-Content -LiteralPath '" + outside + "' -Value x -ErrorAction Stop; 'outside written' } catch { 'outside refused' }",
		"Set-Content -LiteralPath (Join-Path $PSScriptRoot 'made.txt') -Value x",
		"'owner ' + ((Get-Acl -LiteralPath (Join-Path $PSScriptRoot 'made.txt')).Owner -eq $me.Name)",
		"'child ' + (& powershell -NoProfile -Command '(New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)')",
		"'env ' + [bool]$env:USERPROFILE",
	}, "\r\n"))
	id, err := r.Start(a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 60*time.Second)
	if end := endOf(t, ev); end.Status != StatusFinished {
		t.Errorf("end = %+v (err %q)", end, lines(ev, "err"))
	}
	want := "admin False|medium True|powers 0|outside refused|owner True|child False|env True"
	if got := strings.Join(lines(ev, "out"), "|"); got != want {
		t.Errorf("the script says %q, want %q (err %q)", got, want, lines(ev, "err"))
	}
}

// A program that runs only as administrator is refused in words that say so.
func TestWindowsAdminOnlyProgram(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "dcomcnfg.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Admin only.exe"), b, 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := r.Start(actions.Action{Name: "Admin only", File: "Admin only.exe"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, collect(t, r, id, 20*time.Second)); end.Status != StatusCouldNotStart || end.Reason != needsAdminWords("Admin only.exe") {
		t.Errorf("end = %+v", end)
	}
}
