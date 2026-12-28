package selfinstall

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

var ofService = serviceSID("HOPSServer")

// The first is Windows's own installer, whose number is in every C:\Program Files.
func TestServiceSID(t *testing.T) {
	if got := serviceSID("TrustedInstaller"); got != trustedInstaller {
		t.Errorf("TrustedInstaller: %s", got)
	}
	if got := serviceSID("hopsserver"); got != ofService || !strings.HasPrefix(got, "S-1-5-80-") {
		t.Errorf("Windows doesn't look at capitals: %s and %s", got, ofService)
	}
}

// Who can open what HOPS closes: nobody but administrators, Windows itself and, of the data and the logs, the service. This is the mistake that
// would look like success.
func TestRights_ClosedToOrdinaryAccounts(t *testing.T) {
	for name, c := range map[string]struct {
		r       newRights
		service bool
	}{"data and logs": {sharedWith(ofService), true}, "kept": {adminRights(), false}} {
		for where, text := range map[string]string{"itself": c.r.top, "a folder in it": c.r.folder, "a file in it": c.r.file} {
			r, err := readRights(text)
			must(t, err)
			if others := r.letIn(^uint32(0), theSystem, theAdmins); c.service && !slices.Equal(others, []string{ofService}) || !c.service && len(others) > 0 {
				t.Errorf("%s, %s: also open to %q: %s", name, where, others, text)
			}
			if r.protected != (where == "itself") || r.owner != theAdmins {
				t.Errorf("%s, %s: %+v", name, where, r)
			}
			for _, l := range r.lets {
				if gives := l.may & 0xc0000; l.who == ofService && (gives != 0 || l.may&0x10006 != 0x10006) {
					t.Errorf("%s, %s: the service may do %#x", name, where, l.may)
				}
				if l.inherited == (where == "itself") {
					t.Errorf("%s, %s: %s has it from the folder above: %v", name, where, l.who, l.inherited)
				}
			}
		}
	}
	for _, text := range []string{programRights().top, programRights().folder, programRights().file} {
		r, err := readRights(text)
		must(t, err)
		if others := r.letIn(changes, theSystem, theAdmins); len(others) > 0 {
			t.Errorf("the program can be changed by %q", others)
		}
		if others := r.letIn(0x20, theSystem, theAdmins); !slices.Equal(others, []string{theUsers}) {
			t.Errorf("the program can be run by %q", others)
		}
	}
	const want = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	if got := adminRights().top; got != want {
		t.Errorf("%s", got)
	}
}

// Texts as Windows gives them. One that lets others in is seen, and one that can't be read is never taken for a closed one.
func TestReadRights(t *testing.T) {
	const programData = "O:SYG:SYD:PAI(A;OICIIO;GA;;;CO)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;CI;DCLCRPCR;;;BU)(A;OICI;0x1200a9;;;BU)"
	const programFiles = "O:" + trustedInstaller + "G:" + trustedInstaller + "D:PAI(A;;FA;;;" + trustedInstaller + ")(A;CIIO;GA;;;" + trustedInstaller + ")(A;;0x1301bf;;;SY)(A;OICIIO;GA;;;SY)" +
		"(A;;0x1301bf;;;BA)(A;OICIIO;GA;;;BA)(A;;0x1200a9;;;BU)(A;OICIIO;GXGR;;;BU)(A;OICIIO;GA;;;CO)(A;;0x1200a9;;;AC)(A;OICIIO;GXGR;;;AC)"
	const sam = "S-1-5-21-1-2-3-1001"
	for name, c := range map[string]struct {
		text         string
		reads, edits []string
	}{
		"C:\\ProgramData":              {programData, []string{theMaker, theUsers}, []string{theMaker, theUsers}},
		"C:\\Program Files":            {programFiles, []string{trustedInstaller, theUsers, theMaker, "AC"}, []string{trustedInstaller, theMaker}},
		"sam's own":                    {"O:" + sam + "G:BAD:P(A;;FA;;;SY)", []string{sam}, []string{sam}},
		"no list":                      {"O:BAG:BAD:NO_ACCESS_CONTROL", []string{"everybody"}, []string{"everybody"}},
		"nobody at all":                {"O:BAD:P", nil, nil},
		"one that is kept out":         {"O:BAD:(D;;FA;;;WD)(A;;FA;;;BA)", nil, nil},
		"with what is written of them": {"O:BAD:(A;;FR;;;WD)S:(AU;SA;FA;;;WD)", []string{"WD"}, nil},
	} {
		r, err := readRights(c.text)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := r.letIn(^uint32(0), theSystem, theAdmins); !slices.Equal(got, c.reads) {
			t.Errorf("%s can be opened by %q", name, got)
		}
		if got := r.letIn(changes, theSystem, theAdmins); !slices.Equal(got, c.edits) {
			t.Errorf("%s can be changed by %q", name, got)
		}
	}
	for _, text := range []string{"", "D:P(A;;FA;;;SY)", "O:BA", "O:BAD:P(A;;FA;;;SY", "O:BAD:P(A;;ZZ;;;WD)", "O:BAD:P(XA;;FA;;;WD;(a==1))", "O:BAD:P(OA;;FA;;;WD)"} {
		if r, err := readRights(text); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("%q: %+v, %v", text, r, err)
		}
	}
}

func TestAsItIs(t *testing.T) {
	for text, want := range map[string]string{
		"O:BAG:SYD:AI(A;ID;FA;;;SY)":     "O:BAG:SYD:ARAI(A;ID;FA;;;SY)",
		"O:BAG:SYD:PAI(A;OICI;FA;;;SY)":  "O:BAG:SYD:PARAI(A;OICI;FA;;;SY)",
		"O:BAD:P(A;OICI;FA;;;SY)":        "O:BAD:P(A;OICI;FA;;;SY)",
		"O:BAD:ARAI(A;OICIID;FA;;;SY)":   "O:BAD:ARAI(A;OICIID;FA;;;SY)",
		"O:BAD:NO_ACCESS_CONTROL":        "O:BAD:NO_ACCESS_CONTROL",
		"O:BAG:BAD:(A;OICI;FA;;;AIDAIR)": "O:BAG:BAD:(A;OICI;FA;;;AIDAIR)",
	} {
		if got := asItIs(text); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
}

func TestWinUnitText(t *testing.T) {
	l := Layout{On: Windows}
	for _, c := range []struct {
		o    UnitOptions
		line string
	}{
		{UnitOptions{Data: `C:\ProgramData\HOPS`}, `"C:\Program Files\HOPS\hops.exe" --data C:\ProgramData\HOPS`},
		{UnitOptions{Data: `D:\my data\`, Host: "[2001:db8::7]"}, `"C:\Program Files\HOPS\hops.exe" --data "D:\my data\\" --host 2001:db8::7`},
	} {
		text, err := winUnitText(l, c.o)
		must(t, err)
		u, err := readWinUnit(strings.ReplaceAll(text, "\n", "\r\n"))
		must(t, err)
		if want := (winUnit{"HOPSServer", "HOPS server", `NT SERVICE\HOPSServer`, c.line}); u != want {
			t.Errorf("got\n%+v\nwant\n%+v", u, want)
		}
		if !isInstallers(text) || !strings.HasPrefix(text, writtenByHOPS) || u.text() != text {
			t.Errorf("it isn't the same when it is written again:\n%s", text)
		}
		if !startsProgram(u.Line, l.Program()) || !startsProgram(`"c:\program files\hops\HOPS.EXE"`, l.Program()) || startsProgram(`"C:\Program Files\HOPS\hops.exe.old" x`, l.Program()) {
			t.Errorf("whose service it is isn't seen: %s", u.Line)
		}
	}
	for _, bad := range []UnitOptions{{}, {Data: `data`}, {Data: `C:\a"b`}, {Data: "C:\\a\nName=x"}, {Data: "/var/lib/hops"}, {Data: `C:\hops\data`, Host: "a b"}} {
		if text, err := winUnitText(l, bad); err == nil {
			t.Errorf("%+v:\n%s", bad, text)
		}
	}
	for _, bad := range []string{"", "# Written by HOPS\nName=HOPSServer\n", "Name=a\nDisplayName=b\nAccount=c\nStartLine=d\n"} {
		if u, err := readWinUnit(bad); err == nil {
			t.Errorf("%q: %+v", bad, u)
		}
	}
}

func TestWinLine(t *testing.T) {
	for want, words := range map[string][]string{
		`a b`:                           {"a", "b"},
		`"C:\my data" ""`:               {`C:\my data`, ""},
		`"C:\my data\\"`:                {`C:\my data\`},
		`C:\data\`:                      {`C:\data\`},
		`"say \"hi\"" "a\\\"b"`:         {`say "hi"`, `a\"b`},
		`"C:\Program Files\x" --data=1`: {`C:\Program Files\x`, "--data=1"},
	} {
		if got := winLine(words...); got != want {
			t.Errorf("%q: %s, want %s", words, got, want)
		}
	}
}

func TestFirewallWords(t *testing.T) {
	l := Layout{On: Windows}
	for want, words := range map[string][]string{
		`advfirewall firewall add rule "name=HOPS server" dir=in action=allow "program=C:\Program Files\HOPS\hops.exe" profile=private enable=yes`: letIntoFirewall(l),
		`advfirewall firewall delete rule "name=HOPS server" "program=C:\Program Files\HOPS\hops.exe"`:                                             unruled(l),
		`advfirewall firewall show rule "name=HOPS server"`:                                                                                        isRuled(l),
	} {
		if got := winLine(words...); got != want {
			t.Errorf("%s", got)
		}
	}
}

func TestListenersIn(t *testing.T) {
	table := func(row int, all ...[3]int) []byte { // the port, its place in the row, the program
		b := binary.LittleEndian.AppendUint32(nil, uint32(len(all)))
		for _, one := range all {
			r := make([]byte, row)
			binary.BigEndian.PutUint16(r[one[1]:], uint16(one[0]))
			r[one[1]+2] = 0xff // Windows says nothing about the rest of that number
			binary.LittleEndian.PutUint32(r[row-4:], uint32(one[2]))
			b = append(b, r...)
		}
		return b
	}
	got, err := listenersIn(append(table(24, [3]int{8080, 8, 4242}, [3]int{443, 8, 4}), make([]byte, 100)...), false)
	if want := []listener{{8080, 4242}, {443, 4}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("IPv4: %v, %v", got, err)
	}
	got, err = listenersIn(table(56, [3]int{8080, 20, 4242}), true)
	if want := []listener{{8080, 4242}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("IPv6: %v, %v", got, err)
	}
	if got, err = listenersIn(table(24), false); err != nil || len(got) > 0 {
		t.Errorf("none: %v, %v", got, err)
	}
	for _, bad := range [][]byte{nil, {1, 0}, table(24, [3]int{1, 8, 1})[:20], {255, 255, 255, 255, 1}} {
		if got, err := listenersIn(bad, false); err == nil {
			t.Errorf("%v: %v", bad, got)
		}
	}
}

func TestHeldAMoment(t *testing.T) {
	for _, c := range []struct {
		err           error
		times, tries  int
		works         bool
		securityHint  bool
		waitedAtLeast time.Duration
	}{
		{winInUse, 3, 4, true, false, 3 * time.Second},
		{&fs.PathError{Op: "rename", Err: winDenied}, 100, holdTries, false, true, (holdTries - 1) * time.Second},
		{winNoFile, 100, 1, false, true, 0},
		{syscall.Errno(112), 100, 1, false, false, 0},
	} {
		tries, waited := 0, time.Duration(0)
		err := heldAMoment(func() error {
			if tries++; tries <= c.times {
				return c.err
			}
			return nil
		}, func(d time.Duration) { waited += d })
		if (err == nil) != c.works || tries != c.tries || waited != c.waitedAtLeast {
			t.Errorf("%v: %v after %d tries and %v", c.err, err, tries, waited)
		}
		got := renamedProgram(`C:\Program Files\HOPS\hops.exe`, err)
		if (got == nil) != c.works || got != nil && strings.Contains(got.Error(), "Bitdefender") != c.securityHint || err != nil && !errors.Is(got, err) {
			t.Errorf("%v: %v", c.err, got)
		}
		if other := renamedProgram(`C:\ProgramData\HOPS`, err); other != err {
			t.Errorf("a folder: %v", other)
		}
	}
}

// Everything that the installer makes is closed from its first moment, but the program folder.
func TestClosedWhenMade(t *testing.T) {
	l := Layout{On: Windows}
	for dir, closed := range map[string]bool{l.ProgramDir(): false, l.Kept(): false, Incoming(l.Kept()): false, l.Data(): true, Incoming(l.Data()) + ".new": true,
		Incoming(Previous(l.Data())): true, `C:\Program Files\HOPS data`: true, `D:\hops`: true} {
		if got := closedWhenMade(l, dir); got != closed {
			t.Errorf("%s: %v", dir, got)
		}
	}
}

func TestWindowsState(t *testing.T) {
	for want, s := range map[string]windowsState{
		"running": {State: svcRunning, Exit: 5}, "stopped": {State: svcStopped}, "in state 9": {State: 9},
		"stopped, and HOPS ended with the number 75": {State: svcStopped, Exit: 1066, Own: 75},
	} {
		if got := s.String(); got != want {
			t.Errorf("%s", got)
		}
	}
	if got := (windowsState{State: svcStopped, Exit: 1069}).String(); !strings.HasPrefix(got, "stopped, and Windows's reason is number 1069 (") {
		t.Errorf("%s", got)
	}
}

// Who can be asked goes by what the program was given, not by whether it has a window: Windows gives one without a window an invisible one.
func TestGiven(t *testing.T) {
	for name, c := range map[string]struct {
		in, out, err       givenHandle
		ask, copied, blind bool
	}{
		"a window":                            {windowHandle, windowHandle, windowHandle, true, false, false},
		"a window, output sent to a file":     {windowHandle, otherHandle, windowHandle, true, true, false},
		"a window, all output sent to a file": {windowHandle, otherHandle, otherHandle, true, true, false},
		"a window, input from a pipe":         {otherHandle, windowHandle, windowHandle, true, false, false},
		"plain ssh":                           {otherHandle, otherHandle, otherHandle, false, false, false},
		"nothing at all, as Task Scheduler":   {noHandle, noHandle, noHandle, false, false, true},
		"only errors go somewhere":            {noHandle, noHandle, otherHandle, false, false, true},
	} {
		ask, copied, blind := given(c.in, c.out, c.err)
		if ask != c.ask || copied != c.copied || blind != c.blind {
			t.Errorf("%s: ask %v, copied %v, blind %v", name, ask, copied, blind)
		}
	}
}

// What the window shows is in the file too. A file that can't be written is said once, in the window.
func TestAlsoIn(t *testing.T) {
	var window, file strings.Builder
	w := &alsoIn{window: &window, other: &file}
	for _, text := range []string{"Looking.\n", "Go ahead? [y/N] "} {
		if n, err := w.Write([]byte(text)); n != len(text) || err != nil {
			t.Errorf("%q: %d, %v", text, n, err)
		}
	}
	if window.String() != "Looking.\nGo ahead? [y/N] " || file.String() != window.String() {
		t.Errorf("the window has %q, and the file %q", window.String(), file.String())
	}
	window.Reset()
	w = &alsoIn{window: &window, other: fullDisk{}}
	for range 2 {
		if _, err := w.Write([]byte("Looking.\n")); err != nil {
			t.Error(err)
		}
	}
	if got := window.String(); got != "Looking.\nWhat this command says is only in this window: it couldn't be written where its output is sent (the disk is full).\nLooking.\n" {
		t.Errorf("got %q", got)
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
