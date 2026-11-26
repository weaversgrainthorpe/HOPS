package database

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Backup retention: ONE number, "Number of backups kept" (Task 172, owner
// 2026-11-25). It counts every backup: automatic ones, the ones the admin
// made or uploaded, and the safety backups before an upgrade, a restore or a
// factory reset. A new backup is never blocked by it. After a backup is made
// (and in the daily clean-up and Clean up now), while there are more backups
// than the number, the OLDEST one that isn't kept-until-deleted is deleted.
// If only kept-until-deleted ones are left over the number, nothing more is
// deleted and a notice says so.
//
// PlanRetention is the ONE function that decides what is deleted; every
// clean-up (after a backup, daily, and "Clean up now") uses it.

// The number's bounds and default; the settings registry enforces the same.
// The range is the old "Never keep more than" range (3–1000), so every value
// an older HOPS saved there still fits.
const (
	MinKeptBackups     = 3
	MaxKeptBackups     = 1000
	DefaultKeptBackups = 100
)

// automaticReasons are the backups HOPS takes by itself. Only these are ever
// deleted automatically: anything else (the pre-v3-migration and
// pre-3.2-upgrade backups, a manual "Create", an upload, the safety backups
// taken when you click Restore or Factory reset, or a name HOPS doesn't
// recognise) is kept until the admin deletes it. Every backup counts towards
// the number, kept-until-deleted ones included (owner, Task 172).
var automaticReasons = map[string]bool{
	"startup":           true,
	"pre-config-update": true,
}

// backupReasonPattern takes the reason out of
// "hops-backup-YYYY-MM-DD_HH-MM-SS[Z][-n]_<reason>.db": with the Z (UTC, since
// 3.2) or without it (older names, in the server's own clock).
var backupReasonPattern = regexp.MustCompile(`^hops-backup-\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z?(?:-\d+)?_(.+)\.db$`)

// BackupReason is the reason part of a backup's name ("" if unrecognised).
func BackupReason(name string) string {
	m := backupReasonPattern.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return m[1]
}

// IsProtectedBackup reports whether a backup is kept until the admin deletes
// it (never deleted automatically): every backup that is not one HOPS takes
// by itself. It still counts towards the number.
func IsProtectedBackup(name string) bool {
	return !automaticReasons[BackupReason(name)]
}

// RetentionPolicy is the one retention setting.
type RetentionPolicy struct {
	// Count is "Number of backups kept": every backup counts.
	Count int `json:"count"`
	// Unreadable: the saved number couldn't be read, so Count is the default
	// (said on Settings › Backups and as a notice, never silently).
	Unreadable bool `json:"unreadable,omitempty"`
	// CleanupWaitUntil: the automatic clean-ups wait until this moment (UTC,
	// RFC 3339 with Z; the day after the upgrade to one number), so the
	// Backups page says so (Task 172 review #7). "" when they don't wait.
	CleanupWaitUntil string `json:"cleanupWaitUntil,omitempty"`
}

// DefaultRetention is the setting's default.
var DefaultRetention = RetentionPolicy{Count: DefaultKeptBackups}

// Normalized brings Count inside [MinKeptBackups, MaxKeptBackups]. The
// settings registry refuses anything outside, and a stored value outside is
// read as unreadable (the default, said), so this only guards callers.
func (p RetentionPolicy) Normalized() RetentionPolicy {
	p.Count = clampInt(p.Count, MinKeptBackups, MaxKeptBackups)
	return p
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// RetentionDeletion is one backup the policy deletes, and why.
type RetentionDeletion struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
	Reason    string    `json:"reason"`
}

// Ages come from each file's modification time (BackupInfo.CreatedAt), which
// HOPS sets when it writes the backup and never touches again. Anyone who can
// change mtimes in the data directory can already delete backups outright, so
// this trusts them; a file with a future mtime simply counts as newest.
//
// PlanRetention returns the backups the policy deletes, newest first: while
// there are more backups (of every kind) than Count, the oldest one that is
// not kept-until-deleted. The newest automatic backup is never deleted, so
// the backup just made always stays (a new backup is never undone by the
// number). It is pure: the backups' order in the input doesn't matter, and
// nothing is touched.
func PlanRetention(backups []BackupInfo, policy RetentionPolicy) []RetentionDeletion {
	p := policy.Normalized()
	excess := len(backups) - p.Count
	if excess <= 0 {
		return nil
	}
	auto := make([]BackupInfo, 0, len(backups))
	for _, b := range backups {
		if !IsProtectedBackup(b.Name) {
			auto = append(auto, b)
		}
	}
	sortNewestFirst(auto)
	if len(auto) <= 1 {
		return nil // only the newest automatic one (or none): it stays
	}
	deletable := auto[1:] // never the newest automatic backup
	if excess > len(deletable) {
		excess = len(deletable)
	}
	var out []RetentionDeletion
	for _, b := range deletable[len(deletable)-excess:] {
		out = append(out, RetentionDeletion{Name: b.Name, CreatedAt: b.CreatedAt, Size: b.Size,
			Reason: fmt.Sprintf("one of the oldest automatic backups; HOPS keeps %d backups in all", p.Count)})
	}
	return out
}

func sortNewestFirst(b []BackupInfo) {
	for i := 1; i < len(b); i++ { // insertion sort: stable, tiny lists
		for j := i; j > 0 && newer(b[j], b[j-1]); j-- {
			b[j], b[j-1] = b[j-1], b[j]
		}
	}
}

// newer orders by time, then by name (the name holds the timestamp), so the
// plan is deterministic when two files share a modification time.
func newer(a, b BackupInfo) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.Name > b.Name
}

// AloneFillSentence is THE sentence for kept-until-deleted backups alone
// filling Number of backups kept (owner, Task 172 Q3): the notice says it,
// and the answer to "Add a backup from a file" sends it for the page to show
// as is (Task 174), so the two never differ.
func AloneFillSentence(kept, number int) string {
	return fmt.Sprintf("Your kept-until-deleted backups alone fill Number of backups kept (%s of them, and the number is %s), so HOPS can't make room. "+
		"Delete some on Settings › Backups.", groupedCount(kept), groupedCount(number))
}

// groupedCount writes a count with thousands separators ("1,000"), the one
// number style the page's formatCount uses (UI rulebook 55).
func groupedCount(n int) string {
	s := strconv.Itoa(n)
	neg := ""
	if n < 0 {
		neg, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return neg + s
}
