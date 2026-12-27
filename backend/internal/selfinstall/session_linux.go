package selfinstall

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"golang.org/x/sys/unix"
)

// cantRun: the disk that a folder is on is mounted so that no program can be started from it.
var cantRun = func(dir string) (bool, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return false, err
	}
	return st.Flags&unix.ST_NOEXEC != 0, nil
}

const beginning = "start the work outside this window"

// The first versions of systemd that know --collect, and --service-type=exec.
const (
	knowsCollect = 236
	knowsExec    = 240
)

var systemdSays = regexp.MustCompile(`^systemd (\d+)`)

// version is systemd's, 0 when what it says isn't understood.
func (s *linuxSys) version() (int, error) {
	out, err := s.use(askLimit, "systemd-run", "--version")
	if err != nil {
		return 0, failed(beginning, err)
	}
	n := 0
	if said := systemdSays.FindStringSubmatch(out); said != nil {
		n, _ = strconv.Atoi(said[1]) // digits; one that is too long isn't understood either
	}
	return n, nil
}

func (s *linuxSys) CanBegin() error {
	v, err := s.version()
	if err == nil && v != 0 && v < knowsCollect {
		return &problem{fmt.Sprintf("this computer has systemd %d, and this command needs systemd %d or newer", v, knowsCollect), errors.ErrUnsupported}
	}
	return err
}

// Begin: the unit is gone when its program ends, however that ends (--collect). systemd-run waits until that has been started, or
// couldn't be (--service-type=exec); with a systemd that is too old for that, or isn't known, it is only seen by the unit being
// gone. On the way down only the program itself is told, not the tool that it may be running (KillMode=mixed).
func (s *linuxSys) Begin(folder, id string) error {
	v, err := s.version()
	if err != nil {
		return err
	}
	args := []string{"--quiet", "--collect", "--no-ask-password", "--unit=" + workUnit, "--description=" + workTitle(id)}
	if v >= knowsExec {
		args = append(args, "--service-type=exec")
	}
	args = append(args, "--property=KillMode=mixed", "--", filepath.Join(folder, workProgram), WorkCommand, folder)
	if _, err := s.use(askLimit, "systemd-run", args...); err != nil {
		return failed(beginning, err)
	}
	return nil
}

func (s *linuxSys) UnderWay() (UnderWay, error) {
	const what = "find out whether this command is already running"
	said, err := s.property(what, workUnit, "ActiveState", "MainPID", "Description")
	if err != nil {
		return UnderWay{}, err
	}
	pid, err := strconv.Atoi(said["MainPID"])
	if err != nil {
		return UnderWay{}, &problem{"couldn't " + what + ": systemd's answer was " + named("MainPID="+said["MainPID"]), err}
	}
	switch state := said["ActiveState"]; state {
	case "inactive", "failed":
		return UnderWay{}, nil
	case "active", "reloading", "refreshing", "activating", "deactivating", "maintenance":
	default:
		return UnderWay{}, &problem{"couldn't " + what + ": systemd's answer was " + named("ActiveState="+state), fs.ErrInvalid}
	}
	u := UnderWay{On: true, PID: pid}
	if id := titleID.FindStringSubmatch(said["Description"]); id != nil {
		u.ID = id[1]
	}
	return u, nil
}

func (s *linuxSys) Interrupt() error {
	was, err := s.UnderWay()
	switch {
	case err != nil:
		return err
	case !was.On:
		return errEnded
	case was.PID == 0:
		return &problem{"couldn't stop the work: systemd is only just starting or ending it", os.ErrProcessDone}
	}
	p, err := s.process(was.PID)
	if err != nil {
		return couldntDo("stop the work", err)
	}
	defer func() { _ = p.Release() }()
	// Now that it is held on to: is that number still the unit's?
	if now, err := s.UnderWay(); err != nil {
		return err
	} else if now.PID != was.PID {
		return errEnded
	}
	if err := p.Signal(os.Interrupt); errors.Is(err, os.ErrProcessDone) {
		return errEnded
	} else if err != nil {
		return couldntDo("stop the work", err)
	}
	return nil
}
