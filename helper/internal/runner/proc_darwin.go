//go:build darwin

package runner

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// darwinProcs reads the process table with sysctl (kern.proc) and getsid.
type darwinProcs struct{}

// SystemProcs is this computer's process table on macOS, where the helper
// records its runs; nil elsewhere.
func SystemProcs() ProcTable { return darwinProcs{} }

// LeadSession makes the helper a session leader, so its scripts keep its
// session id after it is gone. A launchd job already is one (setsid then
// says EPERM, which is fine).
func LeadSession() { unix.Setsid() }

// info is the kernel's entry for a process. The entry (start, user,
// group) is there for an exited, unreaped process too; its session isn't
// (getsid says ESRCH), and Sid is then -1.
func info(kp *unix.KinfoProc) (ProcInfo, error) {
	pid := int(kp.Proc.P_pid)
	sid, err := unix.Getsid(pid)
	if errors.Is(err, unix.ESRCH) {
		sid, err = -1, nil
	}
	if err != nil {
		return ProcInfo{}, err
	}
	return ProcInfo{
		Pid: pid, Pgid: int(kp.Eproc.Pgid), Sid: sid, UID: kp.Eproc.Ucred.Uid,
		Start: ProcTime{Sec: int64(kp.Proc.P_starttime.Sec), Usec: int64(kp.Proc.P_starttime.Usec)},
	}, nil
}

func (darwinProcs) Proc(pid int) (ProcInfo, bool, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return ProcInfo{}, false, err
	}
	if len(kps) == 0 || int(kps[0].Proc.P_pid) != pid {
		return ProcInfo{}, false, nil
	}
	p, err := info(&kps[0])
	return p, err == nil, err
}

func (darwinProcs) Session() (int, error) { return unix.Getsid(0) }

func (darwinProcs) Group(pgid int) ([]ProcInfo, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	if err != nil {
		return nil, err
	}
	var out []ProcInfo
	for i := range kps {
		p, err := info(&kps[i])
		if err != nil {
			return nil, err
		}
		if p.Sid == -1 {
			continue // exited: nothing to stop
		}
		out = append(out, p)
	}
	return out, nil
}

func (darwinProcs) Boot() (ProcTime, error) {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return ProcTime{}, err
	}
	return ProcTime{Sec: int64(tv.Sec), Usec: int64(tv.Usec)}, nil
}

func (darwinProcs) Signal(pid int, sig syscall.Signal) error {
	if pid <= 1 {
		return errors.New("not a script's process")
	}
	return unix.Kill(pid, sig)
}
