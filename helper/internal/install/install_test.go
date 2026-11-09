package install

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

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
	want := ServiceSpec{Binary: "/usr/local/bin/hops-helper", Account: "jo", SettingsPath: "/etc/hops-helper/settings.json"}
	if len(f.svc.installs) != 1 || f.svc.installs[0] != want {
		t.Fatalf("service %+v, want %+v", f.svc.installs, want)
	}
	unit := unitText(want)
	for _, w := range []string{"User=jo\n", "ExecStart=/usr/local/bin/hops-helper run --settings /etc/hops-helper/settings.json\n",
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
	if st, _ := os.Stat(f.Local("/usr/local/bin/hops-helper")); st.Mode().Perm() != 0o755 {
		t.Errorf("binary mode %v", st.Mode())
	}

	// The settings: linked, the folder, owned by jo in a folder that is jo's alone.
	s := readSettings(t, f, "/etc/hops-helper/settings.json")
	if s != (settings.Settings{HOPS: testHOPS, HelperID: "h-1", Secret: "s3cret", Folder: "/home/jo/HOPS actions"}) {
		t.Errorf("settings %+v", s)
	}
	if f.chowns["/etc/hops-helper/settings.json"] != "jo" || f.secured["/etc/hops-helper"] != "jo" {
		t.Errorf("settings not jo's: chowns %v secured %v", f.chowns, f.secured)
	}
	if st, _ := os.Stat(f.Local("/etc/hops-helper/settings.json")); st.Mode().Perm() != 0o600 {
		t.Errorf("settings mode %v", st.Mode())
	}

	// The HOPS actions folder in jo's home, with the example, all jo's.
	ex := "/home/jo/HOPS actions/example-say-hello.sh"
	st, err := os.Stat(f.Local(ex))
	if err != nil || st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("example %v %v", st, err)
	}
	if f.chowns["/home/jo/HOPS actions"] != "jo" || f.chowns[ex] != "jo" {
		t.Errorf("folder or example not jo's: %v", f.chowns)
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
		res.Replaced != "" || res.Example != ex {
		t.Errorf("result %+v", res)
	}
	for _, w := range []string{"installed and running as jo", testHOPS, "/home/jo/HOPS actions", "Settings › HOPS helpers"} {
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
	if err == nil || err.Error() != "Run this line with sudo (it sets up a service that starts at boot)." {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) || len(f.pairs) != 0 {
		t.Errorf("something was done: %v, pairs %v", f.files(), f.pairs)
	}
	if _, err := Uninstall(f); err == nil || !strings.Contains(err.Error(), "with sudo") {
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
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
		f.pairErr = link.ErrCodeInvalid
		before := f.files()
		_, err := Install(firstLine(), f)
		if err == nil || err.Error() != "This line has been used or is over an hour old. Get a new one in HOPS: Settings › HOPS helpers › Add a computer." {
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
	f.pairErr = errors.New("can't reach HOPS at http://hops.example.lan:8080: connection refused")
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "connection refused") || !strings.HasSuffix(err.Error(), "Nothing was installed.") {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}
}

// A first install that fails after pairing takes everything back out and
// says HOPS already lists the computer.
func TestFailureAfterPairingIsUndone(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
		undoneAfterPairing(t, f)
	}
}

func undoneAfterPairing(t *testing.T, f *fakeSys) {
	f.svc.installErr = errors.New("systemctl enable: access denied")
	before := f.files()
	_, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "access denied") || !strings.Contains(err.Error(), "Nothing was installed.") ||
		!strings.Contains(err.Error(), "HOPS has already added this computer") {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v, want %v", f.files(), before)
	}
	if f.svc.removes != 1 {
		t.Errorf("service removes %d", f.svc.removes)
	}
}

// A service that doesn't stay up is reported, with where its log is.
func TestServiceNotRunningIsReported(t *testing.T) {
	f := linuxBox(t)
	f.svc.neverRuns = true
	res, err := Install(firstLine(), f)
	if err == nil || !strings.Contains(err.Error(), "isn't running") || !strings.Contains(err.Error(), "/etc/hops-helper/helper.log") ||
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
		SettingsPath: `C:\ProgramData\HOPS helper\settings.json`}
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
	if x.Command != want.Binary || x.Arguments != `run --settings "C:\ProgramData\HOPS helper\settings.json"` {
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
	if f.secured[`C:\ProgramData\HOPS helper`] != `DESKTOP\jo` {
		t.Errorf("secured %v", f.secured)
	}
	if got := settingsSDDL("S-1-5-21-1-2-3-1001"); got != "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;S-1-5-21-1-2-3-1001)" {
		t.Errorf("ACL %s", got)
	}
	s := readSettings(t, f, want.SettingsPath)
	if s.HelperID != "h-1" || s.Folder != `C:\Users\jo\OneDrive\Documents\HOPS actions` {
		t.Errorf("settings %+v", s)
	}
	if !f.exists(`C:\Users\jo\OneDrive\Documents\HOPS actions\Example - say hello.bat`) {
		t.Error("no example in the folder")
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

func TestWindowsNeedsAdmin(t *testing.T) {
	f := windowsBox(t)
	f.priv = false
	before := f.files()
	if _, err := Install(firstLine(), f); err == nil || !strings.Contains(err.Error(), "as administrator") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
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

// An install line with a new code re-pairs (keeping the folder); one from
// another HOPS without a code is refused.
func TestReinstallWithCodeRepairs(t *testing.T) {
	f := linuxBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	f.pairID, f.pairSecret = "h-2", "new"
	o := firstLine()
	o.HOPS = "http://other.example.lan:8080"
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	s := readSettings(t, f, settingsOf("linux"))
	if s.HOPS != "http://other.example.lan:8080" || s.HelperID != "h-2" || s.Secret != "new" || s.Folder != "/home/jo/HOPS actions" {
		t.Errorf("settings %+v", s)
	}
	_, err := Install(Options{HOPS: testHOPS, Version: "3.2.0"}, f)
	if err == nil || !strings.Contains(err.Error(), "linked to a different HOPS") {
		t.Errorf("err %v", err)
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
		f.chowns["/home/jo/scripts"] != "jo" || f.chowns["/home/jo/scripts/hops"] != "jo" {
		t.Errorf("result %+v, chowns %v", res, f.chowns)
	}
	o = Options{Folder: "/srv/actions", Version: "3.2.0"}
	if _, err := Install(o, f); err != nil {
		t.Fatal(err)
	}
	if s := readSettings(t, f, settingsOf("linux")); s.Folder != "/srv/actions" {
		t.Errorf("folder %q", s.Folder)
	}
	for _, bad := range []string{"/etc/hops-helper", "/etc/hops-helper/x", "/usr/local/bin", "relative/path"} {
		if _, err := Install(Options{Folder: bad, Version: "3.2.0"}, f); err == nil {
			t.Errorf("folder %s allowed", bad)
		}
	}
}

// The example: a first install puts it in a new folder; an update never
// puts back one the person deleted; a folder that was already there is
// the person's and gets none; a failed write warns and the update line
// tries again.
func TestFirstInstallAddsTheExampleOnce(t *testing.T) {
	f := linuxBox(t)
	ex := "/home/jo/HOPS actions/example-say-hello.sh"
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	os.Remove(f.Local(ex))
	res, err := Install(Options{Version: "3.2.1"}, f)
	if err != nil {
		t.Fatal(err)
	}
	if f.exists(ex) || res.Example != "" {
		t.Error("the update put the deleted example back")
	}
}

func TestExistingFolderGetsNoExample(t *testing.T) {
	f := linuxBox(t)
	os.MkdirAll(f.Local("/home/jo/HOPS actions"), 0o755)
	res, err := Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Example != "" || f.exists("/home/jo/HOPS actions/example-say-hello.sh") {
		t.Error("an example went into the person's own folder")
	}
	if _, ok := f.chowns["/home/jo/HOPS actions"]; ok {
		t.Error("the person's own folder was given away")
	}
}

func TestExampleWriteFailureWarnsAndIsRetried(t *testing.T) {
	f := linuxBox(t)
	old := writeExample
	writeExample = func(string, example) (string, error) { return "", errors.New("disk full") }
	t.Cleanup(func() { writeExample = old })
	res, err := Install(firstLine(), f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Warning, "disk full") || !strings.Contains(res.Text, "disk full") {
		t.Errorf("warning %q, text %q", res.Warning, res.Text)
	}
	writeExample = old
	res, err = Install(Options{Version: "3.2.0"}, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Example == "" || !f.exists("/home/jo/HOPS actions/example-say-hello.sh") || f.chowns[res.Example] != "jo" {
		t.Errorf("retry: %+v", res)
	}
}

func TestUninstallKeepsFolder(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := linuxBox(t)
		if goos == "windows" {
			f = windowsBox(t)
		}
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
		if goos == "windows" && f.exists(dirPath(goos, f.binary())) {
			t.Errorf("program folder left")
		}
		if !f.exists(folder) || !f.exists(res.Folder) {
			t.Errorf("%s: the HOPS actions folder went", goos)
		}
		if !strings.HasSuffix(res.Text, folder) || !strings.HasPrefix(res.Text, UninstalledText) {
			t.Errorf("%s: message %q", goos, res.Text)
		}

		// A second uninstall finds nothing, and says so.
		res, err = Uninstall(f)
		if err != nil || res.Text != notInstalledTxt {
			t.Errorf("%s: again: %q %v", goos, res.Text, err)
		}
	}
}

// Run by the installed program itself on Windows, the program is deleted
// after it exits, by a process that then shows the final message.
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
	if !res.Later || len(f.removeLate) != 2 || f.removeLate[0] != f.binary() ||
		f.removeLate[1] != UninstalledText+`C:\Users\admin\Documents\HOPS actions` {
		t.Errorf("result %+v, remove later %q", res, f.removeLate)
	}
	if f.exists(dirPath("windows", settingsOf("windows"))) {
		t.Error("settings left")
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
	f.goos = "darwin"
	before := f.files()
	if _, err := Install(firstLine(), f); err == nil || !strings.Contains(err.Error(), "darwin") {
		t.Errorf("err %v", err)
	}
	if !reflect.DeepEqual(f.files(), before) {
		t.Errorf("left %v", f.files())
	}
}
