package settings

import (
	"strconv"
	"strings"
)

// One backup number (Task 172, owner 2026-11-25). 3.0 and 3.1 had three
// retention settings ("Always keep the newest", "Also keep every backup newer
// than", "Never keep more than"); 3.2 has one, "Number of backups kept"
// (KeyBackupCount): since Task 187, how many backups that aren't pinned HOPS
// keeps (pinned ones don't count). The upgrade from 3.0 or 3.1 sets it from
// the three old ones by OldBackupNumber (store's oldtables_settings.go).

// The old defaults of "Always keep the newest" and "Never keep more than" (git show
// v3.1.0:backend/internal/settings/settings.go).
const (
	oldKeepCountDefault = 10
	oldMaxCountDefault  = 100
)

// OldBackupNumber is what an older HOPS's three backup settings actually kept, as one number (owner,
// 2026-12-05: "what it actually had", replacing Task 172's "take Never keep more than"): "Always keep the
// newest" (keep; its default when missing), capped by "Never keep more than" (max; its default when missing
// or unreadable), and brought inside today's range (min..most). kept is what the older HOPS kept by number
// (before today's range); unreadable is true when "Always keep the newest" couldn't be read, so its old default
// is used. "Also keep every backup newer than" never changes the number: keeping by age has gone, and the
// upgrade's list says so.
func OldBackupNumber(keep, max string, hadKeep, hadMax bool, min, most int) (n, kept int, unreadable bool) {
	kept = oldKeepCountDefault
	if hadKeep {
		if v, err := strconv.Atoi(strings.TrimSpace(keep)); err == nil && v >= 0 {
			kept = v
		} else {
			unreadable = true
		}
	}
	ceiling := oldMaxCountDefault
	if hadMax {
		if v, err := strconv.Atoi(strings.TrimSpace(max)); err == nil && v > 0 {
			ceiling = v
		}
	}
	kept = min0(kept, ceiling)
	n = max0(min0(kept, most), min)
	return n, kept, unreadable
}

func min0(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max0(a, b int) int {
	if a > b {
		return a
	}
	return b
}
