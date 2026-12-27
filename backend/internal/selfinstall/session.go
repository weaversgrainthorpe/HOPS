package selfinstall

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The work is done outside the session of the terminal that `hops install` was typed in, so that neither a window that is closed
// nor a connection that is lost can stop it halfway: `hops install` (Front) finds out, shows and asks; then systemd starts this
// same program once more, as the unit hops-install (Worker), which looks again and does it. Between them there are:
//
//   - the log: the worker writes it, and every window that looks on shows it. It has the result, and whether that was shown;
//   - a folder of the unit's own, which only root can change, with a copy of this program, what was agreed (handover) and a pipe
//     for the answer to a question that the work may still have. The worker removes it as soon as it has all 3 open;
//   - a signal: Ctrl+C in a window makes the worker stop and put everything back.
//
// The unit's name is always the same, and systemd starts no second one beside it: that is the lock.

// Outside is what this computer does about the unit hops-install.
type Outside interface {
	// Begin has systemd run the program in a folder of makeFolder's, outside this session. It is an error when that didn't
	// start, or one is there already.
	Begin(folder, id string) error
	// UnderWay is the unit as it is now.
	UnderWay() (UnderWay, error)
	// Interrupt has the unit's program stop and put everything back. It is no error that there is none.
	Interrupt() error
}

// UnderWay is an install or upgrade that is going on.
type UnderWay struct {
	On  bool
	PID int    // its program, 0 when that isn't known
	ID  string // that of its log
}

// Computer is this computer, and the work that is done outside the terminal's session.
type Computer interface {
	Sys
	Outside
}

const (
	workUnit = "hops-install.service"
	workName = "hops-install" // as it is typed
	// WorkCommand is the word that the unit starts this program with, and InstallCommand the one that the admin types.
	WorkCommand    = "install-work"
	InstallCommand = "install"
)

// workTitle is the unit's description, which is how its run is told from another one.
func workTitle(id string) string { return "HOPS is being installed or upgraded (run " + id + ")" }

var titleID = regexp.MustCompile(`^HOPS is being installed or upgraded \(run ([0-9a-f]{16})\)$`)

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // it never fails: Go ends the program instead
	return hex.EncodeToString(b)
}

// The names in the unit's folder.
const (
	workFolder   = ".hops-install-"
	workProgram  = "hops"
	workHandover = "plan"
	workAnswers  = "answers"
	workProblem  = "problem" // why there is no log, which can't say it itself
)

var folderID = regexp.MustCompile(`^\.hops-install-([0-9a-f]{16})$`)

// handover is what the worker gets from the window.
type handover struct {
	Options  Options
	Terminal bool   // somebody is there to ask
	Agreed   string // what was shown, and answered with yes
}

// agreed is what a yes was for: when any of it is another by the time the work begins, nothing is done. How large the data is,
// say, may change.
func agreed(p Plan) string {
	what := struct {
		Action                                         Action
		Kind, Service, StartedBy, Program, Data, Host  string
		Settle, Question, Refusal, PickingUp, KeepUnit string
		NotCarried                                     []string
	}{Action: p.Action, Host: p.Host, Settle: p.Settle, Question: p.Question, Refusal: p.Refusal, NotCarried: p.NotCarried}
	if p.Old != nil {
		what.Kind, what.Service, what.StartedBy = string(p.Old.Kind), p.Old.Service, p.Old.StartedBy
		what.Program, what.Data = p.Old.Program, p.Old.DataDir
	}
	if p.KeepUnit {
		what.KeepUnit = "yes"
	}
	if p.Action == ContinueUnfinished {
		what.PickingUp = p.Screen // which run, of which versions, and how far that was
	}
	b, _ := json.Marshal(what) // nothing in it can't be written
	return string(b)
}

// makeFolder makes the unit's folder: beside the program folder, or beside the data when somebody else could change something
// there. The program folder itself may belong to a person until the work has closed it. It is another folder each time, so
// that nobody can have put one there before.
func makeFolder(sys Sys, l Layout, id, program string, h handover) (folder string, err error) {
	var refused []string
	for _, dir := range workPlaces(l) {
		real, err := onlyRoots(dir)
		if err == nil {
			err = runsPrograms(real)
		}
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		folder = filepath.Join(real, workFolder+id)
		if err := fillFolder(sys, folder, program, h); err != nil {
			return "", errors.Join(err, removeFolder(folder))
		}
		return folder, nil
	}
	return "", &noFolder{refused}
}

// noFolder: there is no place that root can safely start a program from.
type noFolder struct{ why []string }

func (n *noFolder) Error() string { return strings.Join(n.why, "; ") }

// workPlaces are the folders that the unit's folder may be in.
func workPlaces(l Layout) []string {
	return []string{filepath.Dir(l.ProgramDir()), filepath.Dir(l.Data())}
}

// onlyRoots is the folder that dir really is, when nobody but root can change it, or put another in its place.
func onlyRoots(dir string) (string, error) {
	real, err := realFolder(dir)
	if err != nil {
		return "", err
	}
	for at := real; ; at = filepath.Dir(at) {
		info, err := os.Stat(at)
		if err != nil {
			return "", couldnt("look at", at, err)
		}
		// In a folder like /tmp anybody can make something, but not change what is another's.
		others := info.Mode().Perm()&0o022 != 0 && info.Mode()&fs.ModeSticky == 0
		if others || !isRoots(info) {
			return "", &problem{named(at) + " can be changed by other accounts than root", fs.ErrPermission}
		}
		if filepath.Dir(at) == at {
			return real, nil
		}
	}
}

// noPrograms: a disk is mounted so that no program on it can be started.
type noPrograms struct{ dir string }

func (n *noPrograms) Error() string {
	return "programs can't be started from the disk that " + named(n.dir) + " is on, as it is mounted with the option noexec"
}

// runsPrograms refuses a folder on such a disk. dir may not be there yet.
func runsPrograms(dir string) error {
	for {
		no, err := cantRun(dir)
		switch up := filepath.Dir(dir); {
		case errors.Is(err, fs.ErrNotExist) && up != dir:
			dir = up
			continue
		case err != nil:
			return couldnt("find out whether programs can be started from", dir, err)
		case no:
			return &noPrograms{dir}
		}
		return nil
	}
}

func fillFolder(sys Sys, folder, program string, h handover) error {
	if err := mkdir(folder); err != nil { // closed to all others
		return err
	}
	from, err := os.Open(program) // #nosec G304 -- this program itself
	if err != nil {
		return couldnt("read", program, err)
	}
	defer func() { _ = from.Close() }() // it was only read
	copied := filepath.Join(folder, workProgram)
	if err := writeNewFile(copied, from); err != nil {
		return err
	}
	if err := chmod(copied, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(h)
	if err != nil {
		return couldnt("write", filepath.Join(folder, workHandover), err)
	}
	if err := writeNew(filepath.Join(folder, workHandover), b); err != nil {
		return err
	}
	if err := makePipe(filepath.Join(folder, workAnswers)); err != nil {
		return couldnt("make", filepath.Join(folder, workAnswers), err)
	}
	return sys.Label(folder)
}

func readHandover(folder string) (h handover, err error) {
	file := filepath.Join(folder, workHandover)
	b, err := os.ReadFile(file) // #nosec G304 -- in the unit's own folder
	if err == nil {
		err = json.Unmarshal(b, &h)
	}
	if err != nil {
		return h, couldnt("read", file, err)
	}
	return h, nil
}

// removeFolder removes the unit's folder, by the names that are put in it: anything else in it isn't this program's. It is no
// error that it isn't there.
func removeFolder(folder string) error {
	for _, name := range []string{workProgram, workHandover, workAnswers, workProblem, ""} {
		p := filepath.Join(folder, name)
		if err := do.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return couldnt("remove", p, err)
		}
	}
	return nil
}

// removeLeftovers removes the folders that a power cut left, when no unit is there that uses one.
func removeLeftovers(l Layout) error {
	var failed []error
	for _, dir := range workPlaces(l) {
		in, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, couldnt("read the folder", dir, err))
		}
		for _, e := range in {
			folder := filepath.Join(dir, e.Name())
			if !folderID.MatchString(e.Name()) || !e.IsDir() {
				continue
			}
			if info, err := e.Info(); err != nil || !isRoots(info) {
				continue // it isn't one of these
			}
			inside, err := os.ReadDir(folder)
			if err != nil {
				failed = append(failed, couldnt("read the folder", folder, err))
				continue
			}
			if slices.ContainsFunc(inside, func(e fs.DirEntry) bool {
				return !slices.Contains([]string{workProgram, workHandover, workAnswers, workProblem}, e.Name())
			}) {
				continue
			}
			if err := removeFolder(folder); err != nil {
				failed = append(failed, err)
			}
		}
	}
	return errors.Join(failed...)
}

// sayWhyNoLog and whyNoLog are for the only thing that the log can't say.
func sayWhyNoLog(folder string, why error) error {
	return writeNew(filepath.Join(folder, workProblem), []byte(why.Error()))
}

func whyNoLog(folder string) error {
	f, err := os.Open(filepath.Join(folder, workProblem)) // #nosec G304 -- in the unit's own folder
	if errors.Is(err, fs.ErrNotExist) {                   // which is as it should be
		return nil
	}
	if err != nil {
		return couldnt("read", filepath.Join(folder, workProblem), err)
	}
	defer func() { _ = f.Close() }() // it was only read
	b, err := io.ReadAll(io.LimitReader(f, 4<<10))
	if err != nil {
		return couldnt("read", f.Name(), err)
	}
	return errors.New(string(b))
}
