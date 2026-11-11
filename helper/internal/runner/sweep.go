package runner

import (
	"fmt"
	"sort"
	"strings"
	"syscall"
	"time"
)

// SweepResult is what a sweep did, for the log.
type SweepResult struct {
	Stopped []string // actions whose leftover processes were stopped
	Left    []string // actions with processes that couldn't be stopped ("backup (pid 812)")
	Notes   []string // records set aside, and why
}

// Text words the result for helper.log; "" when there was nothing to do.
func (s SweepResult) Text() string {
	var parts []string
	if len(s.Stopped) > 0 {
		parts = append(parts, fmt.Sprintf("stopped %d script(s) the last helper left running: %s", len(s.Stopped), strings.Join(s.Stopped, ", ")))
	}
	if len(s.Left) > 0 {
		parts = append(parts, "these couldn't be stopped: "+strings.Join(s.Left, ", "))
	}
	parts = append(parts, s.Notes...)
	return strings.Join(parts, "; ")
}

// Sweep stops what is left of the runs in the ledger: the scripts of a
// helper that was killed outright (SIGKILL, a crash), which launchd doesn't
// end because each script has a process group of its own. It must run
// only by the copy that holds the helper's lock (or the uninstall, as
// root, with the service gone).
//
// A process is stopped only if every recorded fact matches: its process
// group, its session (the dead helper's), its user, and a start no earlier
// than the script's (the script's own pid: exactly its start). Each
// process is signalled by its pid, never by group, and checked again just
// before every signal. A pid reused since by any other process differs in
// session or start time, so it is never touched. A record from before the
// computer last started is only dropped. wantUID (the uninstall) also
// requires the record's user to be the helper's account.
//
// Records that are done with are dropped from the ledger; one whose
// processes outlived SIGKILL, or that couldn't be checked, is kept for the
// next sweep.
func Sweep(l *Ledger, procs ProcTable, wantUID func(uint32) bool, sleep func(time.Duration)) SweepResult {
	var res SweepResult
	recs := l.Records()
	if len(recs) == 0 {
		return res
	}
	boot, err := procs.Boot()
	if err != nil {
		res.Notes = append(res.Notes, fmt.Sprintf("the computer's start time couldn't be read (%v), so %d recorded script(s) weren't checked", err, len(recs)))
		return res
	}
	drop := func(r Record, note string) {
		if note != "" {
			res.Notes = append(res.Notes, note)
		}
		if err := l.Remove(r.RunID); err != nil {
			res.Notes = append(res.Notes, err.Error())
		}
	}
	for _, r := range recs {
		name := fmt.Sprintf("%q (run %s)", r.Action, r.RunID)
		if r.Boot != boot {
			drop(r, "")
			continue
		}
		if wantUID != nil && !wantUID(r.UID) {
			drop(r, fmt.Sprintf("%s was recorded for another account (uid %d), so it was left alone", name, r.UID))
			continue
		}
		members, err := procs.Group(r.Pgid)
		if err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("%s couldn't be checked: %v", name, err))
			continue
		}
		var mine []ProcInfo
		skipped := 0
		for _, p := range members {
			if matches(r, p) {
				mine = append(mine, p)
			} else {
				skipped++
			}
		}
		if skipped > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("%d process(es) in process group %d aren't %s's (a reused process id), so they were left alone", skipped, r.Pgid, name))
		}
		if len(mine) == 0 {
			drop(r, "")
			continue
		}
		left, errs := stopEach(procs, r, mine, sleep)
		for _, e := range errs {
			res.Notes = append(res.Notes, fmt.Sprintf("%s: %s", name, e))
		}
		if len(left) > 0 {
			var pids []string
			for _, p := range left {
				pids = append(pids, fmt.Sprint(p.Pid))
			}
			res.Left = append(res.Left, fmt.Sprintf("%s (pid %s)", r.Action, strings.Join(pids, ", ")))
			continue
		}
		res.Stopped = append(res.Stopped, r.Action)
		drop(r, "")
	}
	sort.Strings(res.Stopped)
	return res
}

// matches: p is one of the run's processes.
func matches(r Record, p ProcInfo) bool {
	if p.Pgid != r.Pgid || p.Sid != r.Sid || p.UID != r.UID || p.Start.Before(r.LeaderStart) {
		return false
	}
	return p.Pid != r.Pgid || p.Start == r.LeaderStart
}

// look checks p again just now. present: the same process is there and
// still the run's (a pid now held by any other process means p is gone).
// A lookup that fails is neither: err says so.
func look(procs ProcTable, r Record, p ProcInfo) (present bool, err error) {
	now, ok, err := procs.Proc(p.Pid)
	if err != nil {
		return false, err
	}
	return ok && now.Start == p.Start && matches(r, now), nil
}

// stopEach sends SIGTERM to each process, waits, then SIGKILL to what is
// left, and returns what is still there after that. A process is signalled
// only when it was just confirmed present and still the run's; one that
// can't be looked up is never signalled and counts as still there, with
// why in errs.
func stopEach(procs ProcTable, r Record, ps []ProcInfo, sleep func(time.Duration)) (left []ProcInfo, errs []string) {
	failed := map[int]string{}
	signal := func(ps []ProcInfo, sig syscall.Signal) {
		for _, p := range ps {
			present, err := look(procs, r, p)
			if err != nil {
				failed[p.Pid] = err.Error()
				continue
			}
			if present {
				procs.Signal(p.Pid, sig) // ESRCH: gone already; anything else shows as still there
			}
		}
	}
	waitGone := func(ps []ProcInfo, d time.Duration) []ProcInfo {
		const step = 50 * time.Millisecond
		for waited := time.Duration(0); ; waited += step {
			var left []ProcInfo
			for _, p := range ps {
				present, err := look(procs, r, p)
				if err != nil {
					failed[p.Pid] = err.Error()
				}
				if present || err != nil {
					left = append(left, p)
				}
			}
			if len(left) == 0 || waited >= d {
				return left
			}
			sleep(step)
		}
	}
	signal(ps, syscall.SIGTERM)
	left = waitGone(ps, sweepWait.term)
	if len(left) > 0 {
		signal(left, syscall.SIGKILL)
		left = waitGone(left, sweepWait.kill)
	}
	for _, p := range left {
		if why, ok := failed[p.Pid]; ok {
			errs = append(errs, fmt.Sprintf("pid %d couldn't be looked up (%s), so it wasn't signalled", p.Pid, why))
		}
	}
	return left, errs
}
