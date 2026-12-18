package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
)

// The listing's lines as typed facts (design §5.3; phase 2.4, controller's ruling NC1, 2026-11-29): each Change
// is one upgrade_changes row of its notice, every field in a column of its own, worded by HOPS's code (WordsFor)
// each time it is shown, so a wording fix (or, later, another language) reaches a listing already stored.
// Never a stored sentence, never JSON.
//
// A value (Old, New) is kept as text in one canonical, language-free form, with its kind beside it
// (ValueKinds), and read back to what it was: text as it was; a number as its digits; yes/no as true or false;
// a most-per-page or size pair as its two numbers ("2,-": "-" for none); a picture kept inside the data as its
// size in bytes; any other group (for HOPS's log only) as its log text. Each kind's form is a CHECK, so a
// value that isn't in it is refused, never read as something else.

// shownValue is a group read back as its Details text.
type shownValue struct{ kind, text string }

// maxValueRunes bounds a stored text value; a longer one keeps its start and ends in "…", and its line says so.
const maxValueRunes = 1000

// storedValue is v as upgrade_changes keeps it: its text and kind (both nil for none), and whether it was cut.
func storedValue(v any) (text, kind any, cut bool) {
	v = fact(v) // a picture kept inside the data: its mark, never its bytes
	switch t := v.(type) {
	case nil:
		return nil, nil, false
	case string:
		if r := []rune(t); len(r) > maxValueRunes {
			return string(r[:maxValueRunes-1]) + "…", valueKindText, true
		}
		return t, valueKindText, false
	case bool:
		return strconv.FormatBool(t), valueKindYesNo, false
	case int:
		return strconv.Itoa(t), valueKindNumber, false
	case int64:
		return strconv.FormatInt(t, 10), valueKindNumber, false
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64), valueKindNumber, false
	case DataPictureMark:
		return strconv.Itoa(t.Bytes), valueKindPictureData, false
	case shownValue:
		return t.text, t.kind, false
	case map[string]any:
		if k, a, b, ok := pairOf(t); ok {
			return pairNumber(t[a]) + "," + pairNumber(t[b]), k, false
		}
	}
	return detailValue(v), valueKindGroup, false
}

// The two pairs a value can be: a most-per-page (cols, rows) and a width and height (w, h).
var pairKeys = map[string][2]string{valueKindPerPage: {"cols", "rows"}, valueKindSize: {"w", "h"}}

// pairOf: m is one of the pairs, each part a number or none.
func pairOf(m map[string]any) (kind, a, b string, ok bool) {
	for k, keys := range pairKeys {
		if len(m) != 2 {
			break
		}
		_, hasA := m[keys[0]]
		_, hasB := m[keys[1]]
		if hasA && hasB && pairPart(m[keys[0]]) && pairPart(m[keys[1]]) {
			return k, keys[0], keys[1], true
		}
	}
	return "", "", "", false
}

func pairPart(v any) bool {
	switch v.(type) {
	case nil, int, int64, float64:
		return true
	}
	return false
}

func pairNumber(v any) string {
	switch t := v.(type) {
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	}
	return "-"
}

// readValue is a stored value as a Change holds it. A value not in its kind's form is a failure, never a guess.
func readValue(text, kind sql.NullString) (any, error) {
	if !kind.Valid {
		return nil, nil
	}
	bad := fmt.Errorf("a %s value HOPS can't read: %q", kind.String, text.String)
	switch kind.String {
	case valueKindText:
		return text.String, nil
	case valueKindYesNo:
		switch text.String {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, bad
	case valueKindNumber:
		f, err := strconv.ParseFloat(text.String, 64)
		if err != nil {
			return nil, bad
		}
		return f, nil
	case valueKindPictureData:
		n, err := strconv.Atoi(text.String)
		if err != nil {
			return nil, bad
		}
		return DataPictureMark{Bytes: n}, nil
	case valueKindPerPage, valueKindSize:
		a, b, ok := strings.Cut(text.String, ",")
		keys := pairKeys[kind.String]
		pa, okA := pairRead(a)
		pb, okB := pairRead(b)
		if !ok || !okA || !okB {
			return nil, bad
		}
		return map[string]any{keys[0]: pa, keys[1]: pb}, nil
	case valueKindGroup:
		return shownValue{kind: valueKindGroup, text: text.String}, nil
	}
	return nil, fmt.Errorf("a value of a kind HOPS doesn't know: %q", kind.String)
}

func pairRead(s string) (any, bool) {
	if s == "-" {
		return nil, true
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// valueChecks are the CHECKs that hold each kind of value to its form, for old_ and new_ (upgrade_changes).
func valueChecks(name string) []Check {
	v, k := name+"_value", name+"_kind"
	number := func(col string) string {
		return col + " GLOB '*[0-9]*' AND " + col + " NOT GLOB '*[^0-9.eE+-]*'"
	}
	return []Check{
		{name + "_value and " + name + "_kind set together", "(" + v + " IS NULL) = (" + k + " IS NULL)"},
		{"a yes/no " + name + "_value is true or false", k + " IS NOT '" + valueKindYesNo + "' OR " + v + " IN ('true', 'false')"},
		{"a number " + name + "_value is a number", k + " IS NOT '" + valueKindNumber + "' OR (" + number(v) + ")"},
		{"a picture-data " + name + "_value is a size in bytes", k + " IS NOT '" + valueKindPictureData + "' OR (" + v +
			" GLOB '[0-9]*' AND " + v + " NOT GLOB '*[^0-9]*')"},
		{"a pair " + name + "_value is 2 numbers or -, with a comma", k + " NOT IN ('" + valueKindPerPage + "', '" +
			valueKindSize + "') OR (" + v + " GLOB '?*,?*' AND " + v + " NOT GLOB '*[^0-9.eE+,-]*' AND " + v +
			" NOT GLOB '*,*,*')"},
	}
}

// writeChanges adds changes to notice id's listing, numbered from seq.
func writeChanges(ctx context.Context, q querier, id int64, seq int, changes []Change) error {
	for i, c := range changes {
		ov, ok, oCut := storedValue(c.Old)
		nv, nk, nCut := storedValue(c.New)
		if _, err := q.ExecContext(ctx, `INSERT INTO upgrade_changes (notice_id, seq, kind, place_kind, place_id, place_name,
  place_dashboard, place_tab, place_folder, place_part, field, reason, shows_now, old_value, old_kind, new_value, new_kind,
  count, detail, shortened, about_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, seq+i, c.Kind,
			nullText(c.Place.Kind), nullText(c.ID), nullText(c.Place.Name), nullText(c.Place.Dashboard),
			nullText(c.Place.Tab), nullText(c.Place.Folder), nullText(c.Place.Part), nullText(c.Field), nullText(c.Reason),
			nullText(c.ShowsNow),
			ov, ok, nv, nk, nullCount(c.Count), nullText(c.Cause), boolInt(c.Shortened || oCut || nCut), nullMoment(c.At)); err != nil {
			return failure(noticeFailed, "adding the upgrade's list", err)
		}
		for j, m := range c.Moved {
			kind, err := movedKind(m.Kind)
			if err != nil {
				return failure(noticeFailed, "adding the upgrade's list", err)
			}
			if _, err := q.ExecContext(ctx, `INSERT INTO upgrade_change_moved (notice_id, seq, position, item_id, name, kind, x, y)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, seq+i, j, nullText(m.ID), m.Name, kind, m.X, m.Y); err != nil {
				return failure(noticeFailed, "adding the upgrade's list", err)
			}
		}
	}
	return nil
}

// replaceChanges is notice id's listing, replaced whole by changes (a notice raised again gives its latest list).
func replaceChanges(ctx context.Context, q querier, id int64, changes []Change) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM upgrade_changes WHERE notice_id = ?`, id); err != nil {
		return failure(noticeFailed, "replacing the upgrade's list", err)
	}
	return writeChanges(ctx, q, id, 0, changes)
}

// raiseListing raises the notice kind (subject) with changes as its list, inside q, and answers its id.
func raiseListing(ctx context.Context, q querier, kind, subject string, at int64, changes []Change) (int64, error) {
	if err := raiseNotice(ctx, q, NewNotice{Kind: kind, Subject: subject, At: at}); err != nil {
		return 0, err
	}
	var id int64
	if err := q.QueryRowContext(ctx, `SELECT id FROM notices WHERE kind = ? AND subject IS ?`, kind,
		nullText(subject)).Scan(&id); err != nil {
		return 0, failure(noticeFailed, "reading the "+kind+" notice", err)
	}
	return id, replaceChanges(ctx, q, id, changes)
}

// readChanges is every stored listing line, by notice, in order, each with the release its notice's data came from
// (Release, from the report's one ItemUpgradedFrom fact: review L1). A line HOPS can't read back is a failure, never a
// gap (R2).
func readChanges(ctx context.Context, q querier) (map[int64][]Change, error) {
	moved, err := readMoved(ctx, q)
	if err != nil {
		return nil, err
	}
	from := map[int64]string{}
	err = eachRow(ctx, q, `SELECT notice_id, subject FROM notice_items WHERE kind = ?`, func(s scanner) error {
		var id int64
		var r string
		if err := s.Scan(&id, &r); err != nil {
			return err
		}
		from[id] = r
		return nil
	}, ItemUpgradedFrom)
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the release the upgrade came from", err)
	}
	rows, err := q.QueryContext(ctx, `SELECT notice_id, seq, kind, coalesce(place_kind, ''), coalesce(place_id, ''),
  coalesce(place_name, ''), coalesce(place_dashboard, ''), coalesce(place_tab, ''), coalesce(place_folder, ''),
  coalesce(place_part, ''), coalesce(field, ''), coalesce(reason, ''), coalesce(shows_now, ''), old_value, old_kind, new_value, new_kind,
  coalesce(count, 0), coalesce(detail, ''), shortened, coalesce(about_at, 0) FROM upgrade_changes ORDER BY notice_id, seq`)
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the upgrade's lists", err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	out := map[int64][]Change{}
	for rows.Next() {
		var id, seq int64
		var c Change
		var short int
		var ov, ok, nv, nk sql.NullString
		if err := rows.Scan(&id, &seq, &c.Kind, &c.Place.Kind, &c.ID, &c.Place.Name, &c.Place.Dashboard, &c.Place.Tab,
			&c.Place.Folder, &c.Place.Part, &c.Field, &c.Reason, &c.ShowsNow, &ov, &ok, &nv, &nk, &c.Count, &c.Cause, &short, &c.At); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		c.Shortened = short == 1
		if c.Old, err = readValue(ov, ok); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		if c.New, err = readValue(nv, nk); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		c.Moved = moved[[2]int64{id, seq}]
		c.Release = from[id]
		out[id] = append(out[id], c)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(noticeReadFailed, "reading the upgrade's lists", err)
	}
	return out, nil
}

// readMoved is what each listing line says was moved to make room (upgrade_change_moved), by notice and line.
func readMoved(ctx context.Context, q querier) (map[[2]int64][]MovedItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT notice_id, seq, coalesce(item_id, ''), name, kind, x, y FROM upgrade_change_moved
  ORDER BY notice_id, seq, position`)
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the upgrade's lists", err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	out := map[[2]int64][]MovedItem{}
	for rows.Next() {
		var id, seq int64
		var m MovedItem
		if err := rows.Scan(&id, &seq, &m.ID, &m.Name, &m.Kind, &m.X, &m.Y); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		out[[2]int64{id, seq}] = append(out[[2]int64{id, seq}], m)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(noticeReadFailed, "reading the upgrade's lists", err)
	}
	return out, nil
}

// upgradeDetail is the technical side (for HOPS's log) of the kinds about an old file: its whole path and the cause.
func upgradeDetail(c Change) (string, bool) {
	switch c.Kind {
	case ChangeOldFileNotRemoved, ChangeCopyUnchecked, ChangeSpaceNotGivenBack, ChangeCopyNotRemoved, ChangeBackupNotCleaned:
		return strings.Trim(textOf(c.Old)+": "+c.Cause, ": "), true
	case ChangeSettingsAtDefault:
		// The line's own counts (b4w B6): Old is only the mark that picks its words (another line names a setting), never
		// a setting's old value, and New is a count, never a new value ("was true, now 2" read as both).
		return fmt.Sprintf("%d at a default that hasn't changed, %d set by the admin and kept", c.Count, numberOf(c.New)), true
	}
	return "", false
}

// movedKind is a moved thing's kind as stored: one of ItemKinds (configdoc.ItemKindOf). Any other kind is a fault in
// HOPS, refused, never guessed as a tile (review 3.6c list fixes, M3).
func movedKind(k string) (string, error) {
	if slices.Contains(ItemKinds, k) {
		return k, nil
	}
	return "", fmt.Errorf("%w: a moved item's kind %q is not one HOPS names", errFaultInHOPS, k)
}

// listedLineLog is the log message of a line of a list of what changed (logListed).
const listedLineLog = "a line of a list of what changed"

// The lists of what changed, by their names in HOPS's log (plain words: R29; review r22, R22-6).
const (
	upgradeListName = "the upgrade's list"
	restoreListName = "the restore's list"
	tidyUpListName  = "the tidy-up list"
)

// logListed writes each line of a list of what changed to HOPS's log, once, when what it tells of has happened (the
// upgrade's after its commit, the tidy-up's after it tidied, a restore's once the restored data is in place:
// ApplyRestore): its words, and its technical side (the inner reference, the field, the values, the cause), which the
// screen doesn't show (owner, 2026-12-08: "lets drop the technical details - they add no value to admin"; fix round
// 22). component is "upgrade", "restore" or "tidy-up"; list is the list's name in plain words (upgradeListName,
// restoreListName, tidyUpListName; review r22, R22-6).
func logListed(component, list string, changes []Change) {
	for _, c := range changes {
		slog.Info(listedLineLog, "component", component, "list", list, "line", c.Words(), "detail", c.Detail())
	}
}

// readListing is the stored list of the notice of kind and subject (none: nil), each fact as written.
func readListing(ctx context.Context, q querier, kind, subject string) ([]Change, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM notices WHERE kind = ? AND subject IS ?`, kind, nullText(subject)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the "+kind+" notice", err)
	}
	all, err := readChanges(ctx, q)
	if err != nil {
		return nil, err
	}
	return all[id], nil
}
