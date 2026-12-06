package database

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Backup retention (Task 187, owner 2026-11-27): "HOPS keeps every backup you
// pin, plus your newest N others." N is "Number of backups kept". A pinned
// backup never counts and is never deleted by HOPS; an unpinned one, of any
// kind, takes its turn ("It joins the others"); a damaged one never counts and
// is never deleted by HOPS either (the admin deletes it). A new backup is never
// blocked. After a backup is made (and in the daily clean-up and Clean up now),
// the unpinned backups older than the newest N are deleted.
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

// automaticReasons are the backups HOPS takes by itself: they start unpinned.
// Anything else (the safety backups before an upgrade, a manual
// "Create", an upload, the safety backups taken when you click Restore or
// Factory reset, or a name HOPS doesn't recognise) starts pinned. The admin
// can pin or unpin any of them (SetPinned).
var automaticReasons = map[string]bool{
	StartupReason:      true,
	ConfigUpdateReason: true,
}

// backupReasonPattern takes the reason out of
// "hops-backup-YYYY-MM-DD_HH-MM-SS[Z][-n]_<reason>.db[.gz]": with the Z (UTC,
// since 3.2) or without it (older names, in the server's own clock), stored
// as it is (".db") or compressed (".db.gz", since Task 187).
var backupReasonPattern = regexp.MustCompile(`^hops-backup-\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z?(?:-\d+)?_(.+?)\.db(?:\.gz)?$`)

// BackupReason is the reason part of a backup's name ("" if unrecognised).
func BackupReason(name string) string {
	m := backupReasonPattern.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return m[1]
}

// IsProtectedBackup reports whether a backup starts pinned (kept until the
// admin deletes it): every backup that is not one HOPS takes by itself. Its
// pin is then the admin's to change (BackupInfo.Pinned is what counts).
func IsProtectedBackup(name string) bool {
	return !automaticReasons[BackupReason(name)]
}

// RetentionPolicy is the one retention setting.
type RetentionPolicy struct {
	// Count is "Number of backups kept": how many unpinned backups HOPS keeps.
	Count int `json:"count"`
	// Unreadable: the saved number couldn't be read, so Count is the default
	// (said on Settings › Backups and as a notice, never silently).
	Unreadable bool `json:"unreadable,omitempty"`
	// Unusable: when Unreadable, the sentence that says so, the start-up notice's own words (api
	// backupCountUnusableWords); Settings › Backups shows it as it is.
	Unusable string `json:"unusable,omitempty"`
	// CleanupWaitUntil: the automatic clean-ups wait until this moment (UTC,
	// RFC 3339 with Z), so the Backups page says so (Task 172 review #7).
	// "" when they don't wait.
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
// PlanRetention returns the backups the policy deletes, newest first: the
// unpinned, sound backups older than the newest Count of them. Count is at
// least 3, so the backup just made always stays. It is pure: the backups'
// order in the input doesn't matter, and nothing is touched.
func PlanRetention(backups []BackupInfo, policy RetentionPolicy) []RetentionDeletion {
	p := policy.Normalized()
	turn := make([]BackupInfo, 0, len(backups))
	for _, b := range backups {
		if !b.Pinned && !b.Damaged {
			turn = append(turn, b)
		}
	}
	if len(turn) <= p.Count {
		return nil
	}
	sortNewestFirst(turn)
	var out []RetentionDeletion
	for _, b := range turn[p.Count:] {
		out = append(out, RetentionDeletion{Name: b.Name, CreatedAt: b.CreatedAt, Size: b.Size,
			Reason: fmt.Sprintf("older than your newest %s backups that aren't pinned", groupedCount(p.Count))})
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
