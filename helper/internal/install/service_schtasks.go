package install

// The Windows service: a scheduled task "At startup" that runs as the
// installing account with "Do not store password" (S4U), so no password is
// asked for or kept. No build tag: the task XML and the schtasks steps are
// unit-tested everywhere, with a fake schtasks.

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// taskXML is the task's definition (Task Scheduler schema 1.2, Windows 7
// and later). Its points:
//   - BootTrigger: it starts at boot, with nobody signed in.
//   - LogonType S4U, RunLevel LeastPrivilege: it runs as the account, and
//     Windows keeps no password for it. For an administrator's account Windows
//     gives it full rights all the same, so the helper starts each script with
//     the ordinary ones (runner/rights_windows.go).
//   - RestartOnFailure: a start that Windows itself couldn't make is tried
//     again every minute (the shortest it allows). A helper that did start
//     and then ended, however it ended, is not started again (seen on
//     Windows 11): it stays stopped until the computer restarts or the task
//     is run.
//   - No time limit, not stopped on batteries or idle end; IgnoreNew so
//     only one copy ever runs; normal priority (5) for the scripts it runs.
func taskXML(spec ServiceSpec) string {
	esc := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	args := "run --settings " + winArg(spec.SettingsPath) + " --state " + winArg(spec.StatePath)
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>HOPS helper: runs the scripts in this computer's HOPS actions folder when a tile in HOPS asks. Set up by "hops-helper install"; removed by "hops-helper uninstall".</Description>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + esc(spec.Account) + `</UserId>
      <LogonType>S4U</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + esc(spec.Binary) + `</Command>
      <Arguments>` + esc(args) + `</Arguments>
    </Exec>
  </Actions>
</Task>
`
}

// winArg quotes one Windows command-line argument (the rules Go's own
// os.Args parsing follows).
func winArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for _, c := range s {
		switch c {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, 2*slashes+1))
			slashes = 0
		default:
			b.WriteString(strings.Repeat(`\`, slashes))
			slashes = 0
		}
		if c != '\\' {
			b.WriteRune(c)
		}
	}
	b.WriteString(strings.Repeat(`\`, 2*slashes))
	b.WriteByte('"')
	return b.String()
}

// utf16File is s as UTF-16 LE with a byte-order mark: what schtasks /XML
// reads for a file that says encoding="UTF-16".
func utf16File(s string) []byte {
	s = strings.ReplaceAll(s, "\n", "\r\n")
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE
	for i, c := range u {
		b[2+2*i], b[3+2*i] = byte(c), byte(c>>8)
	}
	return b
}

// schtasks is a Service run by schtasks.exe, with the task's state read
// through PowerShell's Get-ScheduledTask (its State names aren't
// translated, unlike schtasks /Query's text).
type schtasks struct {
	Schtasks   string // full path, never found through PATH
	PowerShell string
	Run        commandRunner
}

func (s *schtasks) cmd(args ...string) error {
	out, err := s.Run(s.Schtasks, args...)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("schtasks %s: %w (%s)", args[0], err, msg)
		}
		return fmt.Errorf("schtasks %s: %w", args[0], err)
	}
	return nil
}

// state is the task's State ("Ready", "Running", "Disabled", ...), or
// "Missing" when there is no such task.
func (s *schtasks) state() (string, error) {
	out, err := s.Run(s.PowerShell, "-NoProfile", "-NonInteractive", "-Command",
		"$t = Get-ScheduledTask -TaskPath '\\' -TaskName "+psQuote(taskName)+" -ErrorAction SilentlyContinue; "+
			"if ($t) { [string]$t.State } else { 'Missing' }")
	st := strings.TrimSpace(string(out))
	if err != nil || st == "" || strings.ContainsAny(st, " \r\n") {
		if err == nil {
			err = errors.New("unexpected answer")
		}
		return "", fmt.Errorf("reading the task %q: %w (%q)", taskName, err, st)
	}
	return st, nil
}

// Install stages the task XML in spec.StageDir (only administrators may
// change it, so no one can swap the definition between its writing and
// schtasks reading it; never the temporary folder) and removes it after.
func (s *schtasks) Install(spec ServiceSpec) error {
	if spec.StageDir == "" {
		return errors.New("there is no administrator-only folder to stage the task in")
	}
	f, err := os.CreateTemp(spec.StageDir, "hops-helper-task-*.xml")
	if err != nil {
		return fmt.Errorf("writing the task definition: %w", err)
	}
	name := f.Name()
	defer os.Remove(name)
	_, werr := f.Write(utf16File(taskXML(spec)))
	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("writing the task definition: %w", err)
	}
	// An older copy still running would keep running the old program.
	if err := s.Stop(); err != nil {
		return err
	}
	if err := s.cmd("/Create", "/TN", taskName, "/XML", filepath.Clean(name), "/F"); err != nil {
		return err
	}
	return s.cmd("/Run", "/TN", taskName)
}

func (s *schtasks) Stop() error {
	st, err := s.state()
	if err != nil || st != "Running" {
		return err
	}
	return s.cmd("/End", "/TN", taskName)
}

func (s *schtasks) Start() error {
	st, err := s.state()
	if err != nil || st == "Running" {
		return err
	}
	return s.cmd("/Run", "/TN", taskName)
}

func (s *schtasks) Remove() error {
	st, err := s.state()
	if err != nil || st == "Missing" {
		return err
	}
	var errs []error
	if st == "Running" {
		if err := s.cmd("/End", "/TN", taskName); err != nil {
			errs = append(errs, err)
		}
	}
	if err := s.cmd("/Delete", "/TN", taskName, "/F"); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *schtasks) Running() (bool, error) {
	st, err := s.state()
	return st == "Running", err
}

// settingsSDDL is the settings folder's security: owned by Administrators,
// protected (nothing inherited from ProgramData, where every user may read
// and make folders), full control for SYSTEM and Administrators, read for
// the account with that SID; inherited by the files in it.
func settingsSDDL(sid string) string {
	return "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;" + sid + ")"
}

// stateSDDL is the state folder's (the service's log and lock): owned by
// Administrators, protected, SYSTEM and Administrators full control. The
// account may, on the folder itself, only list, traverse, read its
// attributes and add files and folders (0x1200af: no delete, no write of
// its ACL or owner); on what is in it (inherit-only), Modify (0x1301bf).
// The account has no delete-child on the settings folder above it. As the
// account may add and change files in the folder, the helper checks at each
// start that it is still the one the install made (HoldState).
func stateSDDL(sid string) string {
	return "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;;0x1200af;;;" + sid + ")(A;OICIIO;0x1301bf;;;" + sid + ")"
}

// folderSDDL is for a HOPS actions folder the install made outside the
// account's profile: owned by Administrators, only SYSTEM, Administrators
// and the account, so no other user can change the scripts it runs.
func folderSDDL(sid string) string {
	return "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + sid + ")"
}

// parentSDDL is for a missing parent of such a folder, made by the
// install: as folderSDDL, but the account may only read and pass through
// it, so no one but administrators can rename or replace what is in it.
func parentSDDL(sid string) string {
	return "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;" + sid + ")"
}
