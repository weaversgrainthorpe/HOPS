package selfinstall

import (
	"io/fs"
	"os"
	"path/filepath"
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

// Begin: the unit is gone when its program ends, however that ends (--collect), and systemd-run waits until that has been
// started, or couldn't be (--service-type=exec). On the way down only the program itself is told, not the tool that it may be
// running (KillMode=mixed).
func (s *linuxSys) Begin(folder, id string) error {
	_, err := s.use(askLimit, "systemd-run", "--quiet", "--collect", "--no-ask-password", "--unit="+workUnit, "--description="+workTitle(id),
		"--service-type=exec", "--property=KillMode=mixed", "--", filepath.Join(folder, workProgram), WorkCommand, folder)
	if err != nil {
		return failed("start the work outside this window", err)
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
	if err != nil || was.PID == 0 {
		return err
	}
	p, err := s.process(was.PID)
	if err != nil {
		return couldntDo("stop the work", err)
	}
	defer func() { _ = p.Release() }()
	// Now that it is held on to: is that number still the unit's?
	if now, err := s.UnderWay(); err != nil || now.PID != was.PID {
		return err
	}
	if err := p.Signal(os.Interrupt); err != nil && err != os.ErrProcessDone {
		return couldntDo("stop the work", err)
	}
	return nil
}
