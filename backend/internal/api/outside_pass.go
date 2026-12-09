package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Task 195: the ONE try. When old data arrives (the first start after an upgrade from data that could
// hold outside pictures, the first start after any restore, and inside every import), HOPS tries once
// to copy each outside picture in. Copied: HOPS's own copy is used. Not copied, for any reason (no
// network, the site said it isn't there, not a picture, too big, out of time): the address is removed
// from every place it is used, and the record of the pass (the list on Settings › Database › Removed
// pictures) says what was removed, why and where. HOPS never tries again by itself.
//
// All or nothing: the dashboards, the database's icons, the record and the marker are written in one
// transaction, and the copies just made are removed again if it fails. Then nothing was changed, a notice
// says so, and the pass runs at the next start: the one re-run, since nothing fetched was kept. Your
// backgrounds list and background categories (backgrounds.json) are changed only after that commit
// (changeBackgroundsAfter): if that write fails, the record and a notice name the entries left.

// The pass's time allowed (as Tasks 155–156 set it, and bounded for a Pi Zero): backgrounds first, then
// icons, each its own budget, 4 pictures at a time (bgCopyWorkers). Variables only so tests can shorten them.
var (
	outsideBgBudget   = 30 * time.Second
	outsideIconBudget = 30 * time.Second
)

// maxRemovedRows bounds one record's rows (the rest are counted in Removed, and the list says so).
const maxRemovedRows = 2000

// What brought a pass (removedRecord.Event).
const (
	eventUpgrade = "upgrade" // the first start after an upgrade
	eventRestore = "restore" // the first start after a restore
	eventImport  = "import"  // an import
	eventCheck   = "check"   // Check database's Remove them
)

// outsidePassBeforeCommit is a test seam: when set, its error stops the pass just before it commits
// (a failed write). Nil in the product.
var outsidePassBeforeCommit func() error

// removedPicture is one row of the list: one picture removed, why, and where it was used.
type removedPicture struct {
	Address string    `json:"address"` // as stored, cleaned, with any password or key taken out
	Why     string    `json:"why"`     // in plain words
	Reason  string    `json:"reason"`  // the kind of why (why*)
	Picture string    `json:"picture"` // "icon" or "background"
	Icons   []iconUse `json:"iconUses,omitempty"`
	Bgs     []bgUse   `json:"backgroundUses,omitempty"`
	// Key names the address without quoting it (Check database's Remove them sends it back).
	Key string `json:"key,omitempty"`
}

// removedRecord is one pass's record.
type removedRecord struct {
	ID                int64            `json:"id"`
	At                string           `json:"at"` // UTC with a Z
	Event             string           `json:"event"`
	File              string           `json:"file,omitempty"`
	CopiedIcons       int              `json:"copiedIcons"`
	CopiedBackgrounds int              `json:"copiedBackgrounds"`
	Removed           int              `json:"removed"` // every one removed (Rows may hold fewer)
	Rows              []removedPicture `json:"rows"`
	// Notes: what the pass couldn't finish after its write (F4: entries of Your backgrounds it couldn't
	// remove), in plain words.
	Notes []string `json:"notes,omitempty"`
	// Damaged: its stored rows can't be read (F8); the others are still listed, and it can be deleted.
	Damaged bool `json:"damaged,omitempty"`
}

// copyResult is what trying to copy the found pictures in did: what to change, and the rows removed.
type copyResult struct {
	change      pictureChange
	rows        []removedPicture
	copiedIcons int // copies in Your icons (a Dashboard Icon HOPS ships uses its own, not counted)
	copiedBgs   int
	createdIcon []string // copies made now (undone when the write fails)
	createdBg   []string
	builtIn     int // icons that use HOPS's own Dashboard Icon
}

// copyMode is how copyOutside works: whether it fetches at all (Remove them doesn't), and its time.
type copyMode struct {
	fetch      bool
	bgBudget   time.Duration
	iconBudget time.Duration
	shared     bool   // one budget for both (an import's reply time)
	noTime     string // set: nothing is fetched, each fails for this reason (no reply time left)
}

// failedRow is the list's row for a picture that couldn't be copied.
func failedRow(picture, addr string, o copyOutcome, f outsideFound) removedPicture {
	row := removedPicture{Address: shownAddr(addr), Why: o.Reason, Reason: o.Kind, Picture: picture}
	if picture == "icon" {
		row.Icons = f.Icons[addr]
	} else {
		row.Bgs = f.Backgrounds[addr]
	}
	return row
}

// copyOutside tries once to copy each found picture in, within the mode's time: backgrounds first,
// then icons. Each address is fetched once (its forms written differently are fetched as written).
func (r *Router) copyOutside(parent context.Context, f outsideFound, m copyMode) copyResult {
	res := copyResult{change: newPictureChange()}
	var shared context.Context
	if m.shared {
		var cancel context.CancelFunc
		shared, cancel = context.WithTimeout(parent, m.bgBudget)
		defer cancel()
	}
	run := func(picture string, addrs []string, budget time.Duration, copyIn func(context.Context, string, string) copyOutcome) (copyBatch, map[string]copyOutcome) {
		failed := map[string]copyOutcome{}
		fetchable := map[string][]string{} // the address to fetch → the stored addresses written that way
		var order []string
		for _, a := range addrs {
			switch {
			case m.noTime != "":
				failed[a] = copyOutcome{Kind: whyTimeout, Reason: m.noTime}
			case !m.fetch:
				failed[a] = copyOutcome{Kind: whyByCheck, Reason: "Found by Check database, and removed with Remove them"}
			default:
				u, ok := fetchableAddr(a)
				if !ok {
					failed[a] = copyOutcome{Kind: whyNotPicture, Reason: whyNotAddress}
					continue
				}
				if _, seen := fetchable[u]; !seen {
					order = append(order, u)
				}
				fetchable[u] = append(fetchable[u], a)
			}
		}
		b := copyBatch{Copied: map[string]string{}, Failed: map[string]copyOutcome{}}
		if len(order) > 0 {
			ctx := shared
			if ctx == nil {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(parent, budget)
				defer cancel()
			}
			slog.Info("outside pictures: copying "+picture+"s from other sites into HOPS (once)", "component", "pictures", "count", len(order))
			// Each copy is named after the first place on the screens that uses it (owner, 2026-12-09).
			copyOne := func(ctx context.Context, u string) copyOutcome {
				return copyIn(ctx, u, f.copyName(picture, fetchable[u]))
			}
			got := copyEach(ctx, order, copyOne)
			b.Created = got.Created
			for u, c := range got.Copied {
				for _, a := range fetchable[u] {
					b.Copied[a] = c
				}
			}
			for u, o := range got.Failed {
				for _, a := range fetchable[u] {
					failed[a] = o
				}
			}
		}
		return b, failed
	}

	bgAddrs := sortedAddrs(f.Backgrounds)
	bgDone, bgFailed := run("background", bgAddrs, m.bgBudget, r.copyBackgroundIn)
	for a, c := range bgDone.Copied {
		res.change.BgCopy[a] = c
	}
	res.copiedBgs, res.createdBg = len(bgDone.Copied), bgDone.Created
	for _, a := range sortedAddrs(bgFailed) {
		res.change.BgGone[a] = true
		res.rows = append(res.rows, failedRow("background", a, bgFailed[a], f))
	}

	var iconAddrs []string
	for _, a := range sortedAddrs(f.Icons) {
		if b, ok := builtInIconFor(a); ok {
			res.change.IconCopy[a] = b // a Dashboard Icon HOPS ships: its own, never fetched (Task 157)
			res.builtIn++
			continue
		}
		iconAddrs = append(iconAddrs, a)
	}
	iconDone, iconFailed := run("icon", iconAddrs, m.iconBudget, r.copyIconIn)
	for a, c := range iconDone.Copied {
		res.change.IconCopy[a] = c
	}
	res.copiedIcons, res.createdIcon = len(iconDone.Copied), iconDone.Created
	for _, a := range sortedAddrs(iconFailed) {
		res.change.IconGone[a] = true
		res.rows = append(res.rows, failedRow("icon", a, iconFailed[a], f))
	}
	return res
}

// undoCopies removes the copies a pass made when its write didn't happen. It returns what stayed, in
// words ("" when every one went): never only logged (F3).
func (r *Router) undoCopies(c copyResult) string {
	bgLeft := r.removeCreatedBackgrounds(c.createdBg)
	iconLeft := r.removeCreatedIcons(c.createdIcon)
	var parts []string
	if n := len(bgLeft); n > 0 {
		parts = append(parts, counted.Words(n, "copy", "copies")+" it had made stayed in Your backgrounds › Uploads")
	}
	if n := len(iconLeft); n > 0 {
		parts = append(parts, counted.Words(n, "copy", "copies")+" it had made stayed in Your icons › Uploads")
	}
	if len(parts) == 0 {
		return ""
	}
	return "Not everything could be undone: " + strings.Join(parts, ", and ") + " (delete them there if you don't want them)."
}

// whatChanged is the sentence about what a failed write left: undo's words, or that nothing changed.
func whatChanged(undo string) string {
	if undo != "" {
		return "No picture was removed. " + undo
	}
	return "Nothing was changed: no picture was copied in or removed."
}

// insertRemovedRecord stores one pass's record (rows bounded by maxRemovedRows) and returns its id. A
// pass that only copied is stored too, for its notice, but isn't listed (removed 0).
func insertRemovedRecord(tx *sql.Tx, at time.Time, event, file string, c copyResult) (int64, error) {
	rows := c.rows
	if len(rows) > maxRemovedRows {
		rows = rows[:maxRemovedRows]
	}
	for i := range rows {
		rows[i].Key = "" // the record keeps no key back to the address
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO removed_pictures (at, event, file, copied_icons, copied_backgrounds, removed, rows) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hopstime.Stamp(at), event, file, c.copiedIcons, c.copiedBgs, len(c.rows), string(b))
	if err != nil {
		return 0, fmt.Errorf("save the list of pictures removed: %w", err)
	}
	return res.LastInsertId()
}

// passResult is what a pass over the stored data did.
type passResult struct {
	Found    int
	Copy     copyResult
	RecordID int64 // 0: nothing found, so no record
}

// findStoredOutside is every outside picture in the stored data (the dashboards, the database's icons,
// Discovery's saved result icons, your background categories and backgrounds list).
func (r *Router) findStoredOutside() (outsideFound, error) {
	f := newOutsideFound()
	if outsideFindHook != nil {
		if err := outsideFindHook(); err != nil {
			return f, err
		}
	}
	r.bgMu.Lock()
	bg, err := r.loadBackgroundData()
	r.bgMu.Unlock()
	if err != nil {
		return f, fmt.Errorf("read the backgrounds list: %w", err)
	}
	doc, err := configdoc.Load(r.db)
	if err != nil {
		return f, fmt.Errorf("read the dashboards: %w", err)
	}
	findOutsideInDoc(doc, f)
	if err := findOutsideKept(r.db, bg, f); err != nil {
		return f, err
	}
	return f, nil
}

// The pass's states in once_markers (database.OutsidePicturesMarker), besides "" (data from before the
// pass), "restore" and "done": "tried-1:<event>" is written before the one try fetches anything, and
// "tried-2:<event>" before the one allowed re-run (a try whose write failed, or that HOPS stopped
// during). At "tried-2" HOPS never fetches again by itself (tenet 10, F1).
const (
	triedOnce  = "tried-1:"
	triedTwice = "tried-2:"
)

// outsideFindHook and restoreAppliedOverride are test seams (nil in the product): a failure to read what
// to copy, and a restore applied at this start whose own marker write failed.
var (
	outsideFindHook        func() error
	restoreAppliedOverride func() bool
)

// outsideMarkHook is a test seam: when set, its error stands for a marker write that fails. Nil in the product.
var outsideMarkHook func(state string) error

// setOutsideState writes the marker's state.
func setOutsideState(e configdoc.Execer, state string) error {
	if outsideMarkHook != nil {
		if err := outsideMarkHook(state); err != nil {
			return err
		}
	}
	_, err := e.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, ?, "+hopstime.SQLNow+")",
		database.OutsidePicturesMarker, state)
	return err
}

// errTryNotRecorded: a start's pass stopped before its try was recorded (it couldn't read what to copy, or
// couldn't record the try), so it fetched nothing (F1; review 2, N1).
type errTryNotRecorded struct{ err error }

func (e errTryNotRecorded) Error() string { return e.err.Error() }

// runStoredPass is one pass over the stored data for event: find, copy (unless fetch is false), then
// change everything in one write. only (Remove them) limits it to the pictures with those keys. A
// start's pass (attempt 1 or 2) first records the try (no fetch when that can't be recorded), and marks
// the data done in its write.
func (r *Router) runStoredPass(event string, fetch bool, only map[string]bool, attempt int) (passResult, error) {
	var res passResult
	f, err := r.findStoredOutside()
	if err != nil {
		if attempt > 0 {
			return res, errTryNotRecorded{err} // nothing tried, nothing fetched (review 2, N1)
		}
		return res, err
	}
	if only != nil {
		for a := range f.Icons {
			if !only[outsideKey("icon", a)] {
				delete(f.Icons, a)
			}
		}
		for a := range f.Backgrounds {
			if !only[outsideKey("background", a)] {
				delete(f.Backgrounds, a)
			}
		}
	}
	start := attempt > 0
	res.Found = f.count()
	if res.Found == 0 {
		if start {
			if err := markOutsideDone(r.db); err != nil {
				return res, fmt.Errorf("mark that the pictures from other sites have been looked for: %w", err)
			}
		}
		return res, nil
	}
	if start {
		state := triedOnce + event
		if attempt > 1 {
			state = triedTwice + event
		}
		if err := setOutsideState(r.db, state); err != nil {
			return res, errTryNotRecorded{err}
		}
	}
	res.Copy = r.copyOutside(context.Background(), f, copyMode{fetch: fetch, bgBudget: outsideBgBudget, iconBudget: outsideIconBudget})
	id, err := r.writePass(event, "", res.Copy, start)
	if err != nil {
		return res, passWriteError{err: err, undo: r.undoCopies(res.Copy)}
	}
	res.RecordID = id
	slog.Info("outside pictures: done", "component", "pictures", "event", event, "copied_icons", res.Copy.copiedIcons,
		"copied_backgrounds", res.Copy.copiedBgs, "used_builtin", res.Copy.builtIn, "removed", len(res.Copy.rows))
	for _, row := range res.Copy.rows {
		slog.Warn("outside pictures: removed a picture HOPS couldn't copy in", "component", "pictures", "picture", row.Picture, "address", row.Address, "why", row.Why)
	}
	return res, nil
}

// passWriteError is a pass whose write failed, with what its undo left (words, "" when nothing stayed).
type passWriteError struct {
	err  error
	undo string
}

func (e passWriteError) Error() string { return e.err.Error() }
func (e passWriteError) Unwrap() error { return e.err }

// backgroundsSaveHook is a test seam: when set, its error stands for backgrounds.json that can't be
// saved after a pass's commit. Nil in the product.
var backgroundsSaveHook func() error

// noticeBackgroundsListLeft + a number: the notice when the backgrounds list couldn't be changed after
// a pass's write (F4).
const noticeBackgroundsListLeft = "backgrounds-list-left-"

// writePass puts the copies in place and removes the rest in one transaction: the dashboards, the
// database's icons, Discovery's saved result icons, the record (when anything was copied or removed) and
// the start's marker. Your backgrounds list and background categories (backgrounds.json) are changed
// after the commit (F4: never before it): if that fails, the record says which entries are left and a
// notice says so (Check database finds them).
func (r *Router) writePass(event, file string, c copyResult, markDone bool) (int64, error) {
	if r.storeDB != nil {
		// The new tables hold the dashboards (phase 3.1's switch): the old copy is never written (oldDocWriteRefused).
		return 0, errors.New(oldDocWriteText)
	}
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	doc, err := configdoc.Load(tx)
	if err != nil {
		return 0, fmt.Errorf("read the dashboards: %w", err)
	}
	changed := false
	dashes, _ := doc["dashboards"].([]any)
	for _, dv := range dashes {
		if d, ok := dv.(configdoc.Obj); ok && changeDashboard(d, c.change) {
			if rev, ok := intRevision(d["revision"]); ok {
				d["revision"] = rev + 1 // an editor open on an older copy is told it changed elsewhere
			}
			changed = true
		}
	}
	if changed {
		if err := configdoc.Save(tx, doc); err != nil {
			return 0, fmt.Errorf("save the dashboards: %w", err)
		}
	}
	if err := changeKeptIcons(tx, c.change); err != nil {
		return 0, err
	}
	if err := changeDiscoveryResultIcons(tx, c.change); err != nil {
		return 0, err
	}
	var id int64
	if len(c.rows) > 0 || c.copiedIcons+c.copiedBgs > 0 {
		if id, err = insertRemovedRecord(tx, time.Now().UTC(), event, file, c); err != nil {
			return 0, err
		}
	}
	if markDone {
		if err := markOutsideDone(tx); err != nil {
			return 0, err
		}
	}
	if outsidePassBeforeCommit != nil {
		if err := outsidePassBeforeCommit(); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	r.changeBackgroundsAfter(c.change, id)
	return id, nil
}

// changeBackgroundsAfter changes your backgrounds list and background categories after a pass's commit.
// A failure is said: the record's notes (when there is one) and a notice name what is left.
func (r *Router) changeBackgroundsAfter(c pictureChange, recordID int64) {
	r.bgMu.Lock()
	data, err := r.loadBackgroundData()
	var left []string
	if err == nil {
		left = backgroundEntriesFor(data, c)
		if changeBackgroundData(data, c) {
			if backgroundsSaveHook != nil {
				err = backgroundsSaveHook()
			}
			if err == nil {
				err = r.saveBackgroundData(data)
			}
		}
	}
	r.bgMu.Unlock()
	if err == nil {
		return
	}
	slog.Error("outside pictures: couldn't change the backgrounds list after the pass; these entries are left", "component", "pictures", "left", strings.Join(left, ", "), "error", err)
	what := "the backgrounds list"
	if len(left) > 0 {
		what = strings.Join(left, ", ")
	}
	note := plainFailureNext("HOPS couldn't change Your backgrounds", err, "So these stayed as they were: "+what+
		". Settings › Database › Check database finds them, and Remove them removes them; "+plainerr.IfItKeepsHappening+".")
	if recordID > 0 {
		b, _ := json.Marshal([]string{note})
		if _, uerr := r.db.Exec(`UPDATE removed_pictures SET notes = ? WHERE id = ?`, string(b), recordID); uerr != nil {
			slog.Error("outside pictures: couldn't add a note to the list of pictures removed", "component", "pictures", "error", uerr)
		}
	}
	r.addPictureNote(noticeBackgroundsListLeft, note)
}

// backgroundEntriesFor names the entries of Your backgrounds and the background categories c would change.
func backgroundEntriesFor(data *BackgroundData, c pictureChange) []string {
	var out []string
	for _, im := range data.Images {
		if _, ok := c.BgCopy[im.URL]; ok || c.BgGone[im.URL] {
			out = append(out, fmt.Sprintf("the background %q", im.Name))
		}
	}
	for _, cat := range data.Categories {
		if _, ok := c.IconCopy[cat.Icon]; ok || c.IconGone[cat.Icon] {
			out = append(out, fmt.Sprintf("the icon of the background category %q", cat.Name))
		}
	}
	return out
}

// markOutsideDone marks the data as gone through the pass, and drops the earlier copy records
// (Tasks 155–156: never released; nothing reads them any more).
func markOutsideDone(e configdoc.Execer) error {
	if err := setOutsideState(e, database.OutsidePicturesDone); err != nil {
		return err
	}
	_, err := e.Exec("DELETE FROM once_markers WHERE name IN ('background-web-copy', 'icon-web-copy')")
	return err
}

// outsidePassState reads the marker: "" (none: data from before the pass), done, restore or tried-N:<event>.
func outsidePassState(q configdoc.Querier) (string, error) {
	var state string
	err := q.QueryRow("SELECT state FROM once_markers WHERE name = ?", database.OutsidePicturesMarker).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return state, err
}

// Words for the start's notice when the pass couldn't finish (F1: each true for its state).
const (
	outsideTriesOnceMore = " HOPS tries once more when it next starts (Settings › Global settings › Restart HOPS); if it doesn't work then, please report it" + plainerr.ReportWithLogs + "."
	outsideGivesUp       = " HOPS won't try again by itself. " + plainerr.LogsHaveReason + ": fix that (for example, free up disk space), then remove these pictures without fetching anything: on Settings › Database, click Check database, then Remove them."
)

// outsidePicturesAtStart runs the pass when old data has arrived (NewRouter, before HOPS serves a page):
// a restore applied at this start, or a marker saying one was, or data without the marker (an upgrade);
// once more after a try that couldn't finish; never again after that. A failure is the start-up notice.
func (r *Router) outsidePicturesAtStart() {
	state, err := outsidePassState(r.db)
	if err != nil {
		slog.Error("outside pictures: couldn't read whether the one-time copy has run", "component", "pictures", "error", err)
		r.outsideProblem = plainFailureNext("HOPS couldn't read whether it has already copied in the pictures from other sites that its data may hold", err,
			"So it didn't try, and nothing was changed. It looks again when HOPS next starts; "+plainerr.IfItKeepsHappening+".")
		return
	}
	event, attempt := "", 1
	restored := r.backupManager != nil && r.backupManager.RestoreAppliedThisStart()
	if restoreAppliedOverride != nil {
		restored = restoreAppliedOverride()
	}
	// The upgrade's safety backup couldn't be made (Task 199 review 1, I1): this start changes no data.
	// The marker stays as it is, so the first start whose backup is made runs the pass; the upgrade's
	// notice says so.
	if (restored || state != database.OutsidePicturesDone) && r.backupManager != nil && r.backupManager.UpgradeBackupFailed() {
		slog.Warn("outside pictures: the one-time copy waits, as the safety backup before the upgrade couldn't be made", "component", "pictures")
		r.outsideHeld = true
		return
	}
	switch {
	case restored || state == database.OutsidePicturesRestore:
		event = eventRestore
	case state == "":
		event = eventUpgrade
	case strings.HasPrefix(state, triedOnce):
		event, attempt = strings.TrimPrefix(state, triedOnce), 2
	case strings.HasPrefix(state, triedTwice):
		r.outsideGivenUp()
		return
	default:
		return // done: never again by itself
	}
	_, err = r.runStoredPass(event, true, nil, attempt)
	if err == nil {
		return
	}
	slog.Error("outside pictures: the one-time copy couldn't finish", "component", "pictures", "event", event, "attempt", attempt, "error", err)
	var nr errTryNotRecorded
	if errors.As(err, &nr) {
		lead := plainFailureNext("When HOPS started it couldn't get ready to copy in the pictures from other sites that its data holds", nr.err,
			"So it didn't try, and nothing was changed.")
		// A restore whose own mark couldn't be written either: the restored data's marker may say done (or
		// that HOPS gave up), so the next start may not try (review 2, N1 b). Only a first try owes a re-run.
		if event == eventRestore && state != database.OutsidePicturesRestore && !strings.HasPrefix(state, triedOnce) {
			r.outsideProblem = lead + " As this was a restore, HOPS may not try again by itself. To remove those pictures without fetching anything: on Settings › Database, click Check database, then Remove them."
			return
		}
		r.outsideProblem = lead + " It tries when HOPS next starts; " + plainerr.IfItKeepsHappening + "."
		return
	}
	undo := ""
	var we passWriteError
	if errors.As(err, &we) {
		undo = we.undo
	}
	lead := plainFailureNext("When HOPS started it couldn't finish copying in the pictures from other sites that its data holds", err, whatChanged(undo))
	if attempt > 1 {
		r.outsideProblem = lead + " This was its second try." + outsideGivesUp
		return
	}
	r.outsideProblem = lead + outsideTriesOnceMore
}

// outsideGivenUp is the start after the second try that couldn't finish (F1): HOPS never fetches again by
// itself, but it looks (without fetching) at what is still stored. None left (changed by hand, or Remove
// them whose mark failed): done, and nothing to say, unless that can't be noted. Some left: counted.
func (r *Router) outsideGivenUp() {
	_, n, err := r.findOutsideCount()
	switch {
	case err != nil:
		slog.Error("outside pictures: couldn't count the pictures from other sites still stored", "component", "pictures", "error", err)
		r.outsideProblem = plainFailureNext("HOPS couldn't finish copying in the pictures from other sites that its data holds, twice, and now couldn't count how many are still stored", err,
			strings.TrimSpace(outsideGivesUp))
	case n == 0:
		if err := markOutsideDone(r.db); err != nil {
			slog.Error("outside pictures: none left, but couldn't mark the one-time copy done", "component", "pictures", "error", err)
			r.outsideProblem = plainFailureNext("No pictures from other sites are stored any more, but HOPS couldn't note that its one-time copy is finished", err,
				"It looks again when HOPS next starts; "+plainerr.IfItKeepsHappening+".")
		}
	default:
		still := "1 picture is still stored as it was."
		if n > 1 {
			still = counted.Text(n) + " pictures are still stored as they were."
		}
		r.outsideProblem = "HOPS couldn't finish copying in the pictures from other sites that its data holds, twice, so " + still + outsideGivesUp
	}
}

// importPictures is what an import's pass did, for its result and its record.
type importPictures struct {
	copy  copyResult
	lines []string
}

// importOutsidePictures is the pass inside an import, over the dashboards actually imported (after
// icon matching), within budget (the reply time allows): each outside picture is copied in once or
// removed from them before they are saved. The record is written with the import (importRecordAfter).
func (r *Router) importOutsidePictures(ctx context.Context, imported []configdoc.Obj, budget time.Duration) importPictures {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	f := newOutsideFound()
	findOutsideInDoc(configdoc.Obj{"dashboards": dashes}, f)
	if f.count() == 0 {
		return importPictures{copy: copyResult{change: newPictureChange()}}
	}
	m := copyMode{fetch: true, bgBudget: budget, iconBudget: budget, shared: true}
	if budget <= 0 {
		m.noTime = noReplyTime
	}
	c := r.copyOutside(ctx, f, m)
	for _, d := range imported {
		changeDashboard(d, c.change)
	}
	return importPictures{copy: c, lines: removedLines(c.rows)}
}

// removedLines are an import result's lines for the pictures it removed (bounded: 20 lines).
func removedLines(rows []removedPicture) []string {
	const maxLines = 20
	var lines []string
	for i, row := range rows {
		if i == maxLines {
			lines = append(lines, fmt.Sprintf("And %s: Settings › Database › Removed pictures lists every one.",
				counted.Words(len(rows)-maxLines, "more picture HOPS couldn't copy in was removed", "more pictures HOPS couldn't copy in were removed")))
			break
		}
		var places []string
		seen := map[string]bool{}
		add := func(kind, name string) {
			p := fmt.Sprintf("%s %q", kind, trunc(name, 80))
			if !seen[p] {
				seen[p] = true
				places = append(places, p)
			}
		}
		for _, u := range row.Icons {
			add(u.Kind, u.Name)
		}
		for _, u := range row.Bgs {
			add(u.Kind, u.Name)
		}
		if len(places) > 5 {
			places = append(places[:5], counted.Text(len(places)-5)+" more")
		}
		what, now := "The icon of", "it shows HOPS's plain icon now"
		if row.Picture == "background" {
			what, now = "The background of", "it shows what's behind it now"
		}
		lines = append(lines, fmt.Sprintf("%s %s (%s) was removed: %s. %s; see Settings › Database › Removed pictures.",
			what, joinNames(places), trunc(row.Address, 100), strings.TrimSuffix(row.Why, "."), capitalize(now)))
	}
	return lines
}

// importOutsideCounts is how many pictures of each kind the preview says HOPS will try to copy in.
func importOutsideCounts(imported []configdoc.Obj) (backgrounds, icons int) {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	f := newOutsideFound()
	findOutsideInDoc(configdoc.Obj{"dashboards": dashes}, f)
	for a := range f.Icons {
		if _, ok := builtInIconFor(a); !ok {
			icons++
		}
	}
	return len(f.Backgrounds), icons
}
