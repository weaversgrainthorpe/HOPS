package selfinstall

import (
	"crypto/sha1" // #nosec G505 -- how Windows itself makes the number of a service's account, not for keeping anything secret
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// All of Windows's that is text or numbers: who may open a folder, what a service is made of, the firewall's rule. Nothing here asks
// Windows, so any computer can test it.

// The answers of Windows that mean something to an install.
const (
	winNoFile          = syscall.Errno(2)
	winDenied          = syscall.Errno(5)
	winInUse           = syscall.Errno(32) // another program has the file open
	winVirus           = syscall.Errno(225)
	winVirusGone       = syscall.Errno(226)
	winServiceDisabled = syscall.Errno(1058)
	winGoesAway        = syscall.Errno(1072) // a service that is deleted once nobody looks at it any more
	winNoSignIn        = syscall.Errno(1069) // the service's account
)

// ---- who sits there ----

// givenHandle is what one of the 3 standard handles that a program is started with leads to.
type givenHandle int

const (
	noHandle     givenHandle = iota
	windowHandle             // a window: somebody types or reads there
	otherHandle              // a file, or another program
)

// given is who can be asked, going by the handles for input, output and errors. Windows gives a program without a window an invisible one,
// which can be opened like any other, so that one can be opened says nothing. copied: what the window shows has to go to the output
// too, which was sent elsewhere. blind: nothing that is said can be seen anywhere.
func given(in, out, err givenHandle) (ask, copied, blind bool) {
	ask = in == windowHandle || out == windowHandle || err == windowHandle
	return ask, ask && out == otherHandle, !ask && out == noHandle
}

// alsoIn writes in the window, and where the output was sent.
type alsoIn struct{ window, other io.Writer }

func (a *alsoIn) Write(text []byte) (int, error) {
	n, err := a.window.Write(text)
	if a.other == nil {
		return n, err
	}
	if _, bad := a.other.Write(text); bad != nil {
		a.other = nil
		_, _ = fmt.Fprintf(a.window, "What this command says is only in this window: it couldn't be written where its output is sent (%s).\n", why(bad)) // err has it when that fails too
	}
	return n, err
}

// ---- who may open a folder ----

// The accounts that have to be able to open everything of HOPS's, by the names that Windows's texts of rights have for them.
const (
	theSystem = "SY"
	theAdmins = "BA"
	theUsers  = "BU" // every ordinary account
	// trustedInstaller is Windows's own installer, which owns C:\Program Files.
	trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	theMaker         = "CO" // whoever makes something in the folder
)

const (
	allRights    = "FA"
	changeRights = "0x1301bf" // what Windows calls Modify: all but giving rights to others
	runRights    = "0x1200a9" // reading, and running programs
)

// serviceSID is the number of a service's own account, NT SERVICE\name. Windows works it out from the name alone, so a folder can be
// given to the account before the service is there.
func serviceSID(name string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(strings.ToUpper(name))) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	sum := sha1.Sum(b) // #nosec G401 -- as above
	sid := "S-1-5-80"
	for i := range 5 {
		sid += "-" + strconv.FormatUint(uint64(binary.LittleEndian.Uint32(sum[4*i:])), 10)
	}
	return sid
}

// grant is what an account may do.
type grant struct{ who, may string }

// newRights are the rights of a folder, and of the folders and files in it, which have theirs from it.
type newRights struct{ top, folder, file string }

// onlyFor makes the rights of a folder that is the administrators', and that nobody can open but those in all. P cuts it off from the
// rights of the folder that it is in.
func onlyFor(all ...grant) newRights {
	text := func(control, flags string) string {
		s := "O:" + theAdmins + "D:" + control
		for _, g := range all {
			s += "(A;" + flags + ";" + g.may + ";;;" + g.who + ")"
		}
		return s
	}
	return newRights{top: text("P", "OICI"), folder: text("ARAI", "OICIID"), file: text("ARAI", "ID")}
}

// adminRights close a folder to all but administrators and Windows itself. sharedWith opens it to a service too, which can change
// everything in it but not who may open it. programRights are those of the program folder: everybody can read and run what is in it.
func adminRights() newRights {
	return onlyFor(grant{theSystem, allRights}, grant{theAdmins, allRights})
}
func sharedWith(sid string) newRights {
	return onlyFor(grant{theSystem, allRights}, grant{theAdmins, allRights}, grant{sid, changeRights})
}
func programRights() newRights {
	return onlyFor(grant{theSystem, allRights}, grant{theAdmins, allRights}, grant{theUsers, runRights})
}

// rights are what Windows's text about a file or folder says.
type rights struct {
	owner     string
	protected bool // it has none from the folder that it is in
	open      bool // there is no list, so everybody may do everything
	lets      []letsIn
}

// letsIn is an account that is let in. Lines that keep one out are left out of a rights: they never let anybody in.
type letsIn struct {
	who       string
	may       uint32
	inherited bool
}

// rightCodes are the letters for what may be done, in Windows's texts.
var rightCodes = map[string]uint32{
	"GA": 0x10000000, "GX": 0x20000000, "GW": 0x40000000, "GR": 0x80000000,
	"RC": 0x20000, "SD": 0x10000, "WD": 0x40000, "WO": 0x80000,
	"CC": 0x1, "DC": 0x2, "LC": 0x4, "SW": 0x8, "RP": 0x10, "WP": 0x20, "DT": 0x40, "LO": 0x80, "CR": 0x100,
	"FA": 0x1f01ff, "FR": 0x120089, "FW": 0x120116, "FX": 0x1200a0,
}

// changes are the rights with which something can be changed, or be made to be: writing, adding, deleting, and giving rights.
const changes = 0x2 | 0x4 | 0x10 | 0x40 | 0x100 | 0x10000 | 0x40000 | 0x80000 | 0x40000000 | 0x10000000

// readRights reads Windows's text about a file or folder. What it doesn't know is an error, never "nobody".
func readRights(text string) (rights, error) {
	bad := func(what string) (rights, error) {
		return rights{}, &problem{"couldn't tell who can open it, from Windows's answer " + named(text) + ": " + what, fs.ErrInvalid}
	}
	owner, list, ok := strings.Cut(text, "D:")
	if !ok || !strings.HasPrefix(owner, "O:") {
		return bad("it has no owner, or no list")
	}
	owner, _, _ = strings.Cut(owner[2:], "G:")
	list, _, _ = strings.Cut(list, "S:(")
	r := rights{owner: owner}
	if strings.HasPrefix(list, "NO_ACCESS_CONTROL") {
		r.open = true
		return r, nil
	}
	control, _, _ := strings.Cut(list, "(")
	r.protected = strings.Contains(control, "P")
	for list = list[len(control):]; list != ""; {
		end := strings.Index(list, ")")
		if end < 0 || list[0] != '(' {
			return bad("the list isn't whole")
		}
		f := strings.Split(list[1:end], ";")
		list = list[end+1:]
		if len(f) != 6 {
			return bad("a line of it is of another kind")
		}
		if f[0] == "D" {
			continue
		}
		if f[0] != "A" {
			return bad("a line of it is of another kind")
		}
		may, err := rightsIn(f[2])
		if err != nil {
			return bad(err.Error())
		}
		r.lets = append(r.lets, letsIn{who: f[5], may: may, inherited: strings.Contains(f[1], "ID")})
	}
	return r, nil
}

func rightsIn(code string) (uint32, error) {
	if n, err := strconv.ParseUint(code, 0, 32); err == nil {
		return uint32(n), nil // #nosec G115 -- 32 bits
	}
	may := uint32(0)
	for i := 0; i < len(code); i += 2 {
		one, ok := rightCodes[code[i:min(i+2, len(code))]]
		if !ok {
			return 0, errors.New("it has the unknown right " + named(code))
		}
		may |= one
	}
	return may, nil
}

// accountShown is an account in words. Windows has only its number in a text of rights, and name asks for its name.
func accountShown(who string, name func(number string) (string, error)) string {
	switch who {
	case theUsers, "AU", "WD", "IU":
		return "every account of this computer"
	case "everybody":
		return who
	}
	if is, err := name(who); err == nil && is != "" { // of an account that was deleted, only the number is left
		return "the account " + named(is)
	}
	return "an account whose name isn't known (its number is " + who + ")"
}

func accountsShown(all []string, name func(number string) (string, error)) []string {
	shown := make([]string, len(all))
	for i, who := range all {
		shown[i] = accountShown(who, name)
	}
	return shown
}

// letIn are the accounts, besides those in known, that may do any of what is in may. An owner always can: he may give himself any right.
func (r rights) letIn(may uint32, known ...string) []string {
	var others []string
	if !slices.Contains(known, r.owner) {
		others = append(others, r.owner)
	}
	if r.open {
		return append(others, "everybody")
	}
	for _, l := range r.lets {
		if l.may&may != 0 && !slices.Contains(known, l.who) && !slices.Contains(others, l.who) {
			others = append(others, l.who)
		}
	}
	return others
}

// notTrusted refuses a folder that belongs to another account than the administrators. The line that gives it away stands on its own on a screen.
type notTrusted struct{ path, owner string }

func (n *notTrusted) Error() string {
	return named(n.path) + " belongs to " + n.owner + ", and not to the administrators, so that account could always let itself in, whatever rights are set here"
}
func (n *notTrusted) Unwrap() error { return &inWords{n.Error(), fs.ErrPermission} }

// steps are what to do about it; again is the line of this command.
func (n *notTrusted) steps(p *page, again string) {
	p.gap()
	p.say("If you trust what is in that folder:")
	p.steps(step{prose("Give it to the administrators:"), ps("icacls %s /setowner '*S-1-5-32-544' /T /C /Q", psText(n.path))},
		step{prose("Run this command again:"), typed(again)})
}

// trusted is the plan, or the refusal of one that would use a data folder where it is, and mustn't: that is known before anything is done.
func (c *Command) trusted(p Plan) Plan {
	sys, ok := c.Sys.(interface{ trustedData(folder string) error }) // Windows's only
	if !ok || p.Action != UpgradeInPlace && p.Action != UseDataInPlace && p.Action != Repair {
		return p
	}
	folder := c.Layout.Data()
	if p.Old != nil && p.Old.DataDir != "" {
		folder = p.Old.DataDir
	}
	err := sys.trustedData(folder)
	if err == nil {
		return p
	}
	var on page
	on.say("The HOPS data in %s can't be used as it is, for the reason below. Nothing was changed.", folder)
	on.under("%s", reason(err))
	if not := (*notTrusted)(nil); errors.As(err, &not) {
		not.steps(&on, c.again().String())
	} else {
		on.tryAgain("Once that is put right, type this to try again:", c.again())
	}
	return refuse("", on.done())
}

// asItIs is Windows's text about a file or folder, to be set as it is: with the R, Windows keeps the mark that says that the rights came
// from the folder above.
func asItIs(text string) string {
	at := strings.Index(text, "D:")
	if at < 0 {
		return text
	}
	list := text[at+2:]
	control, _, _ := strings.Cut(list, "(")
	if !strings.Contains(control, "AI") || strings.Contains(control, "AR") {
		return text
	}
	return text[:at+2] + strings.Replace(control, "AI", "ARAI", 1) + list[len(control):]
}

// ---- the service ----

// winUnit is what HOPS's service is made of. All of it is in service.txt, so that it can be made again from that.
type winUnit struct{ Name, Shown, Account, Line string }

// aboutService is shown beside the service in Windows's list of services.
const aboutService = "Shows your dashboards. HOPS's own settings are in HOPS, on its Settings pages."

// Windows starts HOPS again so long after it failed, and forgets a failure after a day without another.
const (
	againAfter     = 5 * time.Second
	forgetFailures = 24 * time.Hour
)

// winUnitText is service.txt: what the service of the installed HOPS is, in the words of Windows's own list. Windows keeps no file of a
// service.
func winUnitText(l Layout, o UnitOptions) (string, error) {
	if o.Data == "" || !plain(o.Data) || strings.Contains(o.Data, `"`) || l.asWindowsWrites() && !wholeWinPath(o.Data) {
		return "", &problem{"the data folder " + named(o.Data) + " can't be written in a service", fs.ErrInvalid}
	}
	start := []string{l.Program(), "--data", o.Data}
	if o.Host != "" {
		host, err := listenHost(o.Host)
		if err != nil {
			return "", err
		}
		start = append(start, "--host", host)
	}
	return winUnit{l.Service(), l.ServiceShown(), l.Account(), winLine(start...)}.text(), nil
}

func (u winUnit) text() string {
	return writtenByHOPS + ` ("hops install", service file 3).
# This is what Windows has in its list of services for HOPS. It is written here so that an upgrade can put it back. Changing
# this file changes nothing. HOPS's settings, its port and where it listens included, are set in HOPS itself
# (Settings › Global settings), never here.
Name=` + u.Name + `
DisplayName=` + u.Shown + `
Account=` + u.Account + `
StartLine=` + u.Line + "\n"
}

// readWinUnit reads that back.
func readWinUnit(text string) (winUnit, error) {
	said := map[string]string{}
	for line := range strings.Lines(text) {
		if name, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "="); ok && !strings.HasPrefix(line, "#") {
			said[name] = value
		}
	}
	u := winUnit{said["Name"], said["DisplayName"], said["Account"], said["StartLine"]}
	if u.Name == "" || u.Shown == "" || u.Account == "" || u.Line == "" || !isInstallers(text) {
		return winUnit{}, &problem{"it doesn't say all that a service needs", fs.ErrInvalid}
	}
	return u, nil
}

// startsProgram: the line of a service starts this very program.
func startsProgram(line, program string) bool {
	line = strings.ToLower(line)
	quoted := strings.ToLower(winLine(program))
	return line == quoted || strings.HasPrefix(line, quoted+" ")
}

func wholeWinPath(path string) bool {
	return len(path) > 3 && path[1:3] == `:\` && !strings.ContainsAny(path[2:], `/:*?<>|`)
}

// winLine is a line that starts a program with these words, each quoted as Windows programs read it: a \ only counts before a quote
// mark, and there it is doubled.
func winLine(words ...string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		if w != "" && !strings.ContainsAny(w, " \t\"") {
			quoted[i] = w
			continue
		}
		b := []byte{'"'}
		slashes := 0
		for j := range len(w) {
			switch w[j] {
			case '\\':
				slashes++
			case '"':
				b = append(b, strings.Repeat(`\`, slashes+1)...)
				slashes = 0
			default:
				slashes = 0
			}
			b = append(b, w[j])
		}
		quoted[i] = string(append(b, strings.Repeat(`\`, slashes)...)) + `"`
	}
	return strings.Join(quoted, " ")
}

// ---- the firewall of Windows ----

// letIntoFirewall are the words for netsh that let other computers reach HOPS, on networks that Windows has as private only. The rule
// goes by the program, so it holds when the port is changed. unruled takes it away.
func letIntoFirewall(l Layout) []string {
	return []string{"advfirewall", "firewall", "add", "rule", "name=" + l.ServiceShown(), "dir=in", "action=allow", "program=" + l.Program(), "profile=private", "enable=yes"}
}
func unruled(l Layout) []string {
	return []string{"advfirewall", "firewall", "delete", "rule", "name=" + l.ServiceShown(), "program=" + l.Program()}
}

// isRuled are the words that ask whether there is a rule of this name. It is an error when there is none.
func isRuled(l Layout) []string {
	return []string{"advfirewall", "firewall", "show", "rule", "name=" + l.ServiceShown()}
}

// ---- ports ----

// listener is a program that listens on a port.
type listener struct{ Port, PID int }

// listenersIn reads Windows's table of listening programs: a count, and then a row of numbers for each. In a row for IPv4 the port is the
// 3rd number of 6, and in one for IPv6 the 6th of 14; the program's is the last. Of the port, only the first 2 bytes count, the
// highest first.
func listenersIn(table []byte, v6 bool) ([]listener, error) {
	row, port := 24, 8
	if v6 {
		row, port = 56, 20
	}
	if len(table) < 4 {
		return nil, errors.New("Windows's list of ports isn't whole")
	}
	count := uint64(binary.LittleEndian.Uint32(table))
	if table = table[4:]; count*uint64(row) > uint64(len(table)) { // #nosec G115 -- 24 or 56
		return nil, errors.New("Windows's list of ports isn't whole")
	}
	var all []listener
	for r := range slices.Chunk(table[:count*uint64(row)], row) { // #nosec G115 -- as above
		all = append(all, listener{int(binary.BigEndian.Uint16(r[port:])), int(binary.LittleEndian.Uint32(r[row-4:]))})
	}
	return all, nil
}

// ---- files that something holds for a moment ----

const (
	holdTries = 10
	holdWait  = time.Second
)

// heldAMoment tries a change to a file or folder again for some seconds when another program has it open: one that looks for viruses
// opens each new program, and a program that has just ended can still be held.
func heldAMoment(change func() error, wait func(time.Duration)) error {
	for try := 1; ; try++ {
		err := change()
		if try == holdTries || !errors.Is(err, winDenied) && !errors.Is(err, winInUse) {
			return err
		}
		wait(holdWait)
	}
}

// renamedProgram is the error of a program that couldn't get its name: what stops that is most often a program that looks for viruses.
func renamedProgram(to string, err error) error {
	if err == nil || !strings.HasSuffix(strings.ToLower(to), ".exe") || !maybeSecurity(err) {
		return err
	}
	return &inWords{whyVirus(err) + ". " + securityMay, err}
}

// whyVirus is why, with words for the 2 answers that Windows has for a file that is taken for a virus.
func whyVirus(err error) string {
	if errors.Is(err, winVirus) || errors.Is(err, winVirusGone) {
		return "Windows says that a security program takes it for something harmful"
	}
	return why(err)
}

// maybeSecurity: this answer of Windows's can come from a program that looks for viruses.
func maybeSecurity(err error) bool {
	return slices.ContainsFunc([]syscall.Errno{winNoFile, winDenied, winInUse, winVirus, winVirusGone}, func(one syscall.Errno) bool { return errors.Is(err, one) }) ||
		errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission)
}

const securityMay = "A security program, such as Windows Security or Bitdefender, may have locked or removed hops.exe. Open that program, look in its list of " +
	"what it has blocked (in Windows Security: Virus & threat protection, then Protection history), and allow hops.exe there"

// viewer is where Windows itself writes why a service didn't start, and where HOPS writes.
var viewer = "To see what Windows itself wrote about it: click Start, type eventvwr and press Enter. Then open Windows Logs on the left and click System, and look for the newest lines " +
	"with Service Control Manager under Source. What HOPS itself wrote, if it got that far, is in " + Layout{On: Windows}.ServiceLog()

// closedWhenMade: whether a folder made by the installer is closed to ordinary accounts. All are, but the program folder and what is in it.
func closedWhenMade(l Layout, dir string) bool {
	return dir != l.ProgramDir() && !strings.HasPrefix(dir, l.in(""))
}

// windowsState is what Windows says of a service.
type windowsState struct {
	Going   bool   // it was deleted, and goes once no window shows it any more
	State   uint32 // 1 to 7, as Windows has them
	PID     int
	Start   uint32 // 2: with the computer. 3: when it is asked to. 4: never
	Line    string
	Account string
	Shown   string
	Exit    uint32 // how it ended last
	Own     uint32 // the same, of HOPS's own
}

const (
	svcStopped, svcStarting, svcStopping, svcRunning = 1, 2, 3, 4
	bootStart, askedStart, neverStart                = 2, 3, 4
)

func (s windowsState) String() string {
	names := map[uint32]string{svcStopped: "stopped", svcStarting: "starting", svcStopping: "stopping", svcRunning: "running", 5: "starting again", 6: "pausing", 7: "paused"}
	text := names[s.State]
	if text == "" {
		text = fmt.Sprintf("in state %d", s.State)
	}
	const itsOwn = 1066 // Windows's number for "ask the service itself"
	switch {
	case s.State != svcStopped || s.Exit == 0:
	case s.Exit == itsOwn:
		text += fmt.Sprintf(", and HOPS ended with the number %d", s.Own)
	default:
		text += fmt.Sprintf(", and Windows's reason is number %d (%s)", s.Exit, hopsfind.Shown(syscall.Errno(s.Exit).Error()))
	}
	return text
}

// ---- a junction ----

// isJunction: a folder that leads to one elsewhere, which only Windows has. It is neither a link nor a folder there, and on another system nothing
// is irregular. Tests put something else here, and in readJunction.
var (
	isJunction   = func(info fs.FileInfo) bool { return info.Mode()&fs.ModeIrregular != 0 }
	readJunction = (*os.Root).Readlink
)

// Junction refuses one in a data folder: what it leads to isn't in there, so a copy wouldn't have it.
type Junction struct {
	Path, Target string // Target is "" when that couldn't be read, for the reason why
	Why          error
}

func (j *Junction) Error() string {
	if j.Target == "" {
		return named(j.Path) + " is a junction, which leads to another place. Where to couldn't be read: " + why(j.Why)
	}
	return named(j.Path) + " is a junction, which leads to " + named(j.Target) + ", and what is there isn't copied"
}

func (j *Junction) Unwrap() error { return errors.ErrUnsupported }

func (f *folder) junction(rel string) error {
	target, err := readJunction(f.root, rel)
	if err == nil && target == "" {
		err = &inWords{"Windows gave an empty answer", fs.ErrInvalid}
	}
	if err != nil {
		return &Junction{Path: f.path(rel), Why: err}
	}
	return &Junction{Path: f.path(rel), Target: target}
}

// aboutJunction is what to do about one that couldn't be read.
func (p *page) aboutJunction(j *Junction) {
	p.say("What it leads to isn't copied, so the new HOPS wouldn't have it. To see where it leads, type:")
	p.runLines(ps("Get-Item -LiteralPath %s -Force | Format-List FullName, LinkType, Target", psText(j.Path)))
	p.say("Then delete the junction. This deletes only the junction, not what it leads to:")
	p.runLines(winWords{}.remove(j.Path))
	p.say("If HOPS needs what is there, make a folder of the same name in its place, and copy it into that.")
}

// junctionInPlace is what to do about one in the standard data folder when no HOPS was found.
func (d *decider) junctionInPlace(p *page, j *Junction) {
	p.say("These steps put what it leads to in the data folder, and go on:")
	p.steps(step{prose("Put a copy in the place of the junction. If it says there is no such file, the disk that it is on isn't connected: connect that first."), d.sys().inPlaceOf(j.Path, j.Target)},
		step{prose("Run this command again:"), typed(d.again().String())})
	p.gap()
	p.say("If you don't need what the junction leads to any more, delete the junction instead. This deletes only the junction, not what it leads to. Then type the command again:")
	p.runLines(d.sys().remove(j.Path))
	p.run(d.again().String())
}
