package api

import (
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// HOPS 3.2 serves "This computer's helper" at /helper (the frontend route),
// so a dashboard stored at /helper (allowed up to 3.1) could no longer be
// opened. At every start, after any conversion of the stored document (HOPS 2
// data converted at start, a 3.0/3.1 layout upgrade), such a dashboard is
// moved to the first free /helper-2, /helper-3, … and an admin notice says so.
//
//   - One transaction: the move, the dashboard's revision bump and the saved
//     notice (armed_notices) commit together or not at all.
//   - Idempotent: once moved there is no dashboard at /helper, so a later start
//     writes nothing and arms nothing.
//   - Never silent: if the transaction fails nothing changes, a warning notice
//     names the dashboard still at /helper and the reason, and the next start
//     tries again.
//
// Imports have their own rule (reservedPath in the import merge), which moves
// a dashboard at /helper the same way and reports it in the import result.

// helperSegment is the reserved path the helper page uses.
const helperSegment = "/helper"

// noticeHelperMovedPrefix starts the id of a saved "moved off /helper" notice.
const noticeHelperMovedPrefix = "helper-path-moved-"

// noticeHelperMoveFailed is the in-memory warning shown when the move failed this start.
const noticeHelperMoveFailed = "helper-path-move-failed"

type helperMove struct {
	id, name, to string
}

func (m helperMove) noticeText() string {
	return fmt.Sprintf("Your dashboard '%s' was at /helper, which HOPS 3.2 uses for its helper page. It's now at %s.", m.name, m.to)
}

func (m helperMove) noticeID() string {
	h := fnv.New32a()
	h.Write([]byte(m.id + "\x00" + m.to)) // #nosec G104 -- hash.Hash.Write never returns an error
	return fmt.Sprintf("%s%08x", noticeHelperMovedPrefix, h.Sum32())
}

// isHelperPath reports whether p is the helper page's address ("/helper",
// "helper", "//Helper": leading slashes and case don't matter).
func isHelperPath(p string) bool { return strings.EqualFold(normPath(p), helperSegment) }

// helperPathMoves moves, in doc, each dashboard at /helper to the first free
// /helper-N (N ≥ 2; a path is taken if any dashboard has it, in any case),
// bumping its revision. It returns what it moved, in document order.
func helperPathMoves(doc configdoc.Obj) []helperMove {
	l, _ := doc["dashboards"].([]any)
	taken := map[string]bool{}
	for _, d := range l {
		if m, ok := d.(configdoc.Obj); ok {
			if p, ok := m["path"].(string); ok {
				taken[strings.ToLower(normPath(p))] = true
			}
		}
	}
	var moves []helperMove
	for _, d := range l {
		m, ok := d.(configdoc.Obj)
		if !ok {
			continue
		}
		p, _ := m["path"].(string)
		if !isHelperPath(p) {
			continue
		}
		to := ""
		for n := 2; ; n++ {
			to = fmt.Sprintf("%s-%d", helperSegment, n)
			if !taken[to] {
				break
			}
		}
		taken[to] = true
		m["path"] = to
		if rev, ok := m["revision"].(float64); ok {
			m["revision"] = rev + 1
		}
		id, _ := m["id"].(string)
		moves = append(moves, helperMove{id: id, name: dashboardLabel(m), to: to})
	}
	return moves
}

// moveStoredHelperPaths runs the move on the stored document in one
// transaction with its notices. A missing config row (a fresh install) or a
// document that isn't HOPS 3 yet has nothing to move. stillThere names the
// dashboards at /helper when it fails (for the warning).
func moveStoredHelperPaths(db *sql.DB) (moves []helperMove, stillThere []string, err error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	doc, err := configdoc.Load(tx)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, configdoc.ErrNotV3) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	moves = helperPathMoves(doc)
	if len(moves) == 0 {
		return nil, nil, nil
	}
	names := make([]string, len(moves))
	for i, m := range moves {
		names[i] = m.name
	}
	if err := configdoc.Save(tx, doc); err != nil {
		return nil, names, err
	}
	for _, m := range moves {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO armed_notices (id, text) VALUES (?, ?)`, m.noticeID(), m.noticeText()); err != nil {
			return nil, names, fmt.Errorf("saving the notice in armed_notices: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, names, err
	}
	return moves, nil, nil
}

// moveHelperPaths is the start-up step (NewRouter). A failed migration leaves
// the stored document alone, so it is skipped then (the next start retries).
func (r *Router) moveHelperPaths() {
	if r.migration.Failed {
		return
	}
	moves, still, err := moveStoredHelperPaths(r.db)
	if err != nil {
		slog.Error("could not move a dashboard off /helper (HOPS's helper page); it stays there until the next start tries again",
			"component", "api", "dashboards", strings.Join(still, ", "), "error", err)
		r.helperMoveFailure = &notice{ID: noticeHelperMoveFailed, Level: "warning", Sticky: true, Text: helperMoveWarning(still, err)}
		return
	}
	for _, m := range moves {
		slog.Warn("dashboard moved off /helper (HOPS 3.2's helper page)", "component", "api", "dashboard", m.id, "name", m.name, "to", m.to)
	}
}

// helperMoveWarning words the failure: naming the dashboards known to be at /helper, or, when the
// document couldn't even be read (still is empty), saying HOPS couldn't check, never that one is there.
func helperMoveWarning(still []string, err error) string {
	if len(still) == 0 {
		return "HOPS couldn't check whether a dashboard is at /helper, which HOPS 3.2 uses for its helper page: " +
			err.Error() + ". It will check again at the next start."
	}
	quoted := make([]string, len(still))
	for i, n := range still {
		quoted[i] = "'" + n + "'"
	}
	return "Your dashboard " + strings.Join(quoted, ", ") + " is still at /helper, which HOPS 3.2 uses for its helper page, " +
		"so it can't be opened there. HOPS couldn't move it: " + err.Error() + ". It will try again at the next start."
}
