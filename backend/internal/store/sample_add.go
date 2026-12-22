package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// The 3.2 Sample once (R3.6c fix round 2; owner, 2026-12-09: always "Sample 3.2" and "Admin tools 3.2", the next free
// name when one is taken, said in one line), on the tables:
//   - The upgrade of a released form (HOPS 2, 3.0, 3.1: none had the 3.2 Sample) records onceSampleDue in its own
//     transaction, from the old data, the one moment HOPS can tell. A new install's tables are seeded with it and have
//     no upgrade, so nothing is due.
//   - AddSampleIfDue, at every start after the upgrade, adds the Sample and Admin tools dashboards when they are due
//     and not yet added, in a transaction of their own with onceSampleAdded and the sample-added notice: all or
//     nothing. It runs apart from the upgrade's transaction so that a Sample that can't be added never stops HOPS
//     from using the converted data (as the old add); its failure is shown for the run, and the next start tries
//     again. Once added, it never comes back: a Sample the admin deleted stays deleted.
//   - Once means once per HOPS (Task 5.B1b, S9): a restore carries the record that it was added into the restored
//     data (carry.go), so a restored older backup, converted the same way, doesn't bring it back.
const (
	onceSampleDue   = "sample-3.2-due"
	onceSampleAdded = "sample-3.2-added"
)

// The facts of the sample-added notice's list (its words name them, Inline) and of a report's: each added dashboard by
// its name, which of the two it is (the tour, or Admin tools: only the signed-in admin sees it), and whether its usual
// name or address was taken (so it carries the next free name, "Sample 3.2 (2)").
const (
	itemSampleDashboard   = "sample-dashboard"
	itemSampleRenamed     = "sample-dashboard-renamed"
	itemAdminTools        = "admin-tools-dashboard"
	itemAdminToolsRenamed = "admin-tools-dashboard-renamed"
)

// sampleItemKinds are the facts above: a report says them all in one line (sampleAddedLine).
var sampleItemKinds = map[string]bool{itemSampleDashboard: true, itemSampleRenamed: true, itemAdminTools: true,
	itemAdminToolsRenamed: true}

// sampleAddFailed: the add couldn't be done; nothing was added. (The page's notice adds when HOPS tries again.)
const sampleAddFailed = "HOPS couldn't add its Sample dashboards; your own dashboards are unchanged"

// markSampleDue records, inside the upgrade's transaction, that the released data being upgraded needs the 3.2 Sample.
func markSampleDue(ctx context.Context, q querier, now int64) error {
	_, err := MarkDoneOnce(ctx, q, onceSampleDue, now)
	return err
}

// AddSampleIfDue adds the 3.2 Sample's dashboards to db (whose data folder is dataDir) when an upgrade made them
// due and they weren't added yet, at now, and answers their names (none: nothing was due). An error: nothing was
// added, and the next start tries again.
func AddSampleIfDue(ctx context.Context, db *sql.DB, dataDir string, now int64) ([]string, error) {
	var names []string
	pics := NewPictures(filepath.Join(dataDir, newPicturesDir))
	err := pics.withPicturesAs(ctx, db, sampleAddFailed, "adding the Sample", func(tx *sql.Tx, add *Adder) error {
		var err error
		names, err = addSampleTx(ctx, tx, add, now)
		return err
	})
	if err != nil {
		// The add's own words, whatever step failed (a save's "reload the page" would be wrong here); the cause
		// stays in the chain (plainerr names it) and in Details.
		var f *Failure
		if errors.As(err, &f) && f.What == sampleAddFailed {
			return nil, err
		}
		return nil, &Failure{What: sampleAddFailed, Technical: "adding the Sample: " + technicalOf(err), Err: err}
	}
	return names, nil
}

func addSampleTx(ctx context.Context, tx *sql.Tx, add *Adder, now int64) ([]string, error) {
	_, due, err := DoneOnce(ctx, tx, onceSampleDue)
	if err != nil || !due {
		return nil, err
	}
	if _, added, err := DoneOnce(ctx, tx, onceSampleAdded); err != nil || added {
		return nil, err
	}
	items, names, err := putSampleTx(ctx, tx, add, 0)
	if err != nil {
		return nil, err
	}
	if _, err := MarkDoneOnce(ctx, tx, onceSampleAdded, now); err != nil {
		return nil, err
	}
	// Lines of the upgrade's (or the restore's) report (round 29: one report); a notice of its own only when there is none.
	if err := raiseOrReport(ctx, tx, items, NewNotice{Kind: "sample-added", At: now, Items: items}); err != nil {
		return nil, err
	}
	return names, nil
}

// readSampleAdded reads from today's data whether this HOPS has had the 3.2 Sample: added by an upgrade, or there from
// the start (a new install has no upgrade, so it was never due). Not when it is due and still to be added.
func readSampleAdded(ctx context.Context, live querier) (groupData, error) {
	at, added, err := DoneOnce(ctx, live, onceSampleAdded)
	if err != nil {
		return nil, err
	}
	_, due, err := DoneOnce(ctx, live, onceSampleDue)
	if err != nil {
		return nil, err
	}
	d := groupData{}
	if added || !due {
		d["once_done"] = &tableData{table: "once_done", rows: [][]any{{at}}}
	}
	return d, nil
}

// writeSampleAdded records in the staged data that this HOPS has had the Sample, so its first start doesn't add it.
func writeSampleAdded(ctx context.Context, staged querier, d groupData, now int64) error {
	td := d["once_done"]
	if td == nil {
		return nil
	}
	at, _ := td.rows[0][0].(int64)
	if at <= 0 {
		at = now // there from the start: no moment was recorded
	}
	_, err := MarkDoneOnce(ctx, staged, onceSampleAdded, at)
	return err
}

// putSampleTx puts the 3.2 Sample's dashboards (Sample 3.2 and Admin tools 3.2) after the stored ones inside tx, by the
// name clash rule, and answers the facts for their notice line and their names. Every one is put back at a revision
// above floor (the highest revision a page may hold of a dashboard it replaces; 0 when none is replaced). The one way
// they are added: the upgrade's one-time add, a fresh install's first start (through it), and a factory reset.
func putSampleTx(ctx context.Context, tx *sql.Tx, add *Adder, floor int64) ([]NoticeItem, []string, error) {
	sample, err := sampleplace.SampleDoc()
	if err != nil {
		return nil, nil, failure(sampleAddFailed, "reading the built-in Sample", err)
	}
	taken, position, err := sampleTaken(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	shipped := map[string]bool{}
	for _, x := range sample["dashboards"].([]any) {
		if d, ok := x.(map[string]any); ok {
			n, _ := d["name"].(string)
			p, _ := d["path"].(string)
			shipped[n+"\x00"+p] = true
		}
	}
	placed, names, err := sampleplace.PlaceSample(sample, taken)
	if err != nil {
		return nil, nil, failure(sampleAddFailed, "placing the Sample beside your dashboards", err)
	}
	sample["dashboards"] = placed
	conv, err := ConvertAny(sample, add, noOldPictures{})
	if err != nil {
		return nil, nil, err
	}
	if len(conv.Changes) > 0 {
		// HOPS's own Sample converts with nothing to say (TestSampleConvertsWithNothingListed): anything else is a
		// fault in this build, never added half-said.
		return nil, nil, failure(sampleAddFailed, "converting the built-in Sample", fmt.Errorf("it listed %d changes, the first: %s",
			len(conv.Changes), conv.Changes[0].Words()))
	}
	var items []NoticeItem
	for i, d := range conv.Dashboards {
		d.Position = position + 1 + i
		d.Revision = max(d.Revision, floor+1)
		if _, err := saveConverted(ctx, tx, d); err != nil {
			return nil, nil, err
		}
		kind := sampleItemKind(d.AdminOnly, !shipped[d.Name+"\x00"+d.Path])
		items = append(items, NoticeItem{Subject: d.Name, Kind: kind})
	}
	return items, names, nil
}

// sampleTaken is what the stored dashboards hold that the Sample must not repeat, and their highest position.
func sampleTaken(ctx context.Context, q querier) (*sampleplace.SampleTaken, int, error) {
	taken := sampleplace.NewSampleTaken()
	position := -1
	rows, err := q.QueryContext(ctx, `SELECT name, path, position FROM dashboards`)
	if err != nil {
		return nil, 0, failure(sampleAddFailed, "reading your dashboards", err)
	}
	for rows.Next() {
		var name, path string
		var pos int
		if err := rows.Scan(&name, &path, &pos); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return nil, 0, failure(sampleAddFailed, "reading your dashboards", err)
		}
		taken.AddDashboard(name, path)
		position = max(position, pos)
	}
	_ = rows.Close() // read-only; an error reading is returned by rows.Err below
	if err := rows.Err(); err != nil {
		return nil, 0, failure(sampleAddFailed, "reading your dashboards", err)
	}
	ids, err := q.QueryContext(ctx, `SELECT id FROM dashboards UNION ALL SELECT id FROM tabs UNION ALL SELECT id FROM items`)
	if err != nil {
		return nil, 0, failure(sampleAddFailed, "reading your dashboards' ids", err)
	}
	defer func() { _ = ids.Close() }() // read-only; an error reading is returned by ids.Err below
	for ids.Next() {
		var id string
		if err := ids.Scan(&id); err != nil {
			return nil, 0, failure(sampleAddFailed, "reading your dashboards' ids", err)
		}
		taken.IDs[id] = true
	}
	if err := ids.Err(); err != nil {
		return nil, 0, failure(sampleAddFailed, "reading your dashboards' ids", err)
	}
	return taken, position, nil
}

// noOldPictures: the Sample's pictures are all HOPS's own (built-in icons and backgrounds), so it has no old picture
// files; a reference to one would be listed by the conversion, which fails the add (above), never quietly.
type noOldPictures struct{}

func (noOldPictures) Picture(string, string) (OldPicture, bool, error) {
	return OldPicture{}, false, nil
}

// sampleItemKind is the fact for an added dashboard: Admin tools (only the signed-in admin sees it) or the tour, and
// whether it was renamed.
func sampleItemKind(adminOnly, renamed bool) string {
	switch {
	case adminOnly && renamed:
		return itemAdminToolsRenamed
	case adminOnly:
		return itemAdminTools
	case renamed:
		return itemSampleRenamed
	}
	return itemSampleDashboard
}

// renamedSuffix is what the clash rule (sampleplace.PlaceSample) puts after a taken name: " (2)", " (3)" …
var renamedSuffix = regexp.MustCompile(` \(\d+\)$`)

// sampleAdded is items (the sample facts among them) as the shared sentence names them.
func sampleAdded(items []NoticeItem) []sampleplace.AddedDashboard {
	var out []sampleplace.AddedDashboard
	for _, it := range items {
		if !sampleItemKinds[it.Kind] {
			continue
		}
		a := sampleplace.AddedDashboard{Name: it.Subject, Usual: it.Subject,
			AdminOnly: it.Kind == itemAdminTools || it.Kind == itemAdminToolsRenamed}
		if it.Kind == itemSampleRenamed || it.Kind == itemAdminToolsRenamed {
			a.Usual = renamedSuffix.ReplaceAllString(it.Subject, "")
		}
		out = append(out, a)
	}
	return out
}

// sampleAddedLine is a report's one line for the dashboards added (owner, 2026-12-09: one line, in one sentence).
func sampleAddedLine(items []NoticeItem) string {
	return "Dashboards: HOPS added " + sampleplace.SampleAddedWords(sampleAdded(items), "")
}

// sampleAddedWords: the sample-added notice, when there is no report to say it in (Inline: its list is its words).
func sampleAddedWords(n ShownNotice) string {
	return "HOPS added " + sampleplace.SampleAddedWords(sampleAdded(n.Items), inBrackets(n.When))
}

// sampleLinesAsOne makes a report's sample facts one line (sampleAddedLine), where the first of them was.
func sampleLinesAsOne(items []NoticeItem) []NoticeItem {
	var facts []NoticeItem
	for _, it := range items {
		if sampleItemKinds[it.Kind] {
			facts = append(facts, it)
		}
	}
	if len(facts) < 2 {
		return items // none, or one: worded by its kind
	}
	out := items[:0:0]
	said := false
	for _, it := range items {
		if !sampleItemKinds[it.Kind] {
			out = append(out, it)
		} else if !said {
			it.Words, said = sampleAddedLine(facts), true
			out = append(out, it)
		}
	}
	return out
}

// andList is "a", "a and b", "a, b and c".
func andList(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}
