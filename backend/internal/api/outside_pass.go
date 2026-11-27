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
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Task 195: the ONE try. When old data arrives (the first start after an upgrade from data that could
// hold outside pictures, the first start after any restore, and inside every import), HOPS tries once
// to copy each outside picture in. Copied: HOPS's own copy is used. Not copied, for any reason (no
// network, the site said it isn't there, not a picture, too big, out of time): the address is removed
// from every place it is used, and the record of the pass (the list on Settings › Database › Removed
// pictures) says what was removed, why and where. HOPS never tries again by itself.
//
// All or nothing: the dashboards, the database's icons, the record and the marker are written in one
// transaction; backgrounds.json (written before it, by the lock order bgMu → iconFilesMu → a
// transaction) is put back and the copies just made are removed again if it fails. Then nothing was
// changed, a notice says so, and the pass runs at the next start: the one re-run, since nothing fetched
// was kept.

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
	run := func(picture string, addrs []string, budget time.Duration, copyOne func(context.Context, string) copyOutcome) (copyBatch, map[string]copyOutcome) {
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

// undoCopies removes the copies a pass made when its write failed (they were never used).
func (r *Router) undoCopies(c copyResult) {
	r.removeCreatedBackgrounds(c.createdBg)
	r.removeCreatedIcons(c.createdIcon)
}

// insertRemovedRecord stores one pass's record (rows bounded by maxRemovedRows) and returns its id.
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

// cloneBackgroundData copies data, so a failed pass can put it back as it was.
func cloneBackgroundData(d *BackgroundData) *BackgroundData {
	out := &BackgroundData{
		Categories: append([]BackgroundCategory(nil), d.Categories...),
		Images:     append([]BackgroundImage(nil), d.Images...),
	}
	return out
}

// passResult is what a pass over the stored data did.
type passResult struct {
	Found    int
	Copy     copyResult
	RecordID int64 // 0: nothing found, so no record
}

// findStoredOutside is every outside picture in the stored data (the dashboards, the database's icons,
// your background categories and backgrounds list).
func (r *Router) findStoredOutside() (outsideFound, error) {
	f := newOutsideFound()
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

// runStoredPass is one pass over the stored data for event: find, copy (unless fetch is false), then
// change everything in one write. only (Remove them) limits it to the pictures with those keys. A
// start's pass also marks the data done, in the same write.
func (r *Router) runStoredPass(event string, fetch bool, only map[string]bool) (passResult, error) {
	var res passResult
	f, err := r.findStoredOutside()
	if err != nil {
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
	start := event == eventUpgrade || event == eventRestore
	res.Found = f.count()
	if res.Found == 0 {
		if start {
			if err := markOutsideDone(r.db); err != nil {
				return res, fmt.Errorf("mark that the pictures from other sites have been looked for: %w", err)
			}
		}
		return res, nil
	}
	res.Copy = r.copyOutside(context.Background(), f, copyMode{fetch: fetch, bgBudget: outsideBgBudget, iconBudget: outsideIconBudget})
	id, err := r.writePass(event, res.Copy, start)
	if err != nil {
		r.undoCopies(res.Copy)
		return res, err
	}
	res.RecordID = id
	slog.Info("outside pictures: done", "component", "pictures", "event", event, "copied_icons", res.Copy.copiedIcons,
		"copied_backgrounds", res.Copy.copiedBgs, "used_builtin", res.Copy.builtIn, "removed", len(res.Copy.rows))
	for _, row := range res.Copy.rows {
		slog.Warn("outside pictures: removed a picture HOPS couldn't copy in", "picture", row.Picture, "component", "pictures", "address", row.Address, "why", row.Why)
	}
	return res, nil
}

// writePass puts the copies in place and removes the rest, everywhere, in one write, with the record
// (and the start's marker). backgrounds.json is put back if the transaction fails.
func (r *Router) writePass(event string, c copyResult, markDone bool) (id int64, err error) {
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	data, err := r.loadBackgroundData()
	if err != nil {
		return 0, fmt.Errorf("read the backgrounds list: %w", err)
	}
	before := cloneBackgroundData(data)
	bgSaved := false
	if changeBackgroundData(data, c.change) {
		if err := r.saveBackgroundData(data); err != nil {
			return 0, fmt.Errorf("change the backgrounds list: %w", err)
		}
		bgSaved = true
	}
	defer func() {
		if err != nil && bgSaved {
			if perr := r.saveBackgroundData(before); perr != nil {
				slog.Error("outside pictures: couldn't put the backgrounds list back after a failed write", "component", "pictures", "error", perr)
				err = fmt.Errorf("%w (and the backgrounds list couldn't be put back: %v)", err, perr)
			}
		}
	}()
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
	if len(c.rows) > 0 || c.copiedIcons+c.copiedBgs > 0 {
		if id, err = insertRemovedRecord(tx, time.Now().UTC(), event, "", c); err != nil {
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
	return id, nil
}

// markOutsideDone marks the data as gone through the pass, and drops the earlier copy records
// (Tasks 155–156: never released; nothing reads them any more).
func markOutsideDone(e configdoc.Execer) error {
	if _, err := e.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, ?, "+hopstime.SQLNow+")",
		database.OutsidePicturesMarker, database.OutsidePicturesDone); err != nil {
		return err
	}
	_, err := e.Exec("DELETE FROM once_markers WHERE name IN ('background-web-copy', 'icon-web-copy')")
	return err
}

// outsidePassState reads the marker: "" (none: data from before the pass), done or restore.
func outsidePassState(q configdoc.Querier) (string, error) {
	var state string
	err := q.QueryRow("SELECT state FROM once_markers WHERE name = ?", database.OutsidePicturesMarker).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return state, err
}

// outsidePicturesAtStart runs the pass when old data has arrived (NewRouter, before HOPS serves a
// page): a restore applied at this start, or a marker saying one was, or data without the marker (an
// upgrade). Otherwise nothing is fetched: never again by itself. A failure is the start-up notice
// (nothing was changed; the next start runs it again).
func (r *Router) outsidePicturesAtStart() {
	state, err := outsidePassState(r.db)
	if err != nil {
		slog.Error("outside pictures: couldn't read whether the one-time copy has run", "component", "pictures", "error", err)
		r.outsideProblem = plainFailure("HOPS couldn't read whether it has already copied in the pictures from other sites that its data may hold", err) +
			". So it didn't try, and nothing was changed. It looks again when HOPS next starts."
		return
	}
	event := ""
	switch {
	case (r.backupManager != nil && r.backupManager.RestoreAppliedThisStart()) || state == database.OutsidePicturesRestore:
		event = eventRestore
	case state == "":
		event = eventUpgrade
	default:
		return // done: never again by itself
	}
	if _, err := r.runStoredPass(event, true, nil); err != nil {
		slog.Error("outside pictures: the one-time copy couldn't finish; nothing was changed, and it runs again at the next start", "component", "pictures", "event", event, "error", err)
		r.outsideProblem = plainFailure("When HOPS started it couldn't finish copying in the pictures from other sites that its data holds", err) +
			". Nothing was changed: no picture was copied in or removed. HOPS tries once more when it next starts (Settings › Global settings › Restart HOPS); see Settings › Logs."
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
				countOf(len(rows)-maxLines, "more picture HOPS couldn't copy in was removed", "more pictures HOPS couldn't copy in were removed")))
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
			places = append(places[:5], fmt.Sprintf("%d more", len(places)-5))
		}
		what, now := "The icon of", "it shows HOPS's generic icon now"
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
