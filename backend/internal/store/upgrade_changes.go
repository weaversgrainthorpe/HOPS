package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// The listing's lines as typed facts (design §5.3; phase 2.4, controller's ruling NC1, 2026-11-29): each Change
// is one upgrade_changes row of its notice, every field in a column of its own, worded by HOPS's code (WordsFor)
// each time it is shown, so a wording fix reaches a listing already stored. Never a stored sentence, never JSON.
//
// A value (Old, New) is kept as the text it was shown as, with its kind beside it (ValueKinds): text, a number
// and yes/no read back as they were; a most-per-page or size pair reads back as its words; any other group as
// its Details text. Both are only ever shown, never computed with.

// shownValue is a value read back as the text it was shown as (a pair of numbers as its words, a group as its
// Details text).
type shownValue struct{ kind, text string }

// maxValueRunes bounds a stored value (the words and Details show far less).
const maxValueRunes = 1000

// storedValue is v as upgrade_changes keeps it: its text and its kind, both nil for none.
func storedValue(v any) (text, kind any) {
	v = fact(v) // a picture kept inside the data: its mark, never its bytes
	switch t := v.(type) {
	case nil:
		return nil, nil
	case string:
		if r := []rune(t); len(r) > maxValueRunes {
			t = string(r[:maxValueRunes])
		}
		return t, valueKindText
	case bool:
		return strconv.FormatBool(t), valueKindYesNo
	case int:
		return strconv.Itoa(t), valueKindNumber
	case int64:
		return strconv.FormatInt(t, 10), valueKindNumber
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64), valueKindNumber
	case shownValue:
		return t.text, t.kind
	}
	if s := sizeWords(v); s != "" {
		return s, valueKindSize
	}
	return detailValue(v), valueKindGroup
}

// readValue is a stored value as a Change holds it.
func readValue(text, kind sql.NullString) (any, error) {
	if !kind.Valid {
		return nil, nil
	}
	switch kind.String {
	case valueKindText:
		return text.String, nil
	case valueKindYesNo:
		return text.String == "true", nil
	case valueKindNumber:
		f, err := strconv.ParseFloat(text.String, 64)
		if err != nil {
			return nil, fmt.Errorf("a number that isn't one: %q", text.String)
		}
		return f, nil
	case valueKindSize, valueKindGroup:
		return shownValue{kind: kind.String, text: text.String}, nil
	}
	return nil, fmt.Errorf("a value of a kind HOPS doesn't know: %q", kind.String)
}

// writeChanges adds changes to notice id's listing, numbered from seq.
func writeChanges(ctx context.Context, q querier, id int64, seq int, changes []Change) error {
	for i, c := range changes {
		ov, ok := storedValue(c.Old)
		nv, nk := storedValue(c.New)
		if _, err := q.ExecContext(ctx, `INSERT INTO upgrade_changes (notice_id, seq, kind, place_kind, place_id, place_name,
  place_dashboard, place_tab, place_folder, place_part, field, reason, old_value, old_kind, new_value, new_kind, count)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, seq+i, c.Kind, nullText(c.Place.Kind), nullText(c.ID),
			nullText(c.Place.Name), nullText(c.Place.Dashboard), nullText(c.Place.Tab), nullText(c.Place.Folder),
			nullText(c.Place.Part), nullText(c.Field), nullText(c.Reason), ov, ok, nv, nk, nullCount(c.Count)); err != nil {
			return failure(noticeFailed, "adding the upgrade's list", err)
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

// readChanges is every stored listing line, by notice, in order. A line HOPS can't read back is a failure,
// never a gap (R2).
func readChanges(ctx context.Context, q querier) (map[int64][]Change, error) {
	rows, err := q.QueryContext(ctx, `SELECT notice_id, kind, coalesce(place_kind, ''), coalesce(place_id, ''),
  coalesce(place_name, ''), coalesce(place_dashboard, ''), coalesce(place_tab, ''), coalesce(place_folder, ''),
  coalesce(place_part, ''), coalesce(field, ''), coalesce(reason, ''), old_value, old_kind, new_value, new_kind,
  coalesce(count, 0) FROM upgrade_changes ORDER BY notice_id, seq`)
	if err != nil {
		return nil, failure(noticeReadFailed, "reading the upgrade's lists", err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	out := map[int64][]Change{}
	for rows.Next() {
		var id int64
		var c Change
		var ov, ok, nv, nk sql.NullString
		if err := rows.Scan(&id, &c.Kind, &c.Place.Kind, &c.ID, &c.Place.Name, &c.Place.Dashboard, &c.Place.Tab,
			&c.Place.Folder, &c.Place.Part, &c.Field, &c.Reason, &ov, &ok, &nv, &nk, &c.Count); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		if c.Old, err = readValue(ov, ok); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		if c.New, err = readValue(nv, nk); err != nil {
			return nil, failure(noticeReadFailed, "reading a line of the upgrade's list", err)
		}
		out[id] = append(out[id], c)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(noticeReadFailed, "reading the upgrade's lists", err)
	}
	return out, nil
}

// upgradeDetail is the Details of the kinds whose Field holds the cause's own words: the whole path and the cause.
func upgradeDetail(c Change) (string, bool) {
	switch c.Kind {
	case ChangeOldFileNotRemoved, ChangeCopyUnchecked:
		return strings.TrimPrefix(textOf(c.Old)+": "+c.Field, ": "), true
	case ChangeSpaceNotGivenBack:
		return c.Field, true
	case ChangeFileNotCarried:
		if c.Reason == reasonLeftHere && c.Field != "" {
			return textOf(c.Old) + ": " + c.Field, true
		}
	}
	return "", false
}
