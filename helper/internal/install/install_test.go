package install

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// box is a target of each kind.
func box(t *testing.T, goos string) *fakeSys {
	switch goos {
	case "windows":
		return windowsBox(t)
	case "darwin":
		return macBox(t)
	}
	return linuxBox(t)
}

func firstLine() Options {
	return Options{HOPS: testHOPS, Code: "K7Q-ABC", Version: "3.2.0"}
}

func readSettings(t *testing.T, f *fakeSys, p string) settings.Settings {
	t.Helper()
	st, err := settings.Open(f.Local(p))
	if err != nil {
		t.Fatal(err)
	}
	return st.Get()
}

func TestLinuxInstallUsesSudoUser(t *testing.T) {
	f := linuxBox(t)
	res, err := Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := ServiceSpec{Binary: "/usr/local/bin/hops-helper", Account: "jo", SettingsPath: "/etc/hops-helper/settings.json",
		StatePath: "/var/lib/hops-helper", Group: "hops-helper"}
	if len(f.svc.installs) != 1 || f.svc.installs[0] != want {
		t.Fatalf("service %+v, want %+v", f.svc.installs, want)
	}
	unit := unitText(want)
	for _, w := range []string{"User=jo\n", "SupplementaryGroups=hops-helper\n", "StateDirectory=hops-helper\n",
		"StateDirectoryMode=0700\n",
		"ExecStart=/usr/local/bin/hops-helper run --settings /etc/hops-helper/settings.json --state /var/lib/hops-helper\n",
		"Restart=on-failure\n", "RestartSec=5\n", "WantedBy=multi-user.target\n"} {
		if !strings.Contains(unit, w) {
			t.Errorf("unit lacks %q:\n%s", w, unit)
		}
	}

	// The program, copied and executable.
	b, err := os.ReadFile(f.Local("/usr/local/bin/hops-helper"))
	if err != nil || string(b) != "helper 3.2.0" {
		t.Fatalf("binary %q %v", b, err)
	}
	if st, _ := os.Stat(f.Local("/usr/local/bin/hops-helper")); unixModes && st.Mode().Perm() != 0o755 {
		t.Errorf("binary mode %v", st.Mode())
	}

	// The settings: linked, the folder, in root's folder that only the
	// service's group may read (root:hops-helper 0750 / 0640).
	s := readSettings(t, f, "/etc/hops-helper/settings.json")
	if s != (settings.Settings{HOPS: testHOPS, HelperID: "h-1", Secret: "s3cret", Folder: "/home/jo/HOPS actions"}) {
		t.Errorf("settings %+v", s)
	}
	if f.securedFile["/etc/hops-helper/settings.json"] != 990 || f.secured["/etc/hops-helper"] != "jo" || f.groupMade != 1 {
		t.Errorf("settings not made private: %v %v (group asked %d)", f.securedFile, f.secured, f.groupMade)
	}
	// Nothing written into the account's log folder: systemd makes it.
	if f.exists("/var/lib/hops-helper") {
		t.Error("the install made the service's log folder")
	}

	// The HOPS actions folder in jo's home, with the four starter
	// examples, all made as jo.
	var exs []string
	for _, n := range starterFileNames("linux") {
		ex := "/home/jo/HOPS actions/" + n
		exs = append(exs, ex)
		st, err := os.Stat(f.Local(ex))
		if err != nil || (unixModes && st.Mode().Perm()&0o111 == 0) {
			t.Fatalf("example %s %v %v", n, st, err)
		}
	}
	if !reflect.DeepEqual(f.asAccount, []string{"jo:/home/jo/HOPS actions"}) {
		t.Errorf("account steps %q", f.asAccount)
	}

	// Paired as jo, with the folder and this computer's name.
	if len(f.pairs) != 1 {
		t.Fatalf("pairs %+v", f.pairs)
	}
	p := f.pairs[0]
	if p.hops != testHOPS || p.code != "K7Q-ABC" || p.hello.Account != "jo" || p.hello.OS != "linux" ||
		p.hello.Folder != "/home/jo/HOPS actions" || p.hello.Name != "pi4.example.lan" || p.hello.Version != "3.2.0" {
		t.Errorf("pair %+v", p)
	}

	if res.Account != "jo" || res.Folder != "/home/jo/HOPS actions" || res.Binary != "/usr/local/bin/hops-helper" ||
		res.Replaced != "" || !reflect.DeepEqual(res.Examples, exs) {
		t.Errorf("result %+v", res)
	}
	for _, w := range []string{"installed and running as jo", testHOPS, "/home/jo/HOPS actions", "(4 example scripts are in it to try)", "Settings › HOPS helpers"} {
		if !strings.Contains(res.Text, w) {
			t.Errorf("message lacks %q:\n%s", w, res.Text)
		}
	}
}

func TestLinuxNeedsSudo(t *testing.T) {
	f := linuxBox(t)
	f.priv = false
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || err.Error() != "This needs administrator rights (it sets up a service that starts at boot). Run the same command again with sudo and a space in front of it; sudo asks for your password." {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) || len(f.pairs) != 0 {
		t.Errorf("something was done: %v, pairs %v", f.files(), f.pairs)
	}
	if _, err := Uninstall(f); err == nil || err.Error() != "This needs administrator rights (it removes the HOPS helper's service). Run the same command again with sudo and a space in front of it; sudo asks for your password." {
		t.Errorf("uninstall err %v", err)
	}
}

func TestRootWithoutSudoUserNeedsAsRoot(t *testing.T) {
	for _, sudo := range []string{"", "root"} {
		f := linuxBox(t)
		f.sudo = sudo
		before := f.files()
		_, err := Install(firstLine(), f)
		if err == nil || !strings.Contains(err.Error(), "scripts would run as root") || !strings.Contains(err.Error(), "--as-root") {
			t.Fatalf("sudo %q: err %v", sudo, err)
		}
		if !reflect.DeepEqual(f.files(), before) || len(f.pairs) != 0 {
			t.Errorf("something was done: %v", f.files())
		}

		o := firstLine()
		o.AsRoot = true
		res, err := Install(o, f)
		if err != nil {
			t.Fatal(err)
		}
		if res.Account != "root" || f.svc.installs[0].Account != "root" || res.Folder != "/root/HOPS actions" {
			t.Errorf("result %+v, service %+v", res, f.svc.installs)
		}
		if !strings.Contains(res.Text, "Scripts run as root.") {
			t.Errorf("message doesn't say root:\n%s", res.Text)
		}
	}
}

func TestNoSystemdStops(t *testing.T) {
	f := linuxBox(t)
	f.svcErr = ErrNoSystemd
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || err.Error() != "This computer has no systemd, which the HOPS helper needs to start at boot. Nothing was installed." {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) || len(f.pairs) != 0 {
		t.Errorf("something was done: %v, pairs %v", f.files(), f.pairs)
	}
}

func TestPairFailureLeavesNothing(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		f := box(t, goos)
		f.pairErr = link.ErrCodeInvalid
		before := f.files()
		_, err := Install(firstLine(), f)
		if err == nil || err.Error() != "This command has been used or is over an hour old. Get a new one in HOPS: Settings › HOPS helpers › Add a computer." {
			t.Fatalf("%s: err %v", goos, err)
		}
		if !reflect.DeepEqual(f.files(), before) || len(f.svc.installs) != 0 || f.svc.stops != 0 {
			t.Errorf("%s: left %v, service %+v", goos, f.files(), f.svc)
		}
	}
}

// Any other pairing failure (HOPS unreachable) also leaves nothing, and
// says what went wrong.
func TestPairUnreachableLeavesNothing(t *testing.T) {
	f := linuxBox(t)
	f.pairErr = link.Unreachable("http://hops.example.lan:8080", refusedErr())
	before := f.files()
	_, err := Install(firstLine(), f)
	want := installFailedText + "couldn't reach HOPS at http://hops.example.lan:8080: " +
		"nothing answered at that address — is HOPS running, and is the address and port right? Nothing was installed."
	if err == nil || err.Error() != want || !errors.Is(err, link.ErrUnreachable) {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}
}

// A first install that fails after pairing takes everything back out,
// its pairing at HOPS included (H2).
func TestFailureAfterPairingIsUndone(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		f := box(t, goos)
		undoneAfterPairing(t, f)
	}
}

func undoneAfterPairing(t *testing.T, f *fakeSys) {
	f.svc.installErr = errors.New("systemctl enable: access denied")
	before := f.files()
	res, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "access denied") || !strings.Contains(err.Error(), "Nothing was installed.") ||
		!strings.Contains(err.Error(), "HOPS had added this computer; it has been removed from HOPS again.") ||
		strings.Contains(err.Error(), "remove it there") ||
		!strings.Contains(err.Error(), "The HOPS actions folder "+res.Folder+" was made and is kept.") {
		t.Fatalf("err %v", err)
	}
	if want := []string{testHOPS + " h-1.s3cret"}; !reflect.DeepEqual(f.unpairs, want) {
		t.Errorf("unpairs %q, want %q", f.unpairs, want)
	}
	// Everything but the account's folder (made as the account, left to it) is gone.
	var left []string
	for _, p := range f.files() {
		if !strings.Contains(p, "HOPS actions") {
			left = append(left, p)
		}
	}
	if !reflect.DeepEqual(left, before) {
		t.Errorf("left %v, want %v", left, before)
	}
	if f.svc.removes != 1 {
		t.Errorf("service removes %d", f.svc.removes)
	}
}

// When HOPS can't be told, the message says to remove the computer there,
// and why it wasn't removed from here.
func TestFailedUnpairSaysRemoveItThere(t *testing.T) {
	f := linuxBox(t)
	f.svc.installErr = errors.New("systemctl enable: access denied")
	f.unpairErr = link.Unreachable(testHOPS, refusedErr())
	_, err := Install(firstLine(), f)
	want := " HOPS has already added this computer: remove it there (Settings › HOPS helpers) and get a new command." +
		" (It couldn't be removed from here: can't reach HOPS at " + testHOPS + ": nothing answered at that address — is HOPS running, and is the address and port right?)"
	if err == nil || !strings.Contains(err.Error(), want) || len(f.unpairs) != 1 {
		t.Fatalf("err %v, unpairs %v", err, f.unpairs)
	}
}

// Only a pairing made in this run is undone: a refused code, a failed
// update or re-pair (the computer was in HOPS already), and an install
// that is in place but not running never unpair.
func TestOnlyAFailedFirstInstallUnpairs(t *testing.T) {
	f := linuxBox(t)
	f.pairErr = link.ErrCodeInvalid
	Install(firstLine(), f)
	f.pairErr = nil

	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.svc.installErr = errors.New("systemctl enable: access denied")
	o := firstLine()
	o.Code = "NEW-CODE"
	if _, err := Install(o, f); err == nil || strings.Contains(err.Error(), "removed from HOPS") {
		t.Fatalf("re-pair: err %v", err)
	}
	o.Code, o.HOPS = "", ""
	if _, err := Install(o, f); err == nil {
		t.Fatal("update: no error")
	}

	g := linuxBox(t)
	g.svc.neverRuns = true
	if _, err := Install(firstLine(), g); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Fatalf("not running: err %v", err)
	}
	if len(f.unpairs) != 0 || len(g.unpairs) != 0 {
		t.Errorf("unpaired %v %v", f.unpairs, g.unpairs)
	}

	// The program is here but the computer isn't paired (an earlier
	// uninstall left the program): the pairing this run made is new, so a
	// failure takes it back out too.
	for _, goos := range []string{"linux", "windows"} {
		h := linuxBox(t)
		if goos == "windows" {
			h = windowsBox(t)
		}
		os.MkdirAll(filepath.Dir(h.Local(h.binary())), 0o755)
		if err := os.WriteFile(h.Local(h.binary()), []byte("helper 3.1.0"), 0o755); err != nil {
			t.Fatal(err)
		}
		h.svc.installErr = errors.New("setting up the service: access denied")
		_, err := Install(firstLine(), h)
		if err == nil || !strings.Contains(err.Error(), "HOPS had added this computer; it has been removed from HOPS again.") {
			t.Errorf("%s: program left, not paired: err %v", goos, err)
		}
		if want := []string{testHOPS + " h-1.s3cret"}; !reflect.DeepEqual(h.unpairs, want) {
			t.Errorf("%s: unpairs %q, want %q", goos, h.unpairs, want)
		}
	}
}

// A service that doesn't stay up is reported, with where its log is.
func TestServiceNotRunningIsReported(t *testing.T) {
	f := linuxBox(t)
	f.svc.neverRuns = true
	res, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "isn't running") || !strings.Contains(err.Error(), "/var/lib/hops-helper/helper.log") ||
		!strings.Contains(err.Error(), "journalctl -u hops-helper") {
		t.Fatalf("err %v", err)
	}
	if res.Text != "" {
		t.Errorf("it still says %q", res.Text)
	}
}

// xmlTask is the part of the task definition the test checks.
type xmlTask struct {
	Boot      *struct{ Enabled bool } `xml:"Triggers>BootTrigger"`
	Logon     *struct{}               `xml:"Triggers>LogonTrigger"`
	UserID    string                  `xml:"Principals>Principal>UserId"`
	LogonType string                  `xml:"Principals>Principal>LogonType"`
	RunLevel  string                  `xml:"Principals>Principal>RunLevel"`
	Restart   *struct {
		Interval string
		Count    int
	} `xml:"Settings>RestartOnFailure"`
	Multiple  string `xml:"Settings>MultipleInstancesPolicy"`
	TimeLimit string `xml:"Settings>ExecutionTimeLimit"`
	Command   string `xml:"Actions>Exec>Command"`
	Arguments string `xml:"Actions>Exec>Arguments"`
}

func parseTask(t *testing.T, s string) xmlTask {
	t.Helper()
	var x xmlTask
	d := xml.NewDecoder(strings.NewReader(s))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := d.Decode(&x); err != nil {
		t.Fatalf("task XML: %v\n%s", err, s)
	}
	return x
}

func TestWindowsTaskIsS4UAtStartup(t *testing.T) {
	f := windowsBox(t)
	o := firstLine()
	o.Account = `DESKTOP\jo`
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	want := ServiceSpec{Binary: `C:\Program Files\HOPS helper\hops-helper.exe`, Account: `DESKTOP\jo`,
		SettingsPath: `C:\ProgramData\HOPS helper\settings.json`, StatePath: `C:\ProgramData\HOPS helper\state`,
		StageDir: f.Local(`C:\ProgramData\HOPS helper`)}
	if len(f.svc.installs) != 1 || f.svc.installs[0] != want {
		t.Fatalf("service %+v, want %+v", f.svc.installs, want)
	}
	x := parseTask(t, taskXML(want))
	if x.Boot == nil || !x.Boot.Enabled || x.Logon != nil {
		t.Errorf("trigger: boot %v logon %v", x.Boot, x.Logon)
	}
	if x.UserID != `DESKTOP\jo` || x.LogonType != "S4U" || x.RunLevel != "LeastPrivilege" {
		t.Errorf("principal %q %q %q", x.UserID, x.LogonType, x.RunLevel)
	}
	if x.Command != want.Binary || x.Arguments != `run --settings "C:\ProgramData\HOPS helper\settings.json" --state "C:\ProgramData\HOPS helper\state"` {
		t.Errorf("action %q %q", x.Command, x.Arguments)
	}
	if x.Restart == nil || x.Restart.Interval != "PT1M" || x.Restart.Count < 1 {
		t.Errorf("restart on failure %+v", x.Restart)
	}
	if x.Multiple != "IgnoreNew" || x.TimeLimit != "PT0S" {
		t.Errorf("instances %q, time limit %q", x.Multiple, x.TimeLimit)
	}

	// The program in Program Files; the settings in ProgramData, in a
	// folder made the account's (plus SYSTEM and Administrators) before
	// the secret went in.
	if b, _ := os.ReadFile(f.Local(want.Binary)); string(b) != "helper 3.2.0" {
		t.Errorf("binary %q", b)
	}
	if f.secured[`C:\ProgramData\HOPS helper`] != `DESKTOP\jo` || f.state[`C:\ProgramData\HOPS helper\state`] != `made for DESKTOP\jo` {
		t.Errorf("secured %v, state %v", f.secured, f.state)
	}
	// Owned by Administrators; only SYSTEM and Administrators may change
	// it, the account may read (the secret is no one else's).
	if got := settingsSDDL("S-1-5-21-1-2-3-1001"); got != "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;S-1-5-21-1-2-3-1001)" {
		t.Errorf("ACL %s", got)
	}
	// The account may add and change files in state, but not delete,
	// relink or re-permission state itself.
	if got := stateSDDL("S-1-5-21-1-2-3-1001"); got != "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;;0x1200af;;;S-1-5-21-1-2-3-1001)(A;OICIIO;0x1301bf;;;S-1-5-21-1-2-3-1001)" {
		t.Errorf("state ACL %s", got)
	}
	// The folder in the account's profile keeps the profile's privacy.
	if len(f.protected) != 0 {
		t.Errorf("protected %v", f.protected)
	}
	s := readSettings(t, f, want.SettingsPath)
	if s.HelperID != "h-1" || s.Folder != `C:\Users\jo\OneDrive\Documents\HOPS actions` {
		t.Errorf("settings %+v", s)
	}
	for _, n := range starterFileNames("windows") {
		if !f.exists(`C:\Users\jo\OneDrive\Documents\HOPS actions\` + n) {
			t.Errorf("no %s in the folder", n)
		}
	}
	if res.Account != `DESKTOP\jo` || res.Binary != want.Binary {
		t.Errorf("result %+v", res)
	}
}

// The task definition goes to schtasks as UTF-16 with a byte-order mark,
// as its encoding line says, and odd account names are escaped.
func TestTaskXMLEncoding(t *testing.T) {
	spec := ServiceSpec{Binary: `C:\Program Files\HOPS helper\hops-helper.exe`, Account: `R&D\jo<1>`,
		SettingsPath: `C:\ProgramData\HOPS helper\settings.json`}
	x := parseTask(t, taskXML(spec))
	if x.UserID != `R&D\jo<1>` {
		t.Errorf("account %q", x.UserID)
	}
	b := utf16File("<a>\n")
	if want := []byte{0xFF, 0xFE, '<', 0, 'a', 0, '>', 0, '\r', 0, '\n', 0}; !reflect.DeepEqual(b, want) {
		t.Errorf("utf16File = %v", b)
	}
	for in, want := range map[string]string{
		`C:\x\settings.json`:     `C:\x\settings.json`,
		`C:\Program Data\s.json`: `"C:\Program Data\s.json"`,
		`C:\a b\`:                `"C:\a b\\"`,
		`say "hi"`:               `"say \"hi\""`,
	} {
		if got := winArg(in); got != want {
			t.Errorf("winArg(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestWindowsAccountComesFromCaller(t *testing.T) {
	f := windowsBox(t)
	o := firstLine()
	o.Account = `DESKTOP\jo`
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Account != `DESKTOP\jo` || f.svc.installs[0].Account != `DESKTOP\jo` || f.pairs[0].hello.Account != "jo" ||
		res.Folder != `C:\Users\jo\OneDrive\Documents\HOPS actions` || f.secured[`C:\ProgramData\HOPS helper`] != `DESKTOP\jo` {
		t.Errorf("result %+v, service %+v, pair %+v", res, f.svc.installs, f.pairs)
	}

	// Without --account (run by hand, elevated) it is the elevated user.
	f = windowsBox(t)
	f.current = `DESKTOP\admin`
	res, err = Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Account != `DESKTOP\admin` || f.svc.installs[0].Account != `DESKTOP\admin` {
		t.Errorf("result %+v", res)
	}

	// An account that isn't on this computer stops it before pairing.
	f = windowsBox(t)
	o.Account = `DESKTOP\nobody`
	if _, err := Install(o, f); err == nil || !strings.Contains(err.Error(), `DESKTOP\\nobody`) || len(f.pairs) != 0 {
		t.Errorf("err %v, pairs %v", err, f.pairs)
	}
}

// Ruling "1" (H1): Windows sets the helper's startup task (S4U) up only for
// the account that registers it, so an install approved by another
// administrator (a standard account, someone else's password at UAC) is
// refused before anything is paired or written.
func TestWindowsOtherAdminRefusedBeforePairing(t *testing.T) {
	f := windowsBox(t)
	f.current = `DESKTOP\admin`
	o := firstLine()
	o.Account = `DESKTOP\jo`
	empty := f.files()
	_, err := Install(o, f)
	want := "This install was approved as DESKTOP\\admin, which isn't DESKTOP\\jo"
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "must be an administrator") ||
		!strings.HasSuffix(err.Error(), "Nothing was installed.") {
		t.Fatalf("err %v", err)
	}
	if len(f.pairs) != 0 || len(f.svc.installs) != 0 || strings.Join(f.files(), "|") != strings.Join(empty, "|") {
		t.Errorf("paired %v, services %v, files %v", f.pairs, f.svc.installs, f.files())
	}

	// The same holds for an update (no code): nothing is stopped or written.
	f = windowsBox(t)
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	before := f.files()
	f.current = `DESKTOP\admin`
	up := o
	up.Code = ""
	if _, err := Install(up, f); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("update: err %v", err)
	}
	if len(f.pairs) != 1 || f.svc.stops != 0 || strings.Join(f.files(), "|") != strings.Join(before, "|") {
		t.Errorf("update: pairs %d, stops %d, files changed", len(f.pairs), f.svc.stops)
	}

	// A token whose account can't be read stops it too.
	f = windowsBox(t)
	f.tokenSID = ""
	f.current = `DESKTOP\ghost`
	if _, err := Install(o, f); err == nil || !strings.Contains(err.Error(), "which account this install runs as couldn't be found") || len(f.pairs) != 0 {
		t.Errorf("unknown token: err %v, pairs %v", err, f.pairs)
	}
}

func TestWindowsNeedsAdmin(t *testing.T) {
	f := windowsBox(t)
	f.priv = false
	before := f.files()
	// W2: every "needs administrator" says how to open an administrator PowerShell.
	how := `Open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes, or enter an administrator's name and password if it asks) and paste the command again.`
	if _, err := Install(firstLine(), f); err == nil || !strings.HasSuffix(err.Error(), " "+how) ||
		!strings.Contains(err.Error(), "starts when Windows starts). Open") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}
	if _, err := Uninstall(f); err == nil || !strings.HasSuffix(err.Error(), " "+how) ||
		!strings.Contains(err.Error(), "startup task). Open") {
		t.Errorf("uninstall err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("uninstall left %v", f.files())
	}
}

func TestReinstallKeepsPairingAndFolder(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
		if _, err := Install(firstLine(), f); err != nil {
			t.Fatal(err)
		}
		first := readSettings(t, f, settingsOf(goos))

		// The update line: a newer program, no code.
		os.WriteFile(f.self, []byte("helper 3.2.1"), 0o755)
		f.pairID, f.pairSecret = "h-other", "other"
		res, err := Install(Options{HOPS: testHOPS, Version: "3.2.1"}, f)
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if len(f.pairs) != 1 {
			t.Errorf("%s: paired again: %+v", goos, f.pairs)
		}
		if got := readSettings(t, f, settingsOf(goos)); got != first {
			t.Errorf("%s: settings %+v, want %+v", goos, got, first)
		}
		if b, _ := os.ReadFile(f.Local(f.binary())); string(b) != "helper 3.2.1" {
			t.Errorf("%s: binary %q", goos, b)
		}
		if res.Replaced != "3.1.0" || !strings.Contains(res.Text, "updated (it was 3.1.0)") {
			t.Errorf("%s: replaced %q, text %q", goos, res.Replaced, res.Text)
		}
		// The old one was stopped before its program was replaced, then
		// the service set up again.
		if f.svc.stops != 1 || len(f.svc.installs) != 2 {
			t.Errorf("%s: service %+v", goos, f.svc)
		}

		// With no address at all the update works the same.
		f.version = "3.2.1"
		res, err = Install(Options{Version: "3.2.1"}, f)
		if err != nil || !strings.Contains(res.Text, "installed again") {
			t.Errorf("%s: no address: %v %q", goos, err, res.Text)
		}
	}
}

func settingsOf(goos string) string {
	if goos == "windows" {
		return `C:\ProgramData\HOPS helper\settings.json`
	}
	return "/etc/hops-helper/settings.json"
}

// A line with a code for HOPS at a new address moves the computer (ruling
// I): the same helper id (HOPS checks its proof), the new address, the
// folder kept. Without a code, a different address is refused, pointing to
// the Move line.
func TestLineWithCodeForNewAddressMoves(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	first := readSettings(t, f, settingsOf("linux"))
	f.pairID, f.pairSecret = first.HelperID, "new"
	o := firstLine()
	o.HOPS = "http://other.example.lan:8080"
	o.Code = "MOVE-CODE"
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	if h := f.pairs[1].hello; f.pairs[1].hops != "http://other.example.lan:8080" || h.HelperID != first.HelperID || h.Secret != first.Secret {
		t.Errorf("move paired with %+v, want the current pairing (link.Pair sends only its proof)", f.pairs[1])
	}
	s := readSettings(t, f, settingsOf("linux"))
	if s.HOPS != "http://other.example.lan:8080" || s.HelperID != first.HelperID || s.Secret != "new" || s.Folder != "/home/jo/HOPS actions" {
		t.Errorf("settings %+v", s)
	}
	if res.MovedFrom != testHOPS || !strings.Contains(res.Text, "It moved from HOPS at "+testHOPS+", and is the same computer in HOPS, with its tiles.") {
		t.Errorf("result %+v", res)
	}
	_, err = Install(Options{HOPS: testHOPS, Version: "3.2.0"}, f)
	if err == nil || !strings.Contains(err.Error(), "linked to HOPS at http://other.example.lan:8080, not "+testHOPS) ||
		!strings.Contains(err.Error(), "click Manage › HOPS has a new address on this computer, and run the command it gives") {
		t.Errorf("err %v", err)
	}
}

// Once pairing has used the command's one-time code, no message says to run
// that command again: it says to get a new one.
func TestNoRunAgainOnceTheCodeIsUsed(t *testing.T) {
	const next = " Put that right, then get a new command (Settings › HOPS helpers › Add a computer)."
	again := regexp.MustCompile(`(?i)run (this|the) (install )?command again`)

	// A first install that fails after pairing.
	f := linuxBox(t)
	f.svc.installErr = errors.New("systemctl enable: access denied")
	if _, err := Install(firstLine(), f); err == nil || !strings.HasSuffix(err.Error(), next) || again.MatchString(err.Error()) {
		t.Errorf("first install: %v", err)
	}
	// The settings folder is changed while the install runs.
	f = linuxBox(t)
	f.beforeSecure = func() { os.WriteFile(f.Local("/etc/hops-helper"), nil, 0o600) }
	if _, err := Install(firstLine(), f); err == nil || !strings.Contains(err.Error(), "Delete it (sudo rm -r '/etc/hops-helper').") ||
		!strings.HasSuffix(err.Error(), next) || again.MatchString(err.Error()) {
		t.Errorf("changed folder: %v", err)
	}
	// A Mac's folder that macOS keeps from the helper.
	m := macBox(t)
	o := firstLine()
	o.Folder = "/Users/jo/Documents/HOPS actions"
	res, err := Install(o, m)
	if err != nil {
		t.Fatal(err)
	}
	want := "To use another folder (such as ~/HOPS actions), install the helper again with it (Settings › HOPS helpers › Add a computer › Options)."
	if !strings.Contains(res.Warning, want) || again.MatchString(res.Text) {
		t.Errorf("mac: %q", res.Text)
	}
}

// A line from another HOPS, which doesn't know this computer: it is new
// there (HOPS gives a new id), so the install never calls it the same
// computer with its tiles, and says what to do about the first HOPS.
func TestLineFromAnotherHOPSIsANewComputer(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.pairID, f.pairSecret = "h-new", "new"
	o := firstLine()
	o.HOPS, o.Code = "http://other.example.lan:8080", "OTHER-CODE"
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	want := "It is a new computer in this HOPS. It was linked to HOPS at " + testHOPS + ", where its tiles can't run scripts any more: " +
		"if that HOPS still lists it, remove it there (Settings › HOPS helpers).\n"
	if strings.Contains(res.Text, "same computer") || !strings.Contains(res.Text, want) {
		t.Errorf("text %q, want %q in it", res.Text, want)
	}
}

// A new install line for the HOPS this computer is already paired with
// sends the current pairing, so HOPS keeps the same helper (ruling F); the
// first pairing sends none.
func TestRepairSameHOPSSendsCurrentPairing(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	first := readSettings(t, f, settingsOf("linux"))
	if h := f.pairs[0].hello; h.HelperID != "" || h.Secret != "" {
		t.Errorf("first pairing sent id %q secret %q", h.HelperID, h.Secret)
	}

	f.pairID, f.pairSecret = first.HelperID, "rotated"
	o := firstLine()
	o.HOPS = testHOPS + "/"
	o.Code = "NEW-CODE"
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	if h := f.pairs[1].hello; h.HelperID != first.HelperID || h.Secret != first.Secret {
		t.Errorf("re-pair sent id %q secret %q, want the current pairing", h.HelperID, h.Secret)
	}
	if s := readSettings(t, f, settingsOf("linux")); s.HelperID != first.HelperID || s.Secret != "rotated" {
		t.Errorf("settings %+v", s)
	}
	if res.MovedFrom != "" {
		t.Errorf("same address reads as a move: %+v", res)
	}
}

// The helper's startup task has no network sign-in (S4U), so a network folder
// is refused before pairing, wherever it came from: --folder, a Documents
// folder kept on a server, or this account's own.
func TestWindowsNetworkFolderRefused(t *testing.T) {
	if !strings.Contains(taskXML(ServiceSpec{Account: `PC\jo`}), "<LogonType>S4U</LogonType>") {
		t.Fatal("the task signs in another way now: look again at whether it can open network folders")
	}
	const share = `\\nas\scripts\HOPS actions`
	for name, set := range map[string]func(*Options, *fakeSys){
		"given":             func(o *Options, _ *fakeSys) { o.Folder = share },
		"given with /":      func(o *Options, _ *fakeSys) { o.Folder = "//nas/scripts/HOPS actions" },
		"default":           func(o *Options, _ *fakeSys) { o.DefaultFolder = share },
		"account's default": func(o *Options, f *fakeSys) { a := f.accounts[f.current]; a.Folder = share; f.accounts[f.current] = a },
	} {
		f := windowsBox(t)
		o := firstLine()
		set(&o, f)
		before := f.files()
		_, err := Install(o, f)
		want := installFailedText + share + " is a network folder, which the HOPS helper can't open on Windows. " +
			"Choose a folder on this computer (Settings › HOPS helpers › Add a computer › Options). Nothing was installed."
		if err == nil || err.Error() != want {
			t.Errorf("%s: err %v, want %q", name, err, want)
		}
		if len(f.pairs) != 0 || !reflect.DeepEqual(f.files(), before) {
			t.Errorf("%s: paired %v, wrote %v", name, f.pairs, f.files())
		}
	}
}

// Ruling H: --default-folder is used only when the computer has no folder
// yet and the line gives no --folder.
func TestDefaultFolderOnlyWhenNone(t *testing.T) {
	f := windowsBox(t)
	o := firstLine()
	o.Account = `DESKTOP\jo`
	o.DefaultFolder = `C:\Users\jo\Documents\HOPS actions`
	res, err := Install(o, f)
	if err != nil || res.Folder != `C:\Users\jo\Documents\HOPS actions` {
		t.Fatalf("first install: %q %v", res.Folder, err)
	}
	// An update line with another default keeps the folder in use.
	o.Code, o.DefaultFolder = "", `C:\Users\jo\Other\HOPS actions`
	if res, err = Install(o, f); err != nil || res.Folder != `C:\Users\jo\Documents\HOPS actions` {
		t.Errorf("update: %q %v", res.Folder, err)
	}
	// --folder wins over the default.
	o.Folder = `C:\Users\jo\Scripts`
	if res, err = Install(o, f); err != nil || res.Folder != `C:\Users\jo\Scripts` {
		t.Errorf("--folder: %q %v", res.Folder, err)
	}
	// A relative default is refused on a computer with no folder yet.
	g := linuxBox(t)
	if _, err := Install(Options{HOPS: testHOPS, Code: "C", Version: "3.2.0", DefaultFolder: "HOPS actions"}, g); err == nil ||
		!strings.Contains(err.Error(), "must be a full path") {
		t.Errorf("relative default: %v", err)
	}
}

// Ruling G: a re-pair rotates the secret in HOPS at once, so the new one is
// saved straight after pairing and kept even when the rest of the update
// fails (no roll-back to a secret HOPS no longer knows), on both systems.
func TestRepairSecretSavedEvenWhenTheUpdateFails(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
		o := firstLine()
		if goos == "windows" {
			o.Account = `DESKTOP\jo`
		}
		if _, err := Install(o, f); err != nil {
			t.Fatal(goos, err)
		}
		first := readSettings(t, f, settingsOf(goos))
		f.pairID, f.pairSecret = first.HelperID, "rotated"
		f.svc.stopErr = errors.New("the old helper wouldn't stop")
		o.Code = "NEW-CODE"
		_, err := Install(o, f)
		if err == nil || !strings.Contains(err.Error(), "wouldn't stop") {
			t.Fatalf("%s: err %v", goos, err)
		}
		s := readSettings(t, f, settingsOf(goos))
		if s.HelperID != first.HelperID || s.Secret != "rotated" || s.HOPS != testHOPS {
			t.Errorf("%s: settings %+v, want the new secret kept", goos, s)
		}
		if goos == "linux" {
			if _, ok := f.securedFile[settingsOf(goos)]; !ok {
				t.Errorf("linux: the settings file wasn't given back to the service group")
			}
		}
	}
}

// An update that fails partway starts the helper it stopped again, says so,
// and leaves its folder as it was; when it doesn't start, it says that.
func TestFailedUpdateStartsTheHelperAgain(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		f := box(t, goos)
		if _, err := Install(firstLine(), f); err != nil {
			t.Fatal(goos, err)
		}
		first := readSettings(t, f, settingsOf(goos))
		// The new program can't be copied (as with a full disk).
		self := f.self
		f.self = filepath.Join(t.TempDir(), "gone")
		_, err := Install(Options{Version: "3.2.1"}, f)
		if err == nil || !strings.Contains(err.Error(), "copying the program") ||
			!strings.HasSuffix(err.Error(), " The HOPS helper is running again. Put that right, then run the same command again.") {
			t.Errorf("%s: err %v", goos, err)
		}
		if f.svc.stops != 1 || f.svc.starts != 1 || !f.svc.running {
			t.Errorf("%s: service %+v, want it stopped once and started once", goos, f.svc)
		}

		// With a code, that command can't be run twice.
		o := firstLine()
		o.Code, o.Account = "NEW-CODE", f.current
		f.pairID = first.HelperID
		f.svc.neverRuns = true
		_, err = Install(o, f)
		if err == nil || !strings.HasSuffix(err.Error(), " The HOPS helper isn't running now, so tiles can't run scripts on this computer. "+
			"Put that right, then get a new command (Settings › HOPS helpers › Add a computer).") {
			t.Errorf("%s: not running: err %v", goos, err)
		}
		f.svc.neverRuns = false
		f.svc.startErr = errors.New("no such service")
		if _, err = Install(Options{Version: "3.2.1"}, f); err == nil || !strings.Contains(err.Error(), "The HOPS helper isn't running now, so tiles can't run scripts on this computer.") {
			t.Errorf("%s: can't start: err %v", goos, err)
		}
		f.svc.startErr, f.self = nil, self

		// A new folder that can't be made leaves the one in use.
		if goos == "windows" {
			continue
		}
		if _, err = Install(Options{Folder: "/srv/actions", Version: "3.2.1"}, f); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: folder: err %v", goos, err)
		}
		if s := readSettings(t, f, settingsOf(goos)); s.Folder != first.Folder {
			t.Errorf("%s: the running helper's folder is now %q, want %q", goos, s.Folder, first.Folder)
		}
	}
}

// With no code and nothing paired there is nothing to link with.
func TestNoCodeNotLinked(t *testing.T) {
	f := linuxBox(t)
	before := f.files()
	_, err := Install(Options{HOPS: testHOPS, Version: "3.2.0"}, f)
	if err == nil || !strings.Contains(err.Error(), "no pairing code") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}
}

// --folder chooses the folder (made, with its parents, all the account's);
// a later line with --folder moves it; the helper's own folders are refused.
func TestFolderOption(t *testing.T) {
	f := linuxBox(t)
	o := firstLine()
	o.Folder = "/home/jo/scripts/hops"
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Folder != o.Folder || !f.exists(o.Folder+"/example-say-hello.sh") ||
		f.asAccount[0] != "jo:/home/jo/scripts/hops" {
		t.Errorf("result %+v, account steps %v", res, f.asAccount)
	}
	o = Options{Folder: "/home/jo/elsewhere", Version: "3.2.0"}
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	if s := readSettings(t, f, settingsOf("linux")); s.Folder != "/home/jo/elsewhere" {
		t.Errorf("folder %q", s.Folder)
	}
	// A folder jo may not make is refused as jo would be: root makes nothing.
	if _, err := Install(Options{Folder: "/srv/actions", Version: "3.2.0"}, f); err == nil ||
		!strings.Contains(err.Error(), "permission denied") || f.exists("/srv/actions") {
		t.Errorf("err %v", err)
	}
	for _, bad := range []string{"/etc/hops-helper", "/etc/hops-helper/x", "/var/lib/hops-helper", "/usr/local/bin", "relative/path"} {
		if _, err := Install(Options{Folder: bad, Version: "3.2.0"}, f); err == nil {
			t.Errorf("folder %s allowed", bad)
		}
	}
}

// The examples: a first install puts the four starters in a new folder;
// an update never puts back one the person deleted, nor overwrites one
// they changed; a folder that was already there is the person's and gets
// none; a failed write warns and the update line tries that one again.
func TestFirstInstallAddsTheExamplesOnce(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		f := box(t, goos)
		res, err := Install(firstLine(), f)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Examples) != 4 {
			t.Fatalf("%s: examples %q", goos, res.Examples)
		}
		names := starterFileNames(goos)
		os.Remove(f.Local(res.Examples[0]))
		mine := []byte("echo mine\n")
		os.WriteFile(f.Local(res.Examples[1]), mine, 0o644)
		res2, err := Install(Options{Version: "3.2.1"}, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.exists(res.Examples[0]) || res2.Examples != nil || strings.Contains(res2.Text, "example script") {
			t.Errorf("%s: the update put the deleted %s back: %+v", goos, names[0], res2)
		}
		if b, _ := os.ReadFile(f.Local(res.Examples[1])); string(b) != string(mine) {
			t.Errorf("%s: the update overwrote %s: %q", goos, names[1], b)
		}
	}
}

func TestExistingFolderGetsNoExample(t *testing.T) {
	f := linuxBox(t)
	os.MkdirAll(f.Local("/home/jo/HOPS actions"), 0o755)
	res, err := Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Examples != nil || f.exists("/home/jo/HOPS actions/example-say-hello.sh") || f.exists("/home/jo/HOPS actions/example-fails.sh") {
		t.Error("an example went into the person's own folder")
	}

}

func TestExampleWriteFailureWarnsAndIsRetried(t *testing.T) {
	f := linuxBox(t)
	dir := "/home/jo/HOPS actions/"
	old := writeExample
	writeExample = func(d string, ex example) (string, error) {
		if ex.Name == "example-slow-count.sh" {
			return "", errors.New("disk full")
		}
		return old(d, ex)
	}
	t.Cleanup(func() { writeExample = old })
	res, err := Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	// Only that one failed: the install worked, the others are there, and
	// the failure is told, naming the file.
	want := "The example script " + dir + "example-slow-count.sh couldn't be written: disk full. Run the install command again to try again."
	if !strings.Contains(res.Warning, want) || !strings.Contains(res.Text, want) || len(res.Examples) != 3 ||
		!strings.Contains(res.Text, "(3 example scripts are in it to try)") {
		t.Errorf("warning %q, text %q, examples %q", res.Warning, res.Text, res.Examples)
	}
	if f.exists(dir + "example-slow-count.sh") {
		t.Error("the failed example is there")
	}
	// The update line writes that one only: one the person deleted since
	// stays deleted.
	writeExample = old
	os.Remove(f.Local(dir + "example-fails.sh"))
	res, err = Install(Options{Version: "3.2.0"}, f)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Examples, []string{dir + "example-slow-count.sh"}) || !f.exists(dir+"example-slow-count.sh") ||
		f.exists(dir+"example-fails.sh") || len(f.asAccount) != 2 || res.Warning != "" ||
		!strings.Contains(res.Text, "(an example script is in it to try)") {
		t.Errorf("retry: %+v", res)
	}
	// Done: the next update writes nothing.
	os.Remove(f.Local(dir + "example-slow-count.sh"))
	if res, err := Install(Options{Version: "3.2.0"}, f); err != nil || res.Examples != nil || f.exists(dir+"example-slow-count.sh") {
		t.Errorf("after the retry: %+v %v", res, err)
	}
}

// A retry that fails again warns again, and the note keeps only those still
// missing.
func TestExampleRetryThatFailsAgain(t *testing.T) {
	f := linuxBox(t)
	dir := "/home/jo/HOPS actions/"
	old := writeExample
	failing := map[string]bool{"example-slow-count.sh": true, "example-fails.sh": true}
	writeExample = func(d string, ex example) (string, error) {
		if failing[ex.Name] {
			return "", errors.New("disk full")
		}
		return old(d, ex)
	}
	t.Cleanup(func() { writeExample = old })
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	delete(failing, "example-slow-count.sh")
	res, err := Install(Options{Version: "3.2.0"}, f)
	if err != nil {
		t.Fatal(err)
	}
	want := "The example script " + dir + "example-fails.sh couldn't be written: disk full. Run the install command again to try again."
	if !reflect.DeepEqual(res.Examples, []string{dir + "example-slow-count.sh"}) || !strings.Contains(res.Text, want) ||
		strings.Contains(res.Warning, "slow-count") {
		t.Errorf("retry: %+v", res)
	}
	ex := examples{goos: "linux", local: f.Local, configDir: "/etc/hops-helper"}
	if names, ok, err := ex.pendingExample(); !ok || err != nil || !reflect.DeepEqual(names, []string{"example-fails.sh"}) {
		t.Errorf("pending %q %v %v", names, ok, err)
	}
}

// The note holds only names; the next install that keeps the folder
// settings.json held retries just those, and says nothing more.
func TestPendingNamesRetriedInTheKeptFolder(t *testing.T) {
	f := linuxBox(t)
	dir := "/home/jo/HOPS actions/"
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	ex := examples{goos: "linux", local: f.Local, configDir: "/etc/hops-helper"}
	os.Remove(f.Local(dir + "example-say-hello.sh"))
	os.Remove(f.Local(dir + "example-fails.sh"))
	os.WriteFile(ex.record(), []byte(`{"names":["example-say-hello.sh"]}`), 0o600)
	res, err := Install(Options{Version: "3.2.0"}, f)
	if err != nil || res.Warning != "" || !reflect.DeepEqual(res.Examples, []string{dir + "example-say-hello.sh"}) ||
		f.exists(dir+"example-fails.sh") {
		t.Errorf("%+v %v", res, err)
	}
	if _, err := os.Stat(ex.record()); err == nil {
		t.Error("the note is kept after the retry")
	}
}

// An install that names another folder drops the note: the new folder
// gets every starter, the old one nothing more.
func TestPendingNoteDroppedForAnotherFolder(t *testing.T) {
	f := linuxBox(t)
	old := writeExample
	writeExample = func(d string, ex example) (string, error) {
		if ex.Name == "example-slow-count.sh" {
			return "", errors.New("disk full")
		}
		return old(d, ex)
	}
	t.Cleanup(func() { writeExample = old })
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	writeExample = old
	ex := examples{goos: "linux", local: f.Local, configDir: "/etc/hops-helper"}
	if _, ok, _ := ex.pendingExample(); !ok {
		t.Fatal("no note after the failed write")
	}
	res, err := Install(Options{Folder: "/home/jo/elsewhere", Version: "3.2.0"}, f)
	if err != nil || res.Warning != "" || len(res.Examples) != 4 || f.exists("/home/jo/HOPS actions/example-slow-count.sh") {
		t.Errorf("%+v %v", res, err)
	}
	if _, err := os.Stat(ex.record()); err == nil {
		t.Error("the note is kept for another folder")
	}
	// Back to the first folder later: nothing is retried there.
	res, err = Install(Options{Folder: "/home/jo/HOPS actions", Version: "3.2.0"}, f)
	if err != nil || res.Examples != nil || f.exists("/home/jo/HOPS actions/example-slow-count.sh") {
		t.Errorf("back: %+v %v", res, err)
	}
}

// A first install that fails after an example couldn't be written takes
// the retry note away with the settings folder: the failure says which
// example is missing, since no later install will write it.
func TestFailedFirstInstallNamesMissingExamples(t *testing.T) {
	f := linuxBox(t)
	old := writeExample
	writeExample = func(d string, ex example) (string, error) {
		if ex.Name == "example-slow-count.sh" {
			return "", errors.New("disk full")
		}
		return old(d, ex)
	}
	t.Cleanup(func() { writeExample = old })
	f.svc.installErr = errors.New("systemctl enable: access denied")
	_, err := Install(firstLine(), f)
	want := "The example script /home/jo/HOPS actions/example-slow-count.sh couldn't be written either: disk full."
	if err == nil || !strings.Contains(err.Error(), "Nothing was installed.") || !strings.Contains(err.Error(), want) {
		t.Errorf("err %v", err)
	}
}

// An unreadable retry note is told by the next install, not ignored.
func TestUnreadablePendingNoteWarns(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	ex := examples{goos: "linux", local: f.Local, configDir: "/etc/hops-helper"}
	os.WriteFile(ex.record(), []byte("{trunc"), 0o600)
	res, err := Install(Options{Version: "3.2.0"}, f)
	if err != nil || !strings.Contains(res.Text, "can't be read") || !strings.Contains(res.Text, "none is retried") {
		t.Errorf("%+v %v", res, err)
	}
}

func TestUninstallKeepsFolder(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		f := box(t, goos)
		res, err := Install(firstLine(), f)
		if err != nil {
			t.Fatal(err)
		}
		folder := res.Folder
		// The service's own log and lock are in the settings folder too.
		os.WriteFile(f.Local(joinPath(goos, dirPath(goos, settingsOf(goos)), "helper.log")), []byte("log"), 0o600)

		res, err = Uninstall(f)
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if f.svc.removes != 1 {
			t.Errorf("%s: service removes %d", goos, f.svc.removes)
		}
		if f.exists(f.binary()) || f.exists(dirPath(goos, settingsOf(goos))) {
			t.Errorf("%s: left %v", goos, f.files())
		}
		if goos != "linux" && f.exists(dirPath(goos, f.binary())) {
			t.Errorf("%s: program folder left: %v", goos, f.files())
		}
		if !f.exists(folder) || !f.exists(res.Folder) {
			t.Errorf("%s: the HOPS actions folder went", goos)
		}
		if res.Text != UninstalledText+folder+"\n\n"+unlistedText {
			t.Errorf("%s: message %q", goos, res.Text)
		}

		// A second uninstall finds nothing, and says so.
		res, err = Uninstall(f)
		if err != nil || res.Text != notInstalledTxt+"\nHOPS wasn't asked to remove this computer (nothing of the HOPS helper is here to ask with). If HOPS lists it, remove it in Settings › HOPS helpers." || !res.StillListed {
			t.Errorf("%s: again: %q %v", goos, res.Text, err)
		}
	}
}

// Run by the installed program itself, which Windows can't delete while it
// runs: Windows deletes it, and its folder, when the computer next restarts.
// No PowerShell is started for it (security software takes one that is hidden
// for malware, Task 5.A8g).
func TestWindowsUninstallByTheInstalledProgram(t *testing.T) {
	f := windowsBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.selfIsBin = true
	res, err := Uninstall(f)
	if err != nil {
		t.Fatal(err)
	}
	want := UninstalledText + `C:\Users\jo\OneDrive\Documents\HOPS actions` + "\nIts program goes when this computer next restarts.\n\n" + unlistedText
	if res.Text != want {
		t.Errorf("text %q, want %q", res.Text, want)
	}
	if f.exists(dirPath("windows", settingsOf("windows"))) {
		t.Error("settings left")
	}
	// The program is set aside under another name first, so a helper installed
	// again before that restart isn't deleted by it.
	dir := f.Local(dirPath("windows", f.binary()))
	if f.exists(f.binary()) || len(f.atRestart) != 2 || filepath.Dir(f.atRestart[0]) != dir || f.atRestart[1] != dir ||
		f.atRestart[0] == f.Local(f.binary()) {
		t.Errorf("deleted at the next restart: %q", f.atRestart)
	}
	if _, err := os.Stat(f.atRestart[0]); err != nil {
		t.Errorf("set aside: %v", err)
	}
}

// Run from a copy (HOPS's uninstall line does that), the program goes at once
// and nothing is left for after it: no hidden PowerShell (Task 5.A8g).
func TestWindowsUninstallFromACopy(t *testing.T) {
	f := windowsBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	res, err := Uninstall(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.atRestart) != 0 || !strings.HasPrefix(res.Text, UninstalledText) {
		t.Errorf("result %+v, at the next restart %q", res, f.atRestart)
	}
	if f.exists(f.binary()) || f.exists(dirPath("windows", f.binary())) {
		t.Error("the program or its folder is left")
	}
}

// No systemd: nothing could have been set up as a service, but files left
// by hand are still removed.
func TestUninstallWithoutSystemd(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.svcErr = ErrNoSystemd
	if _, err := Uninstall(f); err != nil {
		t.Fatal(err)
	}
	if f.exists(f.binary()) {
		t.Error("binary left")
	}
}

func TestOtherSystemsAreRefused(t *testing.T) {
	f := linuxBox(t)
	f.goos = "freebsd"
	before := f.files()
	if _, err := Install(firstLine(), f); err == nil || !strings.Contains(err.Error(), "freebsd") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}
}

// I1/I2: a settings folder the administrator didn't make (Linux: not
// root's; Windows: made by another user in ProgramData) is never used:
// the install stops before pairing and changes nothing; uninstall leaves
// it and says so.
func TestUntrustedSettingsFolderRefused(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
		dir := dirPath(goos, settingsOf(goos))
		os.MkdirAll(f.Local(dir), 0o755)
		planted := []byte(`{"hops":"http://evil.example.lan","helperId":"x","secret":"y","folder":"/etc/profile.d"}`)
		os.WriteFile(f.Local(settingsOf(goos)), planted, 0o644)
		f.untrusted[dir] = true
		before := f.files()

		_, err := Install(firstLine(), f)
		if err == nil || !strings.Contains(err.Error(), "can't trust what is in it") || !strings.Contains(err.Error(), dir) {
			t.Fatalf("%s: err %v", goos, err)
		}
		if len(f.pairs) != 0 || len(f.asAccount) != 0 || !reflect.DeepEqual(f.files(), before) {
			t.Errorf("%s: something was done: pairs %v, account %v, files %v", goos, f.pairs, f.asAccount, f.files())
		}
		// Without a code (an update) it is refused the same way.
		if _, err := Install(Options{Version: "3.2.0"}, f); err == nil || !strings.Contains(err.Error(), "can't trust") {
			t.Errorf("%s: update err %v", goos, err)
		}

		_, err = Uninstall(f)
		if err == nil || !strings.Contains(err.Error(), dir+" was left") {
			t.Errorf("%s: uninstall err %v", goos, err)
		}
		if b, _ := os.ReadFile(f.Local(settingsOf(goos))); string(b) != string(planted) {
			t.Errorf("%s: the untrusted folder was touched", goos)
		}
	}
}

// I1: the account can't steer what root writes. Its HOPS actions folder
// replaced by a link to a system folder, with an example retry pending
// (which only the install, in root's settings folder, can record): the
// update makes and writes nothing there, because the folder step runs as
// the account.
func TestPlantedLinkCannotMakeRootWrite(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	ex := examples{goos: "linux", local: f.Local, configDir: "/etc/hops-helper"}
	ex.failed("/home/jo/HOPS actions", []ExampleErr{{Name: "example-say-hello.sh", Err: "disk full"}})
	if !strings.HasPrefix(ex.record(), f.Local("/etc/hops-helper")+string(os.PathSeparator)) {
		t.Fatalf("the pending note %s isn't in root's settings folder", ex.record())
	}

	os.MkdirAll(f.Local("/etc/profile.d"), 0o755)
	os.RemoveAll(f.Local("/home/jo/HOPS actions"))
	if err := os.Symlink(f.Local("/etc/profile.d"), f.Local("/home/jo/HOPS actions")); err != nil {
		t.Fatal(err)
	}
	_, err := Install(Options{Version: "3.2.1"}, f)
	if err == nil || !strings.Contains(err.Error(), "as jo") {
		t.Errorf("err %v", err)
	}
	if left, _ := os.ReadDir(f.Local("/etc/profile.d")); len(left) != 0 {
		t.Errorf("written into /etc/profile.d: %v", left)
	}
	if f.asAccount[len(f.asAccount)-1] != "jo:/home/jo/HOPS actions" {
		t.Errorf("account steps %v", f.asAccount)
	}
}

// M2: checking the old settings changes nothing; a refused code leaves a
// damaged settings file exactly where and as it was.
func TestDamagedSettingsUntouchedUntilPaired(t *testing.T) {
	f := linuxBox(t)
	os.MkdirAll(f.Local("/etc/hops-helper"), 0o750)
	os.WriteFile(f.Local("/etc/hops-helper/settings.json"), []byte("{not json"), 0o640)
	f.pairErr = link.ErrCodeInvalid
	before := f.files()
	if _, err := Install(firstLine(), f); !errors.Is(err, link.ErrCodeInvalid) {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("files %v, want %v", f.files(), before)
	}
	// A later failure keeps the settings folder (it was there before),
	// with the damaged file set aside, not deleted.
	f.pairErr = nil
	f.svc.installErr = errors.New("no")
	res, err := Install(firstLine(), f)
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(res.Warning, "damaged") {
		t.Errorf("warning %q", res.Warning)
	}
	aside, _ := filepath.Glob(f.Local("/etc/hops-helper/settings.json.unreadable-*"))
	if len(aside) != 1 {
		t.Errorf("the damaged file wasn't kept: %v", f.files())
	}
}

// M3: an account name systemd would read otherwise (spaces, all digits,
// specifiers) goes into User= as its uid.
func TestOddAccountNameUsesUID(t *testing.T) {
	for name, want := range map[string]string{"jo": "jo", "jo.smith": "jo.smith", "jo smith": "1001", "1234": "1001", "jo%n": "1001", `AD\jo`: "1001"} {
		if got := serviceAccount("linux", Account{Name: name, UID: 1001}); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if got := serviceAccount("windows", Account{Name: `DESKTOP\jo smith`}); got != `DESKTOP\jo smith` {
		t.Errorf("windows: %q", got)
	}
	f := linuxBox(t)
	f.sudo = "jo smith"
	f.accounts["jo smith"] = Account{Name: "jo smith", UID: 1001, GID: 1001, Home: "/home/jo", Folder: "/home/jo/HOPS actions"}
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	if f.svc.installs[0].Account != "1001" {
		t.Errorf("service account %q", f.svc.installs[0].Account)
	}
}

// M4: on Windows a folder the install makes outside the account's profile
// is made the account's alone; one already there, or in the profile, isn't
// changed.
func TestWindowsFolderOutsideProfileIsProtected(t *testing.T) {
	f := windowsBox(t)
	o := firstLine()
	o.Account, o.Folder = `DESKTOP\jo`, `C:\HOPS actions`
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	if f.protected[`C:\HOPS actions`] != `folder for DESKTOP\jo` {
		t.Errorf("protected %v", f.protected)
	}
	if got := folderSDDL("S-1"); got != "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;S-1)" {
		t.Errorf("folder ACL %s", got)
	}
	f = windowsBox(t)
	os.MkdirAll(f.Local(`C:\Tools\HOPS`), 0o755)
	o.Folder = `C:\Tools\HOPS`
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	if len(f.protected) != 0 {
		t.Errorf("an existing folder was changed: %v", f.protected)
	}
}

// Uninstall on Linux also removes the service's log folder (made by
// systemd) and the hops-helper group.
func TestLinuxUninstallRemovesStateAndGroup(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(f.Local("/var/lib/hops-helper"), 0o700)
	os.WriteFile(f.Local("/var/lib/hops-helper/helper.log"), []byte("log"), 0o600)
	if _, err := Uninstall(f); err != nil {
		t.Fatal(err)
	}
	if f.exists("/var/lib/hops-helper") || !f.groupGone {
		t.Errorf("left %v, group removed %v", f.files(), f.groupGone)
	}
}

// N1: an existing state folder that is a junction (or isn't the
// administrator's) is never secured or written through: the update stops
// and says so.
func TestWindowsJunctionStateRefused(t *testing.T) {
	f := windowsBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	state := `C:\ProgramData\HOPS helper\state`
	os.MkdirAll(f.Local(`C:\Windows\System32`), 0o755)
	os.RemoveAll(f.Local(state))
	if err := os.Symlink(f.Local(`C:\Windows\System32`), f.Local(state)); err != nil {
		t.Fatal(err)
	}
	delete(f.state, state)
	_, err := Install(Options{Version: "3.2.1"}, f)
	if err == nil || !strings.Contains(err.Error(), state+" isn't a plain folder made by the administrator") {
		t.Fatalf("err %v", err)
	}
	if _, ok := f.state[state]; ok {
		t.Errorf("state was secured: %v", f.state)
	}
	if left, _ := os.ReadDir(f.Local(`C:\Windows\System32`)); len(left) != 0 {
		t.Errorf("written through the junction: %v", left)
	}
	// An existing plain state folder is only checked, never re-permissioned.
	f = windowsBox(t)
	Install(firstLine(), f)
	Install(Options{Version: "3.2.1"}, f)
	if f.state[state] != "checked" {
		t.Errorf("state %q", f.state[state])
	}
}

// N2: the settings folder, missing when checked, is swapped for a link
// while the install pairs. The secure step (by handle, or made in one
// call) finds it and stops; nothing is written through it.
func TestSettingsSwappedAfterCheckRefused(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
		dir := dirPath(goos, settingsOf(goos))
		target := f.Local("/elsewhere")
		os.MkdirAll(target, 0o755)
		f.beforeSecure = func() { os.Symlink(target, f.Local(dir)) }
		_, err := Install(firstLine(), f)
		if err == nil || !strings.Contains(err.Error(), dir+" isn't a plain folder made by the administrator") ||
			!strings.Contains(err.Error(), "Nothing was installed.") {
			t.Fatalf("%s: err %v", goos, err)
		}
		if left, _ := os.ReadDir(target); len(left) != 0 {
			t.Errorf("%s: written through the link: %v", goos, left)
		}
		if _, err := os.Lstat(f.Local(dir)); err != nil {
			t.Errorf("%s: the planted link was removed by path: %v", goos, err)
		}
	}
}

// N3/M4: the folder outside the profile is made with its own ACL in the
// same step (no later re-permissioning by path).
func TestWindowsProtectedFolderMadeInOneStep(t *testing.T) {
	f := windowsBox(t)
	o := firstLine()
	o.Account, o.Folder = `DESKTOP\jo`, `C:\HOPS actions`
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	if f.protected[`C:\HOPS actions`] != `folder for DESKTOP\jo` || !f.exists(`C:\HOPS actions\example-say-hello.bat`) || !f.exists(`C:\HOPS actions\example-fails.bat`) {
		t.Errorf("protected %v", f.protected)
	}
}

// Minor: a hops-helper group the helper didn't make is not taken over if
// it has members, and is never removed by uninstall.
func TestExistingServiceGroup(t *testing.T) {
	f := linuxBox(t)
	f.groupExists, f.groupMembers = true, []string{"mallory"}
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "already has a group named hops-helper, with members (mallory)") || len(f.pairs) != 0 {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}

	// An empty one is used, but not counted as the install's.
	f = linuxBox(t)
	f.groupExists = true
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	if f.groupMade != 0 {
		t.Error("the group was made again")
	}
	if _, err := Uninstall(f); err != nil {
		t.Fatal(err)
	}
	if f.groupGone {
		t.Error("uninstall removed a group the install didn't make")
	}

	// One the install made is recorded, and an update keeps it the
	// install's (it has the service's members by then, which is fine).
	f = linuxBox(t)
	Install(firstLine(), f)
	f.groupMembers = []string{"jo"}
	if _, err := Install(Options{Version: "3.2.1"}, f); err != nil {
		t.Fatal(err)
	}
	if rec, _ := readRecord(f.Local("/etc/hops-helper/install.json")); !rec.CreatedGroup {
		t.Errorf("record %+v", rec)
	}
	Uninstall(f)
	if !f.groupGone {
		t.Error("the install's group was kept")
	}
}

// Minor: a failed first install removes exactly what it made: the group,
// the log folder systemd made, and (in a settings folder that was there
// before) the new secret, putting the old file back.
func TestFailedFirstInstallRemovesWhatItMade(t *testing.T) {
	f := linuxBox(t)
	os.MkdirAll(f.Local("/etc/hops-helper"), 0o750)
	old := []byte(`{"folder":"/home/jo/HOPS actions"}`)
	os.WriteFile(f.Local("/etc/hops-helper/settings.json"), old, 0o640)
	f.svc.installErr = errors.New("no")
	f.svc.onInstall = func() { os.MkdirAll(f.Local("/var/lib/hops-helper"), 0o700) }
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "Nothing was installed.") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(f.Local("/etc/hops-helper/settings.json")); string(b) != string(old) {
		t.Errorf("settings now %q: the new secret was left", b)
	}
	if f.exists("/etc/hops-helper/install.json") || f.exists("/var/lib/hops-helper") || !f.groupGone {
		t.Errorf("left %v, group removed %v", f.files(), f.groupGone)
	}
}

// R1: a folder two levels below a drive's root: each missing parent is
// made with its own ACL (administrators', the account may only read), the
// folder with the account's, one at a time; nothing is made by MkdirAll.
func TestWindowsMissingParentsMadeProtected(t *testing.T) {
	f := windowsBox(t)
	o := firstLine()
	o.Account, o.Folder = `DESKTOP\jo`, `C:\Tools\Scripts\HOPS actions`
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		`C:\Tools`:                      `parent for DESKTOP\jo`,
		`C:\Tools\Scripts`:              `parent for DESKTOP\jo`,
		`C:\Tools\Scripts\HOPS actions`: `folder for DESKTOP\jo`,
	}
	if !reflect.DeepEqual(f.protected, want) {
		t.Errorf("protected %v", f.protected)
	}
	if got := parentSDDL("S-1"); got != "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;S-1)" {
		t.Errorf("parent ACL %s", got)
	}
	// Every folder up to the drive's root was checked; none is loose.
	if !reflect.DeepEqual(f.looseAsked, []string{o.Folder, `C:\Tools\Scripts`, `C:\Tools`, `C:\`}) || res.Warning != "" {
		t.Errorf("checked %q, warning %q", f.looseAsked, res.Warning)
	}
}

// R1: a folder made on the way swapped for a link before the next is made
// inside it: the walk stops, nothing is made through the link.
func TestWindowsSwapMidWalkRefused(t *testing.T) {
	f := windowsBox(t)
	elsewhere := f.Local(`C:\Windows\System32`)
	os.MkdirAll(elsewhere, 0o755)
	f.midWalk = func(p string) {
		if filepath.Base(p) == "Tools" {
			os.Remove(p)
			os.Symlink(elsewhere, p)
		}
	}
	o := firstLine()
	o.Account, o.Folder = `DESKTOP\jo`, `C:\Tools\HOPS actions`
	_, err := Install(o, f)
	if err == nil || !strings.Contains(err.Error(), "changed while the install was making it") {
		t.Fatalf("err %v", err)
	}
	if left, _ := os.ReadDir(elsewhere); len(left) != 0 {
		t.Errorf("made through the link: %v", left)
	}
	// An existing parent that is a link is refused before anything is made.
	f = windowsBox(t)
	os.MkdirAll(elsewhere, 0o755)
	os.Symlink(elsewhere, f.Local(`C:\Tools`))
	if _, err := Install(o, f); err == nil || !strings.Contains(err.Error(), "isn't a plain folder") {
		t.Errorf("err %v", err)
	}
	if left, _ := os.ReadDir(elsewhere); len(left) != 0 {
		t.Errorf("made through the link: %v", left)
	}
}

// R1: an existing folder (or folder above it) that other accounts can
// change is used as the person made it, with a warning naming it and why.
func TestWindowsLooseFolderWarns(t *testing.T) {
	f := windowsBox(t)
	os.MkdirAll(f.Local(`C:\Tools`), 0o755)
	f.loose[`C:\Tools`] = looseWhy([]ace{{SID: "S-1-5-11", Allow: true, Mask: 0x1301bf}}, "", false, "", nil)
	o := firstLine()
	o.Account, o.Folder = `DESKTOP\jo`, `C:\Tools\HOPS actions`
	res, err := Install(o, f)
	if err != nil {
		t.Fatal(err)
	}
	want := "Other accounts on this computer can change 'C:\\Tools', so they could change which scripts run. " +
		"Choose a folder only you and administrators can change. (Authenticated Users may rename or delete it, or what is in it.)"
	if !strings.Contains(res.Warning, want) || !strings.Contains(res.Text, want) {
		t.Errorf("warning %q", res.Warning)
	}
	if _, ok := f.protected[`C:\Tools`]; ok {
		t.Error("an existing folder was changed")
	}
	// Re-review 3, R3-2: a "/" in the folder is a "\", so the folder above it is still checked.
	f = windowsBox(t)
	os.MkdirAll(f.Local(`C:\Tools`), 0o755)
	f.loose[`C:\Tools`] = looseWhy([]ace{{SID: "S-1-5-11", Allow: true, Mask: 0x1301bf}}, "", false, "", nil)
	o.Folder = `C:\Tools/HOPS actions`
	if res, err := Install(o, f); err != nil || !strings.Contains(res.Warning, "'C:\\Tools'") {
		t.Errorf("slash folder: err %v, warning %q, asked %v", err, res.Warning, f.looseAsked)
	}
	// The default folder, in the profile, isn't checked.
	f = windowsBox(t)
	o.Folder = ""
	if res, _ := Install(o, f); len(f.looseAsked) != 0 || res.Warning != "" {
		t.Errorf("checked %v, warning %q", f.looseAsked, res.Warning)
	}
}

func TestLooseWhy(t *testing.T) {
	au, users, ba, sy := "S-1-5-11", "S-1-5-32-545", "S-1-5-32-544", "S-1-5-18"
	jo, bob := "S-1-5-21-1-2-3-1001", "S-1-5-21-1-2-3-1002"
	names := func(s string) string {
		if s == bob {
			return `DESKTOP\bob`
		}
		return ""
	}
	for _, c := range []struct {
		aces  []ace
		owner string
		self  bool
		want  string
	}{
		// C:\'s usual ACL: users may make folders in it, and Modify only on what is in it.
		{[]ace{{SID: au, Allow: true, Mask: 0x4}, {SID: au, Allow: true, InheritOnly: true, Mask: 0x1301bf}, {SID: users, Allow: true, Mask: 0x1200a9}}, sy, false, ""},
		{[]ace{{SID: au, Allow: true, Mask: 0x1301bf}}, ba, false, "Authenticated Users may rename or delete it, or what is in it"},
		{[]ace{{SID: users, Allow: true, Mask: 0x6}}, "", false, ""},
		{[]ace{{SID: users, Allow: true, Mask: 0x6}}, "", true, "Users may add, change or delete what is in it"},
		{[]ace{{SID: "S-1-1-0", Allow: false, Mask: 0x10000}}, "", false, ""},
		// The account itself may change its own folder.
		{[]ace{{SID: jo, Allow: true, Mask: 0x1f01ff}}, jo, true, ""},
		{[]ace{{SID: "S-1-1-0", Allow: true, Mask: 0x10000000}, {SID: au, Allow: true, Mask: 0x40}}, "", false, "Everyone, Authenticated Users may rename or delete it, or what is in it"},
		// Another named account (Re-review 3, R3-1): its rights, and its ownership, are loose.
		{[]ace{{SID: bob, Allow: true, Mask: 0x1f01ff}, {SID: ba, Allow: true, Mask: 0x1f01ff}}, ba, false, `DESKTOP\bob may rename or delete it, or what is in it`},
		{[]ace{{SID: ba, Allow: true, Mask: 0x1f01ff}}, bob, false, `DESKTOP\bob owns it`},
		{[]ace{{SID: "S-1-5-21-9-9-9-513", Allow: true, Mask: 0x10000}}, sy, false, "S-1-5-21-9-9-9-513 may rename or delete it, or what is in it"},
	} {
		if got := looseWhy(c.aces, c.owner, c.self, jo, names); got != c.want {
			t.Errorf("%+v owner %s self %v: %q, want %q", c.aces, c.owner, c.self, got, c.want)
		}
	}
	for in, want := range map[string]string{`C:\Tools\x`: `C:\Tools`, `C:\Tools`: `C:\`, `C:\`: `C:\`} {
		if got := winParent(in); got != want {
			t.Errorf("winParent(%s) = %s, want %s", in, got, want)
		}
	}
}

// m1: a group lookup that fails refuses the install (never "no group").
func TestGroupLookupFailureRefuses(t *testing.T) {
	f := linuxBox(t)
	f.groupErr = errors.New("getent group hops-helper: exit status 1")
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "looking up the hops-helper group") || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("err %v", err)
	}
	if len(f.pairs) != 0 || f.groupMade != 0 || !reflect.DeepEqual(f.files(), before) {
		t.Errorf("something was done")
	}
}

// macOS: as on Linux, the sudo user's account, root refused without
// --as-root, the settings in /etc/hops-helper for the hops-helper group;
// the log folder made for the account in /Library/Logs; a LaunchDaemon.
func TestMacInstallUsesSudoUser(t *testing.T) {
	f := macBox(t)
	res, err := Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := ServiceSpec{Binary: "/Library/Application Support/HOPS helper/hops-helper", Account: "jo", SettingsPath: "/etc/hops-helper/settings.json",
		StatePath: "/Library/Logs/HOPS helper/state", StderrPath: "/Library/Logs/HOPS helper/stderr.log", Group: "hops-helper"}
	if len(f.svc.installs) != 1 || f.svc.installs[0] != want {
		t.Fatalf("service %+v, want %+v", f.svc.installs, want)
	}
	if f.state["/Library/Logs/HOPS helper/state"] != "made for jo" {
		t.Errorf("log folder %v", f.state)
	}
	if f.securedFile["/etc/hops-helper/settings.json"] != 990 || f.secured["/etc/hops-helper"] != "jo" || f.groupMade != 1 {
		t.Errorf("settings not made private: %v %v (group asked %d)", f.securedFile, f.secured, f.groupMade)
	}
	s := readSettings(t, f, "/etc/hops-helper/settings.json")
	if s.Folder != "/Users/jo/HOPS actions" || s.Secret != "s3cret" {
		t.Errorf("settings %+v", s)
	}
	if !f.exists("/Users/jo/HOPS actions/example-say-hello.sh") || !f.exists("/Users/jo/HOPS actions/example-system-info.sh") || !reflect.DeepEqual(f.asAccount, []string{"jo:/Users/jo/HOPS actions"}) {
		t.Errorf("folder %v, account steps %q", f.files(), f.asAccount)
	}
	if p := f.pairs[0]; p.hello.OS != "darwin" || p.hello.Account != "jo" {
		t.Errorf("pair %+v", p)
	}
	if !strings.Contains(res.Text, "installed and running as jo") || strings.Contains(res.Text, "root") {
		t.Errorf("message:\n%s", res.Text)
	}
	if h := logHint("darwin", layout{StateDir: macStateDir, Stderr: macStderr}); h != "Its log is /Library/Logs/HOPS helper/state/helper.log (and /Library/Logs/HOPS helper/stderr.log, and: sudo launchctl print system/lan.hops.helper)." {
		t.Errorf("log hint %q", h)
	}

	// Without sudo, or as root with no sudo user, nothing is done.
	for _, c := range []struct {
		priv bool
		sudo string
		want string
	}{{false, "jo", "Run the same command again with sudo and a space in front of it"}, {true, "", "--as-root"}, {true, "root", "--as-root"}} {
		g := macBox(t)
		g.priv, g.sudo = c.priv, c.sudo
		before := g.files()
		if _, err := Install(firstLine(), g); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: err %v", c, err)
		}
		if !reflect.DeepEqual(g.files(), before) || len(g.pairs) != 0 {
			t.Errorf("%+v: something was done", c)
		}
	}
	g := macBox(t)
	g.sudo = ""
	o := firstLine()
	o.AsRoot = true
	if res, err := Install(o, g); err != nil || res.Account != "root" || res.Folder != "/var/root/HOPS actions" {
		t.Errorf("--as-root: %+v %v", res, err)
	}
}

// An update on a Mac keeps the pairing and folder, stops the old helper
// first, and keeps the log folder (checked, not made again).
func TestMacUpdateAndUninstall(t *testing.T) {
	f := macBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f.Local("/Library/Logs/HOPS helper/state/helper.log"), []byte("log"), 0o600)
	res, err := Install(Options{HOPS: testHOPS, Version: "3.2.1"}, f)
	if err != nil {
		t.Fatal(err)
	}
	if f.svc.stops != 1 || len(f.svc.installs) != 2 || len(f.pairs) != 1 || res.Folder != "/Users/jo/HOPS actions" {
		t.Errorf("update: %+v, service %+v, pairs %d", res, f.svc, len(f.pairs))
	}
	if f.state["/Library/Logs/HOPS helper/state"] != "checked" || !f.exists("/Library/Logs/HOPS helper/state/helper.log") {
		t.Errorf("log folder %v", f.state)
	}
	res, err = Uninstall(f)
	if err != nil {
		t.Fatal(err)
	}
	if f.exists("/Library/Logs/HOPS helper") || f.exists("/etc/hops-helper") || f.exists(f.binary()) || !f.groupGone {
		t.Errorf("left %v, group removed %v", f.files(), f.groupGone)
	}
	if !f.exists("/Users/jo/HOPS actions") || res.Text != UninstalledText+"/Users/jo/HOPS actions\n\n"+unlistedText {
		t.Errorf("uninstall %q", res.Text)
	}
}

// macOS: a folder its privacy protection keeps the service out of is used
// (the install works), with a warning that says what to do.
func TestMacProtectedFolderWarns(t *testing.T) {
	for folder, warn := range map[string]bool{
		"/Users/jo/Desktop/My scripts": true,
		"/Users/jo/documents/HOPS":     true,
		"/Users/jo/Downloads":          true,
		"/Volumes/USB/HOPS":            true,
		"/Users/jo/HOPS actions":       false,
		"/Users/jo/Desktopish":         false,
	} {
		f := macBox(t)
		os.MkdirAll(f.Local("/Volumes/USB"), 0o755)
		o := firstLine()
		o.Folder = folder
		res, err := Install(o, f)
		if strings.HasPrefix(folder, "/Volumes") {
			// The fake account may only write in its home; the warning is
			// checked directly.
			if w := macPrivacyWarning("darwin", folder, "/Users/jo"); !strings.Contains(w, "give "+macBinary+" Full Disk Access") {
				t.Errorf("%s: warning %q", folder, w)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", folder, err)
		}
		got := strings.Contains(res.Warning, "macOS keeps background services such as the HOPS helper out of") &&
			strings.Contains(res.Text, "Add a computer › Options")
		if got != warn {
			t.Errorf("%s: warning %v, want %v: %q", folder, got, warn, res.Warning)
		}
	}
	if w := macPrivacyWarning("linux", "/home/jo/Desktop", "/home/jo"); w != "" {
		t.Errorf("linux warning %q", w)
	}
}

// L5: on a Mac the helper's own folders are recognised whatever the case
// (its disk ignores case), so the log folder can't become the HOPS
// actions folder.
func TestMacOwnFolderAnyCase(t *testing.T) {
	f := macBox(t)
	o := firstLine()
	o.Folder = "/library/logs/hops helper"
	if _, err := Install(o, f); err == nil || !strings.Contains(err.Error(), "is the helper's own folder") {
		t.Errorf("err %v", err)
	}
}

// M3: on Windows the service is given the settings folder (the
// administrator's, secured before) to stage its task definition in.
func TestInstallStagesInSettingsFolder(t *testing.T) {
	f := windowsBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	if len(f.svc.installs) != 1 || f.svc.installs[0].StageDir != f.Local(`C:\ProgramData\HOPS helper`) {
		t.Errorf("service %+v", f.svc.installs)
	}
	if f.secured[`C:\ProgramData\HOPS helper`] == "" {
		t.Error("settings folder not secured")
	}
}

// L14: the Mac's program is in a folder only root may change; Linux's is
// where it was.
func TestMacLayoutRootOnlyBinary(t *testing.T) {
	mac, _ := layoutFor("darwin", macBox(t))
	lin, _ := layoutFor("linux", linuxBox(t))
	if mac.Binary != macBinary || macBinary != "/Library/Application Support/HOPS helper/hops-helper" {
		t.Errorf("mac binary %q", mac.Binary)
	}
	if lin.Binary != "/usr/local/bin/hops-helper" {
		t.Errorf("linux binary %q", lin.Binary)
	}
	f := macBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	if !f.exists(macBinary) || f.exists(oldMacBinary) || !reflect.DeepEqual(f.rootDirs, []string{"/Library/Application Support/HOPS helper"}) {
		t.Errorf("files %v, root folders made %q", f.files(), f.rootDirs)
	}
}

// macInstalledAtOldPlace is a Mac the helper was installed on before
// L14: linked, with its program in /usr/local/bin.
func macInstalledAtOldPlace(t *testing.T) *fakeSys {
	f := macBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	os.Remove(f.Local(macBinary))
	os.Remove(f.Local(dirPath("darwin", macBinary)))
	os.WriteFile(f.Local(oldMacBinary), []byte("helper 3.1.0"), 0o755)
	f.versionRan, f.rootDirs = nil, nil
	return f
}

// L14 (Review Focus 5): an update on a Mac installed at /usr/local/bin
// never runs the old program (anyone in admin may have changed it), puts
// the new one in the root-only folder, points the LaunchDaemon there and
// removes the old one, and says so.
func TestMacUpdateMovesBinaryWithoutRunningOldOne(t *testing.T) {
	f := macInstalledAtOldPlace(t)
	res, err := Install(Options{HOPS: testHOPS, Version: "3.2.0"}, f)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range f.versionRan {
		if b == oldMacBinary {
			t.Errorf("the old program was run: %q", f.versionRan)
		}
	}
	if !f.exists(macBinary) || f.exists(oldMacBinary) {
		t.Errorf("files %v", f.files())
	}
	spec := f.svc.installs[len(f.svc.installs)-1]
	if spec.Binary != macBinary || !strings.Contains(plistText(spec), "<array>\n\t\t<string>"+macBinary+"</string>") {
		t.Errorf("service %+v", spec)
	}
	if res.MovedBinary != oldMacBinary || res.Replaced != "an earlier version" {
		t.Errorf("result %+v", res)
	}
	if !strings.Contains(res.Text, "The program moved from /usr/local/bin/hops-helper to /Library/Application Support/HOPS helper/hops-helper.") ||
		!strings.Contains(res.Text, "Full Disk Access") {
		t.Errorf("text:\n%s", res.Text)
	}
	// An old "program" that is a link is removed, never followed.
	g := macInstalledAtOldPlace(t)
	os.Remove(g.Local(oldMacBinary))
	target := g.Local("/Users/jo/keep")
	os.WriteFile(target, []byte("keep"), 0o600)
	os.Symlink(target, g.Local(oldMacBinary))
	if res, err := Install(Options{HOPS: testHOPS, Version: "3.2.0"}, g); err != nil || res.MovedBinary != oldMacBinary {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Lstat(g.Local(oldMacBinary)); !os.IsNotExist(err) || !g.exists("/Users/jo/keep") {
		t.Errorf("link %v, target kept %v", err, g.exists("/Users/jo/keep"))
	}
	// A fresh install says nothing of a move.
	h := macBox(t)
	if res, err := Install(firstLine(), h); err != nil || res.MovedBinary != "" || strings.Contains(res.Text, "moved") {
		t.Errorf("fresh: %+v %v", res, err)
	}
}

// L14: the program's folder must be root's: one that isn't stops the
// install before anything is paired or written.
func TestMacBinaryFolderMustBeTrusted(t *testing.T) {
	f := macBox(t)
	os.MkdirAll(f.Local(dirPath("darwin", macBinary)), 0o755)
	f.untrusted[dirPath("darwin", macBinary)] = true
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "/Library/Application Support/HOPS helper isn't a folder owned by root") ||
		!strings.Contains(err.Error(), "(sudo rm -r '/Library/Application Support/HOPS helper')") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) || len(f.pairs) != 0 || len(f.svc.installs) != 0 {
		t.Errorf("something was done: %v, pairs %d", f.files(), len(f.pairs))
	}
}

// L14: uninstall also removes a program left at the old place.
func TestMacUninstallRemovesOldBinaryToo(t *testing.T) {
	f := macBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f.Local(oldMacBinary), []byte("helper 3.1.0"), 0o755)
	if _, err := Uninstall(f); err != nil {
		t.Fatal(err)
	}
	if f.exists(oldMacBinary) || f.exists(macBinary) || f.exists(dirPath("darwin", macBinary)) {
		t.Errorf("left %v", f.files())
	}
	// Only the old program there (an install from before L14).
	g := macInstalledAtOldPlace(t)
	if _, err := Uninstall(g); err != nil {
		t.Fatal(err)
	}
	if g.exists(oldMacBinary) {
		t.Errorf("left %v", g.files())
	}
}

// A step that failed is said when the installed program uninstalls itself
// too, and its program still goes at the next restart.
func TestWindowsUninstallByItselfSaysWhatFailed(t *testing.T) {
	f := windowsBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.selfIsBin = true
	f.svc.removeErr = errors.New("access denied")
	if _, err := Uninstall(f); err == nil || !strings.HasPrefix(err.Error(), UninstallFailedText+"removing the service: access denied") ||
		!strings.HasSuffix(err.Error(), "\n"+unlistedText) || len(f.atRestart) != 2 {
		t.Errorf("err %v, at the next restart %q", err, f.atRestart)
	}
	// A file of the person's in the program's folder is named: it stays.
	h := windowsBox(t)
	if _, err := Install(firstLine(), h); err != nil {
		t.Fatal(err)
	}
	h.selfIsBin = true
	mine := filepath.Join(h.Local(`C:\Program Files\HOPS helper`), "mine.txt")
	if err := os.WriteFile(mine, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(h); err == nil || !strings.Contains(err.Error(), "these are left, for you to delete: "+mine+"\n") {
		t.Errorf("own file in the folder: err %v", err)
	}
	// Windows refuses to delete it later: that is said, with what is left.
	g := windowsBox(t)
	if _, err := Install(firstLine(), g); err != nil {
		t.Fatal(err)
	}
	g.selfIsBin, g.atRestartErr = true, errors.New("access denied")
	if _, err := Uninstall(g); err == nil || !strings.Contains(err.Error(), "this is left, for you to delete once this computer has restarted: "+
		g.Local(`C:\Program Files\HOPS helper`)) {
		t.Errorf("not marked: err %v", err)
	}
}

// L15: uninstall asks HOPS to drop the computer, saying first that it does
// (the call may wait), and says whether HOPS still lists it: "no longer"
// only on HOPS's success, "still" when HOPS says it keeps it (one that has
// linked: its old pairing still works until it is removed there), "doesn't
// know" when HOPS refuses the pairing as removed (Remove from HOPS was done
// first), "may" with the reason when HOPS couldn't be asked or gave no
// clear answer.
func TestUninstallUnpairsUnusedOrSaysStillListed(t *testing.T) {
	for _, c := range []struct {
		err    error
		listed bool
		want   string
	}{
		{nil, false, unlistedText},
		{link.ErrEstablished, true, stillListedText},
		{link.ErrNotKnown, false, forgottenText},
		{link.Unreachable(testHOPS, refusedErr()), true,
			"Couldn't reach HOPS at " + testHOPS + ": nothing answered at that address — is HOPS running, and is the address and port right? " + mayListText},
		{link.Unreachable(testHOPS, errors.New("something odd")), true,
			"Couldn't reach HOPS at " + testHOPS + ": a network error: something odd. " + mayListText},
		{errors.New("HOPS couldn't remove it: database is locked."), true, mayListText + " (Asking HOPS failed: HOPS couldn't remove it: database is locked.)"},
	} {
		f := linuxBox(t)
		if _, err := Install(firstLine(), f); err != nil {
			t.Fatal(err)
		}
		f.unpairErr = c.err
		res, err := Uninstall(f)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{testHOPS + " h-1.s3cret"}; !reflect.DeepEqual(f.unpairs, want) || f.progressAtUnpair[0] != tellingHOPSText {
			t.Errorf("%v: unpairs %q, progress before it %q", c.err, f.unpairs, f.progressAtUnpair)
		}
		if res.StillListed != c.listed || res.Text != UninstalledText+"/home/jo/HOPS actions\n\n"+c.want {
			t.Errorf("%v: listed %v, text %q\nwant %q", c.err, res.StillListed, res.Text, c.want)
		}
	}
}

// The order Settings recommends: Remove from HOPS first, then uninstall.
// HOPS then refuses the pairing as removed (401 helper-removed); the
// uninstall says HOPS doesn't know the computer and its old pairing no
// longer works, never that it may still be listed or that a copy may work.
func TestUninstallAfterRemoveFromHOPS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"helper-removed"}`)
	}))
	defer srv.Close()
	uerr := link.Unpair(context.Background(), srv.URL, "h-1", "s3cret")
	if !errors.Is(uerr, link.ErrNotKnown) {
		t.Fatalf("a removed helper's unpair gave %v, want ErrNotKnown", uerr)
	}

	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.unpairErr = uerr
	res, err := Uninstall(f)
	if err != nil {
		t.Fatal(err)
	}
	want := UninstalledText + "/home/jo/HOPS actions\n\nHOPS doesn't know this computer any more, so its old pairing no longer works."
	if res.StillListed || res.Text != want {
		t.Errorf("listed %v, text %q\nwant %q", res.StillListed, res.Text, want)
	}
	for _, bad := range []string{"may still", "Remove it in Settings", "new pairing"} {
		if strings.Contains(res.Text, bad) {
			t.Errorf("text says %q: %q", bad, res.Text)
		}
	}
}

// L15 (M2): an uninstall that couldn't ask HOPS says so too, whatever the
// reason, also when it failed.
func TestUninstallAlwaysSaysWhetherListed(t *testing.T) {
	// The settings are gone, the program is still there.
	f := linuxBox(t)
	Install(firstLine(), f)
	os.RemoveAll(f.Local("/etc/hops-helper"))
	res, err := Uninstall(f)
	if err != nil || !res.StillListed || !strings.HasSuffix(res.Text, "\nHOPS wasn't asked to remove this computer (its settings weren't there). If HOPS lists it, remove it in Settings › HOPS helpers.") {
		t.Errorf("no settings: %+v %v", res, err)
	}
	// A settings folder the administrator didn't make: the uninstall fails,
	// and still says it.
	g := linuxBox(t)
	Install(firstLine(), g)
	g.untrusted["/etc/hops-helper"] = true
	res, err = Uninstall(g)
	if err == nil || !res.StillListed || len(g.unpairs) != 0 ||
		!strings.HasSuffix(err.Error(), "\nHOPS wasn't asked to remove this computer (its settings folder isn't the administrator's, so what is in it wasn't used). If HOPS lists it, remove it in Settings › HOPS helpers.") {
		t.Errorf("untrusted: %+v %v", res, err)
	}
	// Damaged settings.
	h := linuxBox(t)
	Install(firstLine(), h)
	os.WriteFile(h.Local("/etc/hops-helper/settings.json"), []byte("{"), 0o600)
	if res, err := Uninstall(h); err != nil || !res.StillListed || !strings.Contains(res.Text, "(its settings couldn't be read)") {
		t.Errorf("damaged: %+v %v", res, err)
	}
}

// L13: a system tool that isn't in the system's folders stops the
// install, saying which and where it was looked for.
func TestMissingSystemToolStopsInstall(t *testing.T) {
	f := linuxBox(t)
	f.groupErr = &noToolError{name: "getent", dirs: []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}}
	_, err := Install(firstLine(), f)
	if err == nil || !strings.HasSuffix(err.Error(), "Couldn't find getent in /usr/sbin, /usr/bin, /sbin or /bin. Nothing was installed.") {
		t.Errorf("err %v", err)
	}
	if len(f.pairs) != 0 {
		t.Error("paired")
	}
}

// M5: a move whose service then doesn't start still says the program
// moved (the old one is gone) and that Full Disk Access is needed again.
func TestMacMoveSaidWhenServiceFails(t *testing.T) {
	f := macInstalledAtOldPlace(t)
	f.svc.neverRuns = true
	_, err := Install(Options{HOPS: testHOPS, Version: "3.2.0"}, f)
	if err == nil || !strings.Contains(err.Error(), "isn't running") || !strings.Contains(err.Error(), movedBinaryText) {
		t.Errorf("err %v", err)
	}
}

// M7: the folder above the Mac's program folder must be root's too.
func TestMacBinaryParentMustBeTrusted(t *testing.T) {
	f := macBox(t)
	f.untrusted["/Library/Application Support"] = true
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "/Library/Application Support isn't a folder only root can change") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) || len(f.pairs) != 0 {
		t.Errorf("something was done: %v", f.files())
	}
}

// I1: install.sh's root folder for checking downloads goes at uninstall,
// also when it is all that is left; it can't be the HOPS actions folder.
func TestUninstallRemovesStageFolder(t *testing.T) {
	for goos, stage := range map[string]string{"linux": linuxStageDir, "darwin": macStageDir} {
		f := box(t, goos)
		if _, err := Install(firstLine(), f); err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(f.Local(stage+"/run.ab12"), 0o700)
		if _, err := Uninstall(f); err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if f.exists(stage) {
			t.Errorf("%s: stage left: %v", goos, f.files())
		}
		g := box(t, goos)
		os.MkdirAll(g.Local(stage), 0o700)
		res, err := Uninstall(g)
		if err != nil || g.exists(stage) || res.Text == notInstalledTxt {
			t.Errorf("%s: only the stage: %q %v, left %v", goos, res.Text, err, g.files())
		}
		o := firstLine()
		o.Folder = stage
		if _, err := Install(o, box(t, goos)); err == nil || !strings.Contains(err.Error(), "is the helper's own folder") {
			t.Errorf("%s: stage as actions folder: %v", goos, err)
		}
	}
}

// refusedErr is a connection refused as the HTTP client returns it.
func refusedErr() error {
	return &url.Error{Op: "Post", URL: testHOPS + "/api/helpers/unpair",
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}}
}
