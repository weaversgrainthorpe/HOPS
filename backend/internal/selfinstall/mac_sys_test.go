//go:build linux

package selfinstall

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// What the real macSys has the tools of a Mac do, and how it takes their answers. All of an install is in mac_sim_test.go.

const oursJob = "lan.hops.server"

// changes are the commands so far that change something.
func (m *aMac) changes() (all []string) {
	for _, c := range m.ran {
		if !strings.HasPrefix(c, "launchctl print") && !strings.HasPrefix(c, "dscl . -read") && !strings.HasPrefix(c, "dscl . -list") && !strings.HasPrefix(c, "lsof") {
			all = append(all, strings.ReplaceAll(c, m.c.layout.Root, ""))
		}
	}
	m.ran = nil
	return all
}

func (m *aMac) did(what string, want ...string) {
	m.c.t.Helper()
	if got := m.changes(); !slices.Equal(got, want) {
		m.c.t.Errorf("%s:\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// refused: there is an error, of which each of words is a part.
func refused(t *testing.T, what string, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: no error", what)
	}
	names(t, err, words...)
}

// ---- the account ----

var macAccountMade = []string{
	"dscl . -create /Users/_hops", "dscl . -create /Users/_hops IsHidden 1", "dscl . -create /Users/_hops RealName HOPS", "dscl . -create /Users/_hops Password *",
	"dscl . -create /Users/_hops UserShell /usr/bin/false", "dscl . -create /Users/_hops PrimaryGroupID 302", "dscl . -create /Users/_hops UniqueID 302",
	"dscl . -create /Users/_hops NFSHomeDirectory /var/empty",
}

func TestMac_Account(t *testing.T) {
	m := newMac(t).mac
	made, warning, err := m.Account()
	if err != nil || warning != "" || made != (Made{Account: true, Group: true}) {
		t.Fatalf("%+v, %q, %v", made, warning, err)
	}
	m.did("made", append([]string{"dseditgroup -o create -i 302 _hops"}, macAccountMade...)...)
	if made, warning, err := m.Account(); made != (Made{}) || warning != "" || err != nil {
		t.Errorf("once more: %+v, %q, %v", made, warning, err)
	}
	m.did("once more")
	must(t, m.RemoveAccount(Made{Account: true, Group: true}))
	m.did("removed", "dscl . -delete /Users/_hops", "dseditgroup -o delete _hops")
	must(t, m.RemoveAccount(Made{Account: true, Group: true}))
	m.did("there is nothing to remove")
}

// The power went while it was made: what is there is used, and what isn't is made.
func TestMac_AccountHalfMade(t *testing.T) {
	for at := range macAccountMade {
		m := newMac(t).mac
		m.groups["_hops"] = map[string]string{"PrimaryGroupID": "302"}
		for _, line := range macAccountMade[:at] {
			m.dscl("-create", strings.Fields(line)[3:])
		}
		made, _, err := m.Account()
		if err != nil || made.Group || made.Account != (at == 0) || !m.whole() || m.users["_hops"]["UniqueID"] != "302" || m.users["_hops"]["IsHidden"] != "1" {
			t.Errorf("after %d: %+v, %v, %q", at, made, err, m.users["_hops"])
		}
	}
}

func TestMac_AccountRefused(t *testing.T) {
	const what = `couldn't make the account "_hops" that HOPS runs as: `
	for _, c := range []struct {
		name string
		do   func(m *aMac)
		says []string
	}{
		{"a group of somebody's", func(m *aMac) {
			m.groups["_hops"] = map[string]string{"PrimaryGroupID": "302", "GroupMembership": "sam"}
		},
			[]string{what, `it does have the group "_hops"`, "sudo dseditgroup -o delete _hops"}},
		{"a group with a number of its own", func(m *aMac) { m.groups["_hops"] = map[string]string{"PrimaryGroupID": "700"} }, []string{what, "sudo dseditgroup -o delete _hops"}},
		{"no number left", func(m *aMac) {
			for n := firstOwnNumber; n < firstMacPerson; n++ {
				m.groups["_"+strconv.Itoa(n)] = map[string]string{"PrimaryGroupID": strconv.Itoa(n)}
			}
		}, []string{what, "this Mac has no number left for it between 300 and 499"}},
		{"dscl can't look", func(m *aMac) { m.says["dscl . -read"] = said{"Operation failed with error: eServerNotRunning", 1} },
			[]string{`couldn't look for the account "_hops"`, "eServerNotRunning"}},
		{"dscl can't list", func(m *aMac) { m.says["dscl . -list"] = said{"", 0} }, []string{what, "the answer of dscl was"}},
		{"there is no dscl", func(m *aMac) { m.missing["dscl"] = true }, []string{`couldn't look for the account "_hops"`, `no program "dscl"`}},
	} {
		m := newMac(t).mac
		c.do(m)
		made, _, err := m.Account()
		refused(t, c.name, err, c.says...)
		if made != (Made{}) {
			t.Errorf("%s: it made %+v", c.name, made)
		}
		m.did(c.name)
	}
	// It is refused in the middle: what was made is told, so that it is taken away.
	m := newMac(t).mac
	m.says["dscl . -create /Users/_hops UniqueID"] = said{"attribute status: eDSPermissionError", 40}
	made, _, err := m.Account()
	refused(t, "in the middle", err, what, "eDSPermissionError")
	if made != (Made{Account: true, Group: true}) {
		t.Errorf("in the middle: it made %+v", made)
	}
	must(t, m.RemoveAccount(made))
	if m.users["_hops"] != nil || m.groups["_hops"] != nil {
		t.Error("in the middle: something is left")
	}
	// It says that it did it, and it isn't so.
	m = newMac(t).mac
	m.says["dscl . -create"] = said{"", 0}
	_, _, err = m.Account()
	refused(t, "it wasn't made", err, "was made, but this computer doesn't know it")
	// Without a number, everything would keep the owner that it has.
	m = newMac(t).mac
	m.withAccount()
	delete(m.users["_hops"], "UniqueID")
	for name, err := range map[string]error{"Own": m.Own(m.c.data("/srv/a", "3.1.0", samID)), "Start": m.Start(oursJob), "UnitHere": func() error { _, err := m.UnitHere(); return err }()} {
		refused(t, name, err, `the account "_hops" on this computer isn't complete`)
	}
	// A number that isn't one.
	m = newMac(t).mac
	m.withAccount()
	m.users["_hops"]["UniqueID"] = "many"
	_, _, err = m.Account()
	refused(t, "no number", err, `the answer of dscl was "many"`)
}

func TestMac_AccountOfAPerson(t *testing.T) {
	for _, change := range []func(is map[string]string){
		func(is map[string]string) { is["UniqueID"] = "504" }, func(is map[string]string) { is["UserShell"] = "/bin/zsh" },
	} {
		m := newMac(t).mac
		m.withAccount()
		change(m.users["_hops"])
		made, warning, err := m.Account()
		if err != nil || made != (Made{}) || !strings.Contains(warning, "looks like one that a person signs in with") {
			t.Errorf("%+v, %q, %v", made, warning, err)
		}
		refused(t, "it is removed", m.RemoveAccount(Made{Account: true}), "wasn't removed")
		m.did("a person's")
	}
}

func TestMac_Homes(t *testing.T) {
	m := newMac(t).mac
	m.users["kim"] = map[string]string{"UniqueID": "502", "NFSHomeDirectory": "/Users/kim west"}
	root := m.c.layout.Root
	homes, err := m.Homes()
	if want := []string{"/Users/kim west", root + "/Users/sam", root + "/private/var/root", root + "/var/root"}; err != nil || !slices.Equal(homes, slices.Sorted(slices.Values(want))) {
		t.Errorf("%q, %v", homes, err)
	}
	m.says["dscl . -list /Users NFSHomeDirectory"] = said{"sam\n", 0}
	_, err = m.Homes()
	refused(t, "no folder", err, "there is none in this computer's answer")
	m.says["dscl . -list /Users NFSHomeDirectory"] = said{"Data source (.) is not valid.", 68}
	_, err = m.Homes()
	refused(t, "it can't", err, "couldn't look for the home folders", "Data source (.) is not valid.")
}

// ---- launchd ----

// macJob is a Mac with sam's job, on and running.
func macJob(t *testing.T) (*aMac, hopsfind.Install) {
	t.Helper()
	m := newMac(t).mac
	return m, m.sams()
}

func TestMac_Stop(t *testing.T) {
	m, in := macJob(t)
	at := m.c.clock
	must(t, m.Stop(in))
	m.did("stopped", "launchctl bootout system/com.example.dash")
	if m.c.runs[samsJob] != nil || m.c.clock.Sub(at) < m.lasts+watchFor {
		t.Errorf("it still runs: %v; it looked after %v", m.c.runs[samsJob], m.c.clock.Sub(at))
	}
	must(t, m.Stop(in))
	m.did("it is stopped already")
	if byHand, err := m.StartOld(in); byHand || err != nil || m.c.runs[samsJob] == nil {
		t.Errorf("back: %v, %v", byHand, err)
	}
	m.did("back", "launchctl bootstrap system /Library/LaunchDaemons/com.example.dash.plist")
}

func TestMac_StopRefused(t *testing.T) {
	var still *StillRunning
	m, in := macJob(t)
	m.c.wontStop[samsJob] = true
	if err := m.Stop(in); !errors.As(err, &still) || still.Again || still.HOPS.PID != in.PID || still.On != Mac {
		t.Errorf("it doesn't stop: %v", err)
	}

	m, in = macJob(t)
	m.lasts = time.Hour
	if err := m.Stop(in); !errors.As(err, &still) || still.HOPS.PID != in.PID {
		t.Errorf("launchd has let go of it, but its program goes on: %v", err)
	}

	m, in = macJob(t)
	m.says["launchctl bootout"] = said{"Boot-out failed: 150: Operation not permitted while System Integrity Protection is engaged", 150}
	refused(t, "it can't be turned off", m.Stop(in), `couldn't stop the service "com.example.dash"`, "150: Operation not permitted")
	if m.c.runs[samsJob] == nil {
		t.Error("it was stopped")
	}

	// Something starts it again.
	m, in = macJob(t)
	m.c.tick = func() {
		if m.c.runs[samsJob] == nil && m.loaded[samsJob] == "" {
			m.load(in)
		}
	}
	if err := m.Stop(in); !errors.As(err, &still) || !still.Again || still.HOPS.Service != samsJob {
		t.Errorf("it comes back: %v", err)
	}

	// Another HOPS uses the same data: nothing is stopped.
	m, in = macJob(t)
	other := in
	other.Service, other.File, other.Kind, other.PID = "", "", hopsfind.ByHand, 4242
	m.c.runs["4242"] = &proc{other, "3.1.0", 8081}
	if err := m.Stop(in); !errors.As(err, &still) || !still.Other || still.HOPS.PID != 4242 {
		t.Errorf("another one: %v", err)
	}
	m.did("another one")
	m.c.breaches = nil
}

// When it can't be seen what runs, nothing is taken for "nothing runs".
func TestMac_CantLook(t *testing.T) {
	for name, lists := range map[string]func() ([]hopsfind.Proc, []string, error){
		"ps: Operation not permitted": func() ([]hopsfind.Proc, []string, error) { return nil, nil, errors.New("ps: Operation not permitted") },
		"the list came back empty":    func() ([]hopsfind.Proc, []string, error) { return nil, nil, nil },
	} {
		m, in := macJob(t)
		m.lists = lists
		refused(t, name, m.Stop(in), "couldn't look at the running programs", name)
		m.did(name)
	}
	// Something can't be told that could be told before it was stopped.
	m, in := macJob(t)
	m.told = func(command string) {
		if strings.HasPrefix(command, "launchctl bootout") {
			m.lists = func() ([]hopsfind.Proc, []string, error) {
				return []hopsfind.Proc{{PID: 1, Name: "launchd", Exe: "/sbin/launchd"}}, []string{"process 77: couldn't be told"}, nil
			}
		}
	}
	refused(t, "one more", m.Stop(in), "couldn't make sure that HOPS stays stopped", "process 77")
}

func TestMac_StopByHand(t *testing.T) {
	m := newMac(t).mac
	in := m.byHand()
	must(t, m.Stop(in))
	if len(m.c.runs) != 0 {
		t.Error("it still runs")
	}
	if byHand, err := m.StartOld(in); !byHand || err != nil {
		t.Errorf("only sam can start it: %v, %v", byHand, err)
	}

	var still *StillRunning
	m = newMac(t).mac
	in = m.byHand()
	m.c.wontStop["903"] = true
	if err := m.Stop(in); !errors.As(err, &still) || still.HOPS.PID != 903 || m.c.runs["903"] == nil {
		t.Errorf("it doesn't end: %v", err)
	}

	// It ended, and another program has its number: that gets no signal.
	m = newMac(t).mac
	in = m.byHand()
	other := *m.c.runs["903"]
	other.DataDir, other.Args = "/srv/another", []string{"--data", "/srv/another"}
	m.c.runs["903"] = &other
	refused(t, "another has its number", m.Stop(in), "process 903 isn't the HOPS that was found any more", "Run this command again")
	if len(m.ending) != 0 {
		t.Error("it got the signal")
	}
}

func TestMac_Start(t *testing.T) {
	const file = "/Library/LaunchDaemons/lan.hops.server.plist"
	installed := func() *aMac {
		m := newMac(t).mac
		m.ours("3.2.0")
		return m
	}
	m := installed()
	must(t, m.Start(oursJob))
	m.did("start", "launchctl bootstrap system "+file)
	must(t, m.Start(oursJob))
	m.did("it runs")

	m = installed()
	m.loaded[oursJob] = m.c.path(file)
	must(t, m.Start(oursJob))
	m.did("launchd has it, and it doesn't run", "launchctl kickstart system/lan.hops.server")

	m = installed()
	m.off[oursJob] = true
	must(t, m.Start(oursJob))
	m.did("it is off, and stays so", "launchctl enable system/lan.hops.server", "launchctl bootstrap system "+file, "launchctl disable system/lan.hops.server")

	m = installed()
	m.off[oursJob] = true
	m.says["launchctl disable"] = said{"Could not disable service: 1: Operation not permitted", 1}
	refused(t, "it runs, but can't be turned off again", m.Start(oursJob), "couldn't stop the service", "Operation not permitted")
	m.says["launchctl bootstrap"] = said{"Bootstrap failed: 5: Input/output error", 5}
	m.c.runs, m.loaded, m.off[oursJob] = map[string]*proc{}, map[string]string{}, true
	refused(t, "neither", m.Start(oursJob), "Input/output error", "Then this failed too", "Operation not permitted")

	// launchd refuses for a moment.
	m, tries := installed(), 0
	m.says["launchctl bootstrap"] = said{"Bootstrap failed: 5: Input/output error", 5}
	m.told = func(command string) {
		if strings.HasPrefix(command, "launchctl bootstrap") {
			if tries++; tries == 3 {
				delete(m.says, "launchctl bootstrap")
			}
		}
	}
	if err := m.Start(oursJob); err != nil || tries != 3 {
		t.Errorf("after %d tries: %v", tries, err)
	}
	m, tries = installed(), 0
	m.says["launchctl bootstrap"] = said{"Bootstrap failed: 5: Input/output error", 5}
	m.told = func(command string) {
		if strings.HasPrefix(command, "launchctl bootstrap") {
			tries++
		}
	}
	refused(t, "never", m.Start(oursJob), `couldn't start the service "lan.hops.server"`, `this computer's reason is "Bootstrap failed: 5: Input/output error"`)
	if tries != loadTries {
		t.Errorf("it tried %d times", tries)
	}
	refused(t, "no account", newMac(t).mac.Start(oursJob), `there is no account "_hops"`)
}

// launchd keeps what it read of a file: it has to let go of the job before that makes way.
func TestMac_MoveUnit(t *testing.T) {
	m := newMac(t).mac
	m.up(m.ours("3.2.0"))
	away := m.c.path("/Library/Application Support/HOPS/kept.plist")
	must(t, m.MoveUnit(m.c.layout.Unit(), away))
	if m.loaded[oursJob] != "" || m.c.runs[oursJob] != nil || !isThere(away) || isThere(m.c.layout.Unit()) {
		t.Errorf("launchd still has it: %q, or it didn't move", m.loaded[oursJob])
	}
}

func TestMac_SetBoot(t *testing.T) {
	m, _ := macJob(t)
	must(t, m.SetBoot(samsJob, false))
	must(t, m.SetBoot(samsJob, true))
	m.did("off and on", "launchctl disable system/com.example.dash", "launchctl enable system/com.example.dash")
	m.says["launchctl disable"] = said{"", 0}
	refused(t, "it isn't so", m.SetBoot(samsJob, false), "couldn't stop the service", "still says that it is turned on")
	m.says["launchctl disable"] = said{"Could not disable service: 1: Operation not permitted", 1}
	refused(t, "it can't", m.SetBoot(samsJob, false), "Operation not permitted")
}

// An answer that can't be read, or no answer, is never taken for "no".
func TestMac_Unexpected(t *testing.T) {
	ask := map[string]func(m *aMac) error{
		"launchctl print system/":  func(m *aMac) error { _, err := m.Running(samsJob); return err },
		"launchctl print-disabled": func(m *aMac) error { _, err := m.isOff(samsJob); return err },
		"lsof":                     func(m *aMac) error { _, err := m.PortHolder(8080); return err },
		"dscl . -read":             func(m *aMac) error { _, err := m.UnitHere(); return err },
		"dscl . -list":             func(m *aMac) error { _, err := m.Homes(); return err },
	}
	for tool, of := range ask {
		name, _, _ := strings.Cut(tool, " ")
		for _, c := range []struct {
			what string
			do   func(m *aMac)
			says string
		}{
			{"it isn't there", func(m *aMac) { m.missing[name] = true }, `no program "` + name + `"`},
			{"it fails", func(m *aMac) { m.says[tool] = said{"Something is wrong", 71} }, `this computer's reason is "Something is wrong"`},
			{"it fails and says nothing", func(m *aMac) { m.says[tool] = said{"", 71} }, "exit status 71"},
			{"it answers something else", func(m *aMac) { m.says[tool] = said{"xyzzy", 0} }, "xyzzy"},
		} {
			m, _ := macJob(t)
			c.do(m)
			err := of(m)
			if tool == "dscl . -list" && c.what == "it answers something else" {
				c.says = "there is none in this computer's answer"
			}
			if err == nil || !strings.Contains(err.Error(), "couldn't") && !strings.Contains(err.Error(), "there is no account") || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: %s: %v", tool, c.what, err)
			}
		}
	}
	m, _ := macJob(t)
	m.says["launchctl print system/"] = said{"system/x = {\n\tstate = running\n}\n", 0}
	_, err := m.Running(samsJob)
	refused(t, "running, but as what", err, "the answer of launchctl was")
}

// ---- the port ----

func TestMac_Port(t *testing.T) {
	m, in := macJob(t)
	yes := func(what string, want bool, got bool, err error) {
		t.Helper()
		if got != want || err != nil {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	who, err := m.PortHolder(8080)
	if who != `"hops" (process `+strconv.Itoa(in.PID)+")" || err != nil {
		t.Errorf("%q, %v", who, err)
	}
	if want := "lsof -w -nP -iTCP:8080 -sTCP:LISTEN -Fpc"; m.ran[len(m.ran)-1] != want {
		t.Errorf("%q, want %q", m.ran, want)
	}
	if who, err := m.PortHolder(8081); who != "" || err != nil {
		t.Errorf("free: %q, %v", who, err)
	}
	m.others[8081] = "nginx"
	if who, err := m.PortHolder(8081); who != `"nginx" (process 99)` || err != nil {
		t.Errorf("%q, %v", who, err)
	}
	got, err := m.Holds(in.PID, 8080)
	yes("its own", true, got, err)
	got, err = m.Holds(in.PID, 8081)
	yes("another's", false, got, err)
	got, err = m.Listens(samsJob, 8080)
	yes("the job's", true, got, err)
	got, err = m.Listens(samsJob, 8081)
	yes("not the job's", false, got, err)
	got, err = m.Listens(oursJob, 8080)
	yes("a job that isn't there", false, got, err)
}

func TestMac_OwnAddress(t *testing.T) {
	asked := ""
	got := macOwnAddress(func(network, address string) (net.Conn, error) {
		asked = network + " " + address
		return &fakeConn{addr: &net.UDPAddr{IP: net.IPv4(192, 168, 1, 20)}}, nil
	})
	if got != "192.168.1.20" || asked != "udp4 192.0.2.1:9" {
		t.Errorf("%q, by %s", got, asked)
	}
	if got := macOwnAddress(func(string, string) (net.Conn, error) { return nil, errors.New("network is unreachable") }); got != "" {
		t.Errorf("no network: %q", got)
	}
	if got := macOwnAddress(func(string, string) (net.Conn, error) { return &fakeConn{addr: &net.UDPAddr{IP: net.IPv4zero}}, nil }); got != "" {
		t.Errorf("no address: %q", got)
	}
}

type fakeConn struct {
	net.Conn
	addr net.Addr
}

func (a *fakeConn) LocalAddr() net.Addr { return a.addr }
func (a *fakeConn) Close() error        { return nil }

// ---- HOPS's log ----

func TestMac_Log(t *testing.T) {
	m := newMac(t).mac
	m.ours("3.2.0")
	file := m.c.layout.ServiceLog()
	must(t, os.Remove(file))
	must(t, os.Remove(filepath.Dir(file)))
	must(t, m.Start(oursJob))
	info, err := os.Stat(file)
	must(t, err)
	folder, err := os.Stat(filepath.Dir(file))
	must(t, err)
	if info.Mode().Perm() != 0o640 || folder.Mode().Perm() != 0o755 || m.c.ids[inodeOf(info)] != [2]int{macHopsID, macHopsID} || m.c.ids[inodeOf(folder)][0] != rootID {
		t.Errorf("%v, %v, of %v", info.Mode(), folder.Mode(), m.c.ids[inodeOf(info)])
	}
	if got := m.Log(oursJob, m.c.clock); !strings.Contains(got, "lan.hops.server\n  state = running\n  pid = ") || !strings.HasSuffix(got, "\n\nHOPS wrote this") {
		t.Errorf("%q", got)
	}

	// Only what it wrote since the start is told, and of much only the end.
	m = newMac(t).mac
	m.ours("3.2.0")
	file = m.c.layout.ServiceLog()
	must(t, m.Start(oursJob))
	if got := m.Log(oursJob, m.c.clock); strings.Contains(got, "before") || !strings.HasSuffix(got, "HOPS wrote this") {
		t.Errorf("%q", got)
	}
	var many strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&many, "line %d of many\n", i)
	}
	b, err := os.ReadFile(file)
	must(t, err)
	must(t, os.WriteFile(file, append(b, many.String()...), 0o640))
	if got := m.Log(oursJob, m.c.clock); !strings.Contains(got, "(only the end)\nline 4800 of many") || !strings.HasSuffix(got, "line 4999 of many") {
		t.Errorf("%.300q", got)
	}
	// HOPS has emptied it since, as it was long.
	must(t, os.WriteFile(file, []byte("emptied\n"), 0o640))
	m.logFrom = 5000
	if got := m.Log(oursJob, m.c.clock); !strings.HasSuffix(got, "\n\nemptied") {
		t.Errorf("%q", got)
	}
	must(t, os.Remove(file))
	if got := m.Log(oursJob, m.c.clock); !strings.Contains(got, "(couldn't read") {
		t.Errorf("it is gone: %q", got)
	}
	if got := m.Log(samsJob, m.c.clock); !strings.Contains(got, `(launchd hasn't got the service "com.example.dash" now)`) || !strings.Contains(got, "isn't known") {
		t.Errorf("another job: %q", got)
	}
}

func TestMac_LogIsNoFile(t *testing.T) {
	m := newMac(t).mac
	m.ours("3.2.0")
	file := m.c.layout.ServiceLog()
	must(t, os.Remove(file))
	link(t, m.c.path("/Users/sam/notes.txt"), file)
	refused(t, "a link", m.Start(oursJob), "HOPS can't write its log", "that isn't a file")
	if isThere(m.c.path("/Users/sam/notes.txt")) {
		t.Error("the file it points at was made")
	}
}

// What a run that is undone made of the log goes with the account.
func TestMac_LogGoesWithTheAccount(t *testing.T) {
	m := newMac(t).mac
	made, _, err := m.Account()
	must(t, err)
	must(t, m.WriteUnit("<!-- Written by HOPS -->"))
	if !isThere(m.c.layout.ServiceLog()) || !m.off[oursJob] {
		t.Error("the log isn't there, or the job isn't off")
	}
	must(t, m.RemoveAccount(made))
	if isThere(m.c.layout.ServiceLog()) {
		t.Error("the log of nobody is left")
	}
	m = newMac(t).mac
	m.ours("3.2.0")
	must(t, m.WriteUnit("<!-- Written by HOPS -->"))
	must(t, m.RemoveAccount(Made{}))
	if !isThere(m.c.layout.ServiceLog()) {
		t.Error("the log of before is gone")
	}
}

func TestMac_OwnsAndGivesBack(t *testing.T) {
	c := newMac(t)
	defer c.plug()()
	m := c.mac
	refused(t, "no account", m.Own(c.data("/srv/a", "3.1.0", samID)), `there is no account "_hops"`)
	m.withAccount()
	dir := c.path("/srv/a")
	before := m.state()
	was, err := m.Owners(dir, false)
	must(t, err)
	must(t, m.Own(dir))
	info, err := os.Stat(filepath.Join(dir, database))
	must(t, err)
	if c.ids[inodeOf(info)][0] != macHopsID {
		t.Error("it isn't HOPS's")
	}
	must(t, m.GiveBack(dir, was))
	if d := difference(m.state(), before, true); d != "" {
		t.Error(d)
	}
	if err := m.Label(filepath.Join(dir, database)); err != nil {
		t.Error(err)
	}
	if err := m.Label(filepath.Join(dir, "not there")); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
}
