package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The 3.2 Sample once (CHANGELOG 3.2 "A new Sample": "An upgrade adds both once, beside your own (as Sample 3.2 and
// Admin tools 3.2 if those names are taken)"; R3.6c fix round 2). The old storage's one-time add
// (database.AddSampleOnce) on the new tables:
//   - The upgrade of a released form (HOPS 2, 3.0, 3.1: none had the 3.2 Sample) records onceSampleDue in its own
//     transaction, from the old data, the one moment HOPS can tell. A 3.2 build's data already has it (a fresh install
//     is seeded with it, and a 3.2 build added it once at its first start), so nothing is due; a new install's tables
//     have no upgrade, so nothing is due either.
//   - AddSampleIfDue, at every start after the upgrade, adds the Sample and Admin tools dashboards when they are due
//     and not yet added, in a transaction of their own with onceSampleAdded and the sample-added notice: all or
//     nothing. It runs apart from the upgrade's transaction so that a Sample that can't be added never stops HOPS
//     from using the converted data (as the old add); its failure is shown for the run, and the next start tries
//     again. Once added, it never comes back: a Sample the admin deleted stays deleted.
//   - A restored older backup is converted the same way, so its first start adds the Sample (USER_GUIDE, The Sample).
const (
	onceSampleDue   = "sample-3.2-due"
	onceSampleAdded = "sample-3.2-added"
)

// The facts of the sample-added notice's list (its words name them, Inline): each added dashboard by its name, and
// whether its usual name or address was taken (so it carries "3.2").
const (
	itemSampleDashboard = "sample-dashboard"
	itemSampleRenamed   = "sample-dashboard-renamed"
)

// sampleAddFailed: the add couldn't be done; nothing was added. (The page's notice adds when HOPS tries again.)
const sampleAddFailed = "HOPS couldn't add its Sample dashboards; your own dashboards are unchanged"

// markSampleDue records, inside the upgrade's transaction, that data of form needs the 3.2 Sample.
func markSampleDue(ctx context.Context, q querier, form OldForm, now int64) error {
	if form == OldHOPS32Dev {
		return nil // a 3.2 build's data has it already
	}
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
	sample, err := database.SampleDoc()
	if err != nil {
		return nil, failure(sampleAddFailed, "reading the built-in Sample", err)
	}
	taken, position, err := sampleTaken(ctx, tx)
	if err != nil {
		return nil, err
	}
	shipped := map[string]bool{}
	for _, x := range sample["dashboards"].([]any) {
		if d, ok := x.(map[string]any); ok {
			n, _ := d["name"].(string)
			p, _ := d["path"].(string)
			shipped[n+"\x00"+p] = true
		}
	}
	placed, names, err := database.PlaceSample(sample, taken)
	if err != nil {
		return nil, failure(sampleAddFailed, "placing the Sample beside your dashboards", err)
	}
	sample["dashboards"] = placed
	conv, err := ConvertAny(sample, add, noOldPictures{})
	if err != nil {
		return nil, err
	}
	if len(conv.Changes) > 0 {
		// HOPS's own Sample converts with nothing to say (TestSampleConvertsWithNothingListed): anything else is a
		// fault in this build, never added half-said.
		return nil, failure(sampleAddFailed, "converting the built-in Sample", fmt.Errorf("it listed %d changes, the first: %s",
			len(conv.Changes), conv.Changes[0].Words()))
	}
	var items []NoticeItem
	for i, d := range conv.Dashboards {
		d.Position = position + 1 + i
		if _, err := saveConverted(ctx, tx, d); err != nil {
			return nil, err
		}
		kind := itemSampleRenamed
		if shipped[d.Name+"\x00"+d.Path] {
			kind = itemSampleDashboard
		}
		items = append(items, NoticeItem{Subject: d.Name, Kind: kind})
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

// sampleTaken is what the stored dashboards hold that the Sample must not repeat, and their highest position.
func sampleTaken(ctx context.Context, q querier) (*database.SampleTaken, int, error) {
	taken := database.NewSampleTaken()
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

// sampleAddedWords: the sample-added notice (Inline: its list is its words).
func sampleAddedWords(n ShownNotice) string {
	var quoted, renamed []string
	for _, it := range n.Items {
		quoted = append(quoted, `"`+it.Subject+`"`)
		if it.Kind == itemSampleRenamed {
			renamed = append(renamed, `"`+it.Subject+`"`)
		}
	}
	w := "HOPS 3.2 added " + countOf(len(n.Items), "dashboard") + " that show what's new" + inBrackets(n.When)
	if len(quoted) > 0 {
		w += ": " + andList(quoted)
	}
	w += ". "
	switch len(renamed) {
	case 0:
	case 1:
		w += renamed[0] + ` has "3.2" in its name because you already had a dashboard with its name or address. `
	default:
		w += andList(renamed) + ` have "3.2" in their names because you already had dashboards with their names or addresses. `
	}
	if len(n.Items) == 1 {
		return w + "Change it or delete it on Settings › Dashboards"
	}
	return w + "Change them or delete them on Settings › Dashboards"
}

// andList is "a", "a and b", "a, b and c".
func andList(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}
