package selfinstall

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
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
	// Interrupt has the unit's program stop and put everything back. errEnded: there is none any more.
	Interrupt() error
	// CanBegin: nothing about this computer's systemd is known to be in the way of Begin.
	CanBegin() error
}

var errEnded = errors.New("the work has ended")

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
	workUnit = hopsfind.InstallUnit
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
	workProblem  = "problem"         // why the worker couldn't begin
	workCopies   = "hops-safe-mode-" // begins the name of safemode's folder with a copy of somebody's settings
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
		Action                                        Action
		Kind, Service, StartedBy, Program, Data, Host string
		Settle, Question, Refusal                     string
		KeepUnit                                      bool
		NotCarried                                    []string
		PickingUp                                     *Record
	}{Action: p.Action, Host: p.Host, Settle: p.Settle, Question: p.Question, Refusal: p.Refusal, KeepUnit: p.KeepUnit, NotCarried: p.NotCarried}
	if p.Old != nil {
		what.Kind, what.Service, what.StartedBy = string(p.Old.Kind), p.Old.Service, p.Old.StartedBy
		what.Program, what.Data = p.Old.Program, p.Old.DataDir
	}
	if r := p.PickingUp; r != nil { // which run, of which versions, and how far that was
		what.PickingUp = &Record{Kind: r.Kind, FromVersion: r.FromVersion, ToVersion: r.ToVersion, Data: r.Data, Stage: r.Stage, At: r.At.UTC(),
			Step: r.Step, Undoing: r.Undoing, Newer: r.Newer}
	}
	b, _ := json.Marshal(what) // nothing in it can't be written
	return string(b)
}

// newFolder makes a folder of this run's own in dir, closed to all others. id is another one each time, so that nobody can have
// put one there before.
func newFolder(dir, id string) (string, error) {
	folder := filepath.Join(dir, workFolder+id)
	return folder, mkdir(folder)
}

// makeFolder makes the unit's folder: beside the program folder, or beside the data when somebody else could change something
// there. The program folder itself may belong to a person until the work has closed it.
func makeFolder(sys Sys, l Layout, id, program string, h handover) (string, error) {
	dir, err := workPlace(l)
	if err != nil {
		return "", err
	}
	folder, err := newFolder(dir, id)
	if err != nil {
		return "", err
	}
	if err := fillFolder(sys, folder, program, h); err != nil {
		return "", errors.Join(err, removeFolder(folder))
	}
	return folder, nil
}

// workPlace is the folder that the unit's folder is made in.
func workPlace(l Layout) (string, error) {
	var refused []string
	for _, dir := range workPlaces(l) {
		real, err := onlyRoots(dir)
		if err == nil {
			err = runsPrograms(real)
		}
		if err == nil {
			return real, nil
		}
		refused = append(refused, err.Error())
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

// removeFolder removes a run's folder, by the names that are put in it: anything else in it isn't this program's. It is no error
// that it isn't there.
func removeFolder(folder string) error {
	in, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return couldnt("read the folder", folder, err)
	}
	for _, e := range in {
		if strings.HasPrefix(e.Name(), workCopies) && e.IsDir() {
			if err := do.RemoveAll(filepath.Join(folder, e.Name())); err != nil {
				return couldnt("remove", filepath.Join(folder, e.Name()), err)
			}
		}
	}
	for _, name := range []string{workProgram, workHandover, workAnswers, workProblem, ""} {
		p := filepath.Join(folder, name)
		if err := do.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return couldnt("remove", p, err)
		}
	}
	return nil
}

// removeLeftovers removes the folders that a power cut left, when no unit is there that uses one. This command makes none in a place
// that others can change, so it removes none there.
func removeLeftovers(l Layout) error {
	var failed []error
	for _, dir := range append(workPlaces(l), l.Temporary()) {
		_, err := onlyRoots(dir)
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		in, readErr := os.ReadDir(dir)
		if err = cmp.Or(err, readErr); err != nil {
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
				return !slices.Contains([]string{workProgram, workHandover, workAnswers, workProblem}, e.Name()) && !strings.HasPrefix(e.Name(), workCopies)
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

// trouble is why the worker couldn't begin, for the window: there is no log then that says it.
type trouble struct {
	Log bool // the log couldn't be made
	Why string
}

func (t trouble) leave(folder string) error {
	b, err := json.Marshal(t)
	if err != nil {
		return couldnt("write", filepath.Join(folder, workProblem), err)
	}
	return writeNew(filepath.Join(folder, workProblem), b)
}

// troubleIn is what the worker left there, nil when there is nothing, which is as it should be.
func troubleIn(folder string) *trouble {
	file := filepath.Join(folder, workProblem)
	b, err := os.ReadFile(file) // #nosec G304 -- in the unit's own folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	t := &trouble{}
	if err == nil {
		err = json.Unmarshal(b, t)
	}
	if err != nil {
		return &trouble{Why: couldnt("read", file, err).Error()}
	}
	return t
}
