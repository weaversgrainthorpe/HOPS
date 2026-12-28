package selfinstall

import (
	"errors"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// UnitOptions is what differs from one computer to another in the service file of the installed HOPS.
type UnitOptions struct {
	Data      string // the data folder
	Host      string // --host, carried over from an old service; "" is none
	Group     string // the account's own group; "" is hops
	Container string // the kind of container this computer is ("lxc"), "" for none
	Native    bool   // systemd is built for the same processor as HOPS, so it can hold HOPS to that one's system calls
}

// writtenByHOPS begins the first line of each service file that a HOPS installer wrote, install.sh's too. On a Mac the first line
// has to be another, and a comment looks different: there it is the second.
const (
	writtenByHOPS      = "# Written by HOPS"
	writtenByHOPSOnMac = "<!-- Written by HOPS"
)

// isInstallers: a service file with this text was written by a HOPS installer. Its first line may be below a comment that the
// admin put above it.
func isInstallers(text string) bool {
	return strings.HasPrefix(text, writtenByHOPS) || strings.Contains(text, "\n"+writtenByHOPS) || strings.Contains(text, "\n"+writtenByHOPSOnMac)
}

// unitTexts make the text of the service file of each system. A test can have its own.
var unitTexts = map[System]func(Layout, UnitOptions) (string, error){
	Linux:   func(_ Layout, o UnitOptions) (string, error) { return UnitText(o) },
	Mac:     macUnitText,
	Windows: winUnitText,
}

// unitTextFor is the service file of the installed HOPS, as the system of l has it.
func unitTextFor(l Layout, o UnitOptions) (string, error) { return unitTexts[l.On](l, o) }

// UnitText is the service file of the installed HOPS on Linux. Its options come from this computer and from an old service file,
// so one that could add to a line, or make another, is an error.
func UnitText(o UnitOptions) (string, error) {
	group := o.Group
	if group == "" {
		group = ourAccount
	}
	switch {
	case !filepath.IsAbs(o.Data) || strings.ContainsAny(o.Data, `"'\`) || !plain(o.Data) || strings.TrimSpace(o.Data) != o.Data:
		return "", &problem{"the data folder " + named(o.Data) + ` can't be written in a service file: it has to be a full path ` +
			`without quote marks, backslashes or hidden characters`, fs.ErrInvalid}
	case !systemName.MatchString(group):
		return "", &problem{"the group " + named(group) + " can't be written in a service file", fs.ErrInvalid}
	case o.Container != "" && !systemName.MatchString(o.Container):
		return "", &problem{"the kind of container " + named(o.Container) + " can't be written in a service file", fs.ErrInvalid}
	}
	data := strings.ReplaceAll(o.Data, "%", "%%")
	quoted := data
	if strings.ContainsAny(data, " ;") {
		quoted = `"` + data + `"`
	}
	start := Layout{}.Program() + " --data " + strings.ReplaceAll(quoted, "$", "$$")
	if o.Host != "" {
		host, err := listenHost(o.Host)
		if err != nil {
			return "", err
		}
		start += " --host " + strings.ReplaceAll(host, "%", "%%")
	}

	var b strings.Builder
	b.WriteString(writtenByHOPS + ` ("hops install", service file 3).
# Re-running the installer rewrites this file. Do not edit it: put local
# changes (e.g. a different --data folder) in a drop-in with
# ` + "`systemctl edit hops`" + `, which the installer never touches. HOPS's settings,
# its port and where it listens included, are set in HOPS itself
# (Settings › Global settings), never here.
[Unit]
Description=HOPS - Home Operations Portal System
Documentation=https://github.com/weaversgrainthorpe/HOPS
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=` + ourAccount + `
Group=` + group + `
WorkingDirectory=` + data + `
ExecStart=` + start + `
Restart=on-failure
RestartSec=5
UMask=0027

# Hardening
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=` + quoted + `
ProtectHome=true
PrivateTmp=true
RestrictSUIDSGID=true
RestrictRealtime=true
RestrictNamespaces=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
# Lets HOPS bind a port below 1024 if one is chosen in Settings.
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_BIND_SERVICE
`)
	if o.Container == "" {
		b.WriteString(`PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
`)
	} else {
		b.WriteString("# Running in a container (" + o.Container + `): device/kernel/clock/hostname
# protections are left out; unprivileged containers often refuse them.
`)
	}
	if o.Native {
		b.WriteString("SystemCallArchitectures=native\n")
	}
	b.WriteString(`
[Install]
WantedBy=multi-user.target
`)
	return b.String(), nil
}

// plain: every character of s can be seen.
func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) })
}

var (
	systemName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	hostName   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?)*$`)
	onlyDigits = regexp.MustCompile(`^[0-9.]+$`)
)

// listenHost is the host of an old --host as HOPS takes it now, without brackets: an address of this computer, or a name.
func listenHost(given string) (string, error) {
	host := withoutBrackets(given)
	if a, err := netip.ParseAddr(host); err == nil && (a.Zone() == "" || systemName.MatchString(a.Zone())) {
		return host, nil
	}
	if host == given && len(host) <= 253 && hostName.MatchString(host) && !onlyDigits.MatchString(host) {
		return host, nil
	}
	return "", &problem{"the old service has --host " + named(given) + ", which isn't an address or a name of a computer", fs.ErrInvalid}
}

func withoutBrackets(host string) string {
	if in, ok := strings.CutPrefix(host, "["); ok && strings.HasSuffix(in, "]") {
		return strings.TrimSuffix(in, "]")
	}
	return host
}

// While a service file is written or moved, these are beside it. systemd reads neither.
const (
	unitCopying = ".hops-copy.new"  // not whole yet
	unitMoved   = ".hops-moved.old" // whole at the other place
)

// writeUnitFile writes a service file beside itself and then gives it its name. One that HOPS didn't write isn't replaced.
func writeUnitFile(file, text string) error {
	if err := oursToReplace(file); err != nil {
		return err
	}
	half := file + unitCopying
	if err := do.RemoveAll(half); err != nil {
		return couldnt("remove the unfinished file", half, err)
	}
	err := writeNewFile(half, strings.NewReader(text))
	if err == nil {
		err = chmod(half, 0o644)
	}
	if err == nil {
		err = rename(half, file)
	}
	if err != nil {
		err = &problem{"couldn't write the service file " + named(file) + ": " + err.Error(), err}
		if left := do.RemoveAll(half); left != nil {
			err = also(err, couldnt("remove the unfinished file", half, left))
		}
		return err
	}
	return syncDir(filepath.Dir(file))
}

// oursToReplace refuses a service file that no HOPS installer wrote.
func oursToReplace(file string) error {
	info, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return couldnt("look at", file, err)
	}
	if info.Mode().IsRegular() {
		b, err := os.ReadFile(file) // #nosec G304 -- a service file, only read
		if err != nil {
			return couldnt("read", file, err)
		}
		if isInstallers(string(b)) {
			return nil
		}
	}
	return &problem{"the service file " + named(file) + " wasn't written by HOPS's installer, so it wasn't replaced", fs.ErrExist}
}

// writeNewFile writes a file that isn't there yet, onto the disk itself.
func writeNewFile(file string, from io.Reader) error {
	f, err := do.Create(file)
	if err != nil {
		return couldnt("make the file", file, err)
	}
	_, err = io.Copy(f, from)
	if err == nil {
		err = do.Sync(f)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return couldnt("write", file, err)
	}
	return nil
}

// moveUnitFiles moves a service file and its drop-ins (Sys.MoveUnit, without telling systemd). They are copied, whole
// and to the disk, before anything is taken away, so that one of the 2 places always has all of them; and at both the
// file is never there without its drop-ins, as systemd would then start something else.
func moveUnitFiles(from, to string) error {
	at, stuck, err := moveParts(from, to)
	if stuck {
		return wholeIn(err, unitWhole, at)
	}
	return err
}

// unitWhole is what wholeIn says of a service file.
const unitWhole = "the service file, with its changes,"

// moveParts is moveUnitFiles, and says where the service is whole after it. stuck: it couldn't put everything back.
func moveParts(from, to string) (at string, stuck bool, err error) {
	for _, place := range []string{from, to} { // from a move that was cut off
		for _, half := range []string{unitCopying, ".d" + unitCopying, unitMoved, ".d" + unitMoved} {
			if err := do.RemoveAll(place + half); err != nil {
				return from, false, couldnt("remove what is left of an unfinished move,", place+half, err)
			}
		}
	}
	if err := freeForUnit(from, to); err != nil {
		return from, false, err
	}
	if err := placeUnit(from, to); err != nil {
		return from, false, err
	}
	if err = takeUnitAway(from); err == nil {
		return to, false, nil
	}
	// What was taken away may be gone already, so it is put back from the other place.
	if back := placeUnit(to, from); back != nil {
		return to, true, also(err, back)
	}
	back := takeUnitAway(to)
	for _, part := range []string{"", ".d"} {
		if left := do.RemoveAll(from + part + unitMoved); left != nil && back == nil {
			back = couldnt("remove", from+part+unitMoved, left)
		}
	}
	if back != nil {
		return from, true, also(err, back)
	}
	return from, false, err
}

// freeForUnit refuses a place that has another service file or drop-ins than the ones to be moved there. The same ones
// are there after a power cut between the steps: then the drop-ins may be all that is left at from.
func freeForUnit(from, to string) error {
	var here, there, same [2]bool
	for i, part := range []string{"", ".d"} {
		var err error
		if here[i], err = exists(from + part); err != nil {
			return err
		}
		if there[i], err = exists(to + part); err != nil {
			return err
		}
		if here[i] && there[i] {
			if same[i], err = sameAsIs(from+part, to+part); err != nil {
				return err
			}
		}
	}
	const file, dropIns = 0, 1
	if !here[file] && !here[dropIns] {
		return &problem{"there is no service file " + named(from) + " to move", fs.ErrNotExist}
	}
	if there[dropIns] && !same[dropIns] {
		return &problem{"couldn't move the service's changes to " + named(to+".d") + ": there are other ones there", fs.ErrExist}
	}
	if there[file] && !same[file] && (here[file] || !same[dropIns]) {
		return &problem{"couldn't move the service file to " + named(to) + ": there is another one there", fs.ErrExist}
	}
	return nil
}

// placeUnit copies the 2 parts to a place, the drop-ins first. After an error, what it put there is gone again.
func placeUnit(from, to string) error {
	parts := []string{".d", ""}
	var todo, placed []string
	for _, part := range parts {
		here, err := exists(from + part)
		if err != nil {
			return err
		}
		there, err := exists(to + part)
		if err != nil {
			return err
		}
		if here && !there {
			todo = append(todo, part)
		}
	}
	err := func() error {
		for _, part := range todo {
			if err := copyAsIs(from+part, to+part+unitCopying); err != nil {
				return err
			}
		}
		for _, part := range todo {
			if err := rename(to+part+unitCopying, to+part); err != nil {
				return err
			}
			placed = append(placed, to+part)
		}
		return syncDir(filepath.Dir(to))
	}()
	if err == nil {
		return nil
	}
	for i := len(placed) - 1; i >= 0; i-- { // the file before its drop-ins
		if left := do.RemoveAll(placed[i]); left != nil {
			return also(err, couldnt("remove the copy", placed[i], left))
		}
	}
	for _, part := range todo {
		if left := do.RemoveAll(to + part + unitCopying); left != nil {
			return also(err, couldnt("remove the unfinished copy", to+part+unitCopying, left))
		}
	}
	return err
}

// takeUnitAway removes the 2 parts, the file first: each is renamed and only then removed, as a folder isn't removed in
// one step.
func takeUnitAway(place string) error {
	var moved []string
	for _, part := range []string{"", ".d"} {
		there, err := exists(place + part)
		if err == nil && there {
			err = rename(place+part, place+part+unitMoved)
			moved = append(moved, place+part+unitMoved)
		}
		if err != nil {
			return err
		}
	}
	if err := syncDir(filepath.Dir(place)); err != nil {
		return err
	}
	for _, m := range moved {
		if err := do.RemoveAll(m); err != nil {
			return couldnt("remove", m, err)
		}
	}
	return nil
}

// copyAsIs copies a file, a link or a folder: the same content, owner, permissions and times, and a link word for word.
func copyAsIs(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return couldnt("look at", from, err)
	}
	switch info.Mode().Type() {
	case fs.ModeSymlink:
		word, err := os.Readlink(from)
		if err == nil {
			err = os.Symlink(word, to)
		}
		if err == nil {
			err = do.Own(to, info)
		}
		if err != nil {
			return couldntCopy(from, to, err)
		}
		return nil
	case fs.ModeDir:
		if err := mkdir(to); err != nil {
			return err
		}
		inIt, err := os.ReadDir(from)
		if err != nil {
			return couldnt("read the folder", from, err)
		}
		for _, e := range inIt {
			if err := copyAsIs(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				return err
			}
		}
	case 0:
		f, err := os.OpenFile(from, os.O_RDONLY|dontWait, 0) // #nosec G304 -- a service file, only read
		if err != nil {
			return couldnt("read", from, err)
		}
		err = writeNewFile(to, f)
		_ = f.Close() // it was only read
		if err != nil {
			return err
		}
	default:
		return &problem{named(from) + " isn't a file, a folder or a link, so it can't be moved", fs.ErrInvalid}
	}
	if err := do.Own(to, info); err != nil {
		return couldnt("set the owner of", to, err)
	}
	if err := chmodAll(to, info.Mode()); err != nil {
		return err
	}
	if err := os.Chtimes(to, time.Time{}, info.ModTime()); err != nil {
		return couldnt("set the time of", to, err)
	}
	if info.IsDir() {
		return syncDir(to)
	}
	return nil
}

// sameAsIs: b is what copyAsIs makes of a.
func sameAsIs(a, b string) (bool, error) {
	x, err := os.Lstat(a)
	if err != nil {
		return false, couldnt("look at", a, err)
	}
	y, err := os.Lstat(b)
	if err != nil {
		return false, couldnt("look at", b, err)
	}
	if x.Mode().Type() != y.Mode().Type() {
		return false, nil
	}
	content := func(p string) (string, error) {
		var all []byte
		switch x.Mode().Type() {
		case fs.ModeSymlink:
			word, err := os.Readlink(p)
			if err != nil {
				return "", couldnt("read", p, err)
			}
			return word, nil
		case fs.ModeDir:
			inIt, err := os.ReadDir(p)
			if err != nil {
				return "", couldnt("read the folder", p, err)
			}
			for _, e := range inIt {
				all = append(append(all, e.Name()...), 0)
			}
			return string(all), nil
		case 0:
			all, err := os.ReadFile(p) // #nosec G304 -- a service file, only read
			if err != nil {
				return "", couldnt("read", p, err)
			}
			return string(all), nil
		}
		return "", nil
	}
	inA, err := content(a)
	if err != nil {
		return false, err
	}
	inB, err := content(b)
	if err != nil || inA != inB || !x.IsDir() {
		return err == nil && inA == inB, err
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(inA, "\x00"), "\x00") {
		if name == "" {
			continue // an empty folder
		}
		if same, err := sameAsIs(filepath.Join(a, name), filepath.Join(b, name)); err != nil || !same {
			return false, err
		}
	}
	return true, nil
}
