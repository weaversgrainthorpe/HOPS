//go:build windows

package runner

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// procTree is a run's Job Object. The script starts suspended, joins the job
// and only then runs, so every process it starts is in the job too.
type procTree struct {
	job windows.Handle
}

// prepare starts the script suspended and without a console window.
func prepare(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW
}

func setKillOnClose(job windows.Handle, on bool) error {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if on {
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	}
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return err
}

func startTree(cmd *exec.Cmd) (*procTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("creating a job object: %w", err)
	}
	if err := setKillOnClose(job, true); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("setting up the job object: %w", err)
	}
	if err := startOrdinary(cmd); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	abandon := func(step string, err error) (*procTree, error) {
		_ = cmd.Process.Kill()
		windows.CloseHandle(job)
		go cmd.Wait() // reap; the run ends as could-not-start
		return nil, fmt.Errorf("%s: %w", step, err)
	}
	pid := uint32(cmd.Process.Pid)
	ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return abandon("opening the script's process", err)
	}
	err = windows.AssignProcessToJobObject(job, ph)
	windows.CloseHandle(ph)
	if err != nil {
		return abandon("adding the script to its job object", err)
	}
	if err := resumeProcess(pid); err != nil {
		return abandon("resuming the script", err)
	}
	return &procTree{job: job}, nil
}

// startOrdinary starts the script with the account's ordinary rights, never
// with administrator ones the helper itself has (rights_windows.go).
func startOrdinary(cmd *exec.Cmd) error {
	tok, err := ordinaryToken()
	if err != nil {
		return fmt.Errorf("giving the script the account's ordinary rights, so it wasn't run: %w", err)
	}
	if tok != 0 {
		defer tok.Close()
		cmd.SysProcAttr.Token = syscall.Token(tok)
		if cmd.Env == nil {
			// The helper's own, as without a token (Go would make another from the token).
			cmd.Env = os.Environ()
		}
	}
	return cmd.Start()
}

// resumeProcess resumes the threads of a process started suspended.
func resumeProcess(pid uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	resumed := 0
	for err = windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
		if te.OwnerProcessID != pid {
			continue
		}
		th, oerr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
		if oerr != nil {
			return oerr
		}
		_, rerr := windows.ResumeThread(th)
		windows.CloseHandle(th)
		if rerr != nil {
			return rerr
		}
		resumed++
	}
	if resumed == 0 {
		return fmt.Errorf("no thread found for process %d", pid)
	}
	return nil
}

// stop ends every process in the job at once. Windows has no polite stop for
// a windowless script, so grace is not used.
func (t *procTree) stop(grace time.Duration) error {
	if err := windows.TerminateJobObject(t.job, 1); err != nil {
		return fmt.Errorf("ending the script's job: %w", err)
	}
	return nil
}

// close releases the job. After a normal end, kill-on-close is cleared first
// so an app the script started on purpose keeps running; otherwise closing
// the job ends anything left. If clearing fails, the handle is kept open
// (closing it would end those apps) and the failure is returned.
//
// If the helper itself quits or crashes mid-run, Windows closes the job and
// ends the script, as systemd does on Linux (on macOS the helper stops its
// scripts itself as it quits: see kill_unix.go).
func (t *procTree) close(endedByItself bool) error {
	if endedByItself {
		if err := setKillOnClose(t.job, false); err != nil {
			return fmt.Errorf("keeping apps the script started: %w", err)
		}
	}
	return windows.CloseHandle(t.job)
}
