package database

import (
	"context"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// PartOutside is Check database's outside-pictures part (Task 195): any icon or background picture
// still at an outside address (put in by hand, say: HOPS copies them in or removes them only when old
// data arrives). It runs with Check database only, before the backups part. "None found" and "couldn't
// check" are different states, never one.
const PartOutside = "outside"

// MaxOutsideListed bounds how many outside pictures the part lists (it counts every one).
const MaxOutsideListed = 200

// OutsideChecker finds the outside pictures: up to MaxOutsideListed of them (each as the page shows it)
// and how many there are in all; an error means it couldn't look.
type OutsideChecker func(ctx context.Context) (listed []any, total int, err error)

// SetOutsideChecker installs the outside-pictures part (the router, at start).
func (bm *BackupManager) SetOutsideChecker(fn OutsideChecker) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.chk.outside = fn
}

func (bm *BackupManager) outsideChecker() OutsideChecker {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.chk.outside
}

// checkOutsidePictures is the part: ok (none found), problems (Problems found, listed in Outside), or
// couldn't check (Reason).
func checkOutsidePictures(ctx context.Context, fn OutsideChecker) CheckPart {
	part := CheckPart{Part: PartOutside, State: PartOK}
	if fn == nil {
		part.State, part.Reason = PartCouldnt, "HOPS was still starting"
		return part
	}
	listed, total, err := fn(ctx)
	if err != nil {
		slog.Error("database check: couldn't look for pictures at other sites' addresses", "component", "backup", "error", err)
		part.State, part.Reason = PartCouldnt, "HOPS couldn't look for them: "+plainerr.Reason(err)
		return part
	}
	if total > 0 {
		part.State, part.Problems = PartProblems, total
		if len(listed) > MaxOutsideListed {
			listed = listed[:MaxOutsideListed]
		}
	}
	if listed == nil {
		listed = []any{}
	}
	part.Outside = listed
	return part
}
