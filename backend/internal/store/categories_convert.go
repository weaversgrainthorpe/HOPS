package store

import (
	"context"
	"fmt"
	"strings"
)

// The one category conversion (batch-2 review W5; decision 15 made the three category tables one definition):
// the old tables' icon categories (phase 2.2) and the backgrounds list's categories (phase 2.3) both go through
// it, so a category is converted, and its changes listed, the same way whichever list it is in.
//   - A built-in category keeps only what the admin changed from what a release seeded (its name, its icon) on
//     its thin row, listed as kept.
//   - A category of yours with no name is dropped (listed); a name longer than 100 characters is shortened
//     (listed); its icon is a built-in icon, a picture of yours or at another website (handed on, handedOn), or
//     one HOPS can't use (left out, listed).

// catConv converts categories inside the conversion's transaction q; note lists a change; picture takes a
// category's icon that is a picture (phase 2.2 hands it on to 2.3; 2.3 points the category at it).
type catConv struct {
	ctx     context.Context
	q       querier
	note    func(Change)
	picture func(list string, id int64, icon string) error
}

// builtIn keeps a built-in category's changes from what a release seeded (seed) on its thin row.
func (cc catConv) builtIn(list string, b BuiltInCat, name, icon string, seed releasedSeed) error {
	nameChanged := name != "" && name != b.Name && !wasSeeded(seed.names, name)
	iconChanged := icon != "" && icon != b.Icon && !wasSeeded(seed.icons, icon)
	if !nameChanged && !iconChanged {
		return nil
	}
	id, ok, err := resolveCategory(cc.ctx, cc.q, list, b.Key)
	if err != nil || !ok {
		return writeFailed("adding the built-in category "+trunc(b.Key), err)
	}
	if nameChanged {
		if _, err := cc.q.ExecContext(cc.ctx, `UPDATE `+list+` SET name = ? WHERE id = ?`, name, id); err != nil {
			return writeFailed("keeping the built-in category's name", err)
		}
	}
	if iconChanged {
		if err := cc.icon(list, id, name, icon); err != nil {
			return err
		}
	}
	ch := Change{Kind: ChangeBuiltInKept, Field: list, Old: b.Name}
	if nameChanged {
		ch.New = name
	}
	cc.note(ch)
	return nil
}

// yours adds a category of yours at pos with its icon, and answers its row's id; 0 when it can't be kept (listed).
func (cc catConv) yours(list, name, icon string, pos int) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		cc.note(Change{Kind: ChangeEntryDropped, Field: list, Reason: reasonNoName})
		return 0, nil
	}
	if r := []rune(name); len(r) > MaxNameLen {
		name = string(r[:MaxNameLen])
		cc.note(Change{Kind: ChangeEntryFixed, Field: list, Old: name, Reason: reasonNameShortened})
	}
	res, err := cc.q.ExecContext(cc.ctx, `INSERT INTO `+list+` (name, position) VALUES (?, ?)`, name, pos)
	if err != nil {
		return 0, writeFailed("adding the category "+trunc(name), err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, writeFailed("reading the new category's number", err)
	}
	return id, cc.icon(list, id, name, icon)
}

// icon sets category id's icon from its old text.
func (cc catConv) icon(list string, id int64, name, icon string) error {
	icon = strings.TrimSpace(icon)
	switch {
	case icon == "":
		return nil
	case handedOn(icon):
		return cc.picture(list, id, icon)
	}
	ptr, known, err := iconPointer(icon)
	if err != nil {
		return err
	}
	if !known {
		cc.note(Change{Kind: ChangeEntryFixed, Field: list, Old: name, Reason: reasonIconUnknown, New: icon})
		return nil
	}
	choice, iconID, err := categoryIcon(cc.ctx, cc.q, ptr)
	if err != nil {
		return err
	}
	if _, err := cc.q.ExecContext(cc.ctx, `UPDATE `+list+` SET icon_choice = ?, icon_id = ? WHERE id = ?`, choice, iconID, id); err != nil {
		return writeFailed("keeping the category's icon", err)
	}
	return nil
}

// ---- names: never two categories with one name ---------------------------------------------------------

// releaseSuffix is what a renamed category of yours carries after its name (like the Sample's "<name> 3.2"): the
// release line its data came from (OldConverted.Release), "(HOPS 2)" for HOPS 2's data, whose 2.x release can't be
// told (controller, 2026-12-06, Q2), or "(older HOPS)" when HOPS can't tell which (review L14).
func releaseSuffix(release string) string {
	switch release {
	case "":
		return " (older HOPS)"
	case releaseHOPS2:
		return " (HOPS 2)"
	}
	return " " + release
}

// uniqueCategoryNames, after the conversion wrote list's categories (R3.6c round 2; the store refuses such a name
// for a new category, categories.go nameFree): a category of yours whose name, ignoring case, is a built-in
// category's (HOPS's name for it, or the name you gave it) or another of yours earlier in the list is renamed
// "<name> <release>", then "<name> <release> (2)" and so on, to the first name no category has; each is listed.
func uniqueCategoryNames(ctx context.Context, q querier, list, release string) ([]Change, error) {
	builtIn := map[string]bool{}
	for _, b := range BuiltInCategories(list) {
		builtIn[strings.ToLower(b.Name)] = true
	}
	rows, err := q.QueryContext(ctx, `SELECT id, builtin_key IS NOT NULL, coalesce(name, '') FROM `+list+
		` ORDER BY builtin_key IS NULL, position, id`)
	if err != nil {
		return nil, writeFailed("reading the categories to check their names", err)
	}
	type yourCat struct {
		id     int64
		name   string
		reason string
	}
	var yours []yourCat
	for rows.Next() {
		var c yourCat
		var isBuiltIn bool
		if err := rows.Scan(&c.id, &isBuiltIn, &c.name); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return nil, writeFailed("reading the categories to check their names", err)
		}
		if isBuiltIn {
			if c.name != "" {
				builtIn[strings.ToLower(c.name)] = true
			}
			continue
		}
		yours = append(yours, c)
	}
	_ = rows.Close() // read-only; an error reading is returned by rows.Err below
	if err := rows.Err(); err != nil {
		return nil, writeFailed("reading the categories to check their names", err)
	}
	taken := map[string]bool{}
	for k := range builtIn {
		taken[k] = true
	}
	kept := map[string]string{} // a name of yours that stays, by its name ignoring case
	var clashing []yourCat
	for _, c := range yours {
		k := strings.ToLower(c.name)
		switch {
		case builtIn[k]:
			c.reason = reasonNameBuiltIn
		case taken[k] && kept[k] != c.name:
			c.reason = reasonNameTwiceCase // the line can't name the other's capitals, so it says they differ (N3)
		case taken[k]:
			c.reason = reasonNameTwice
		default:
			taken[k] = true
			kept[k] = c.name
			continue
		}
		clashing = append(clashing, c)
	}
	var out []Change
	for _, c := range clashing {
		name := freeCategoryName(c.name, release, taken)
		taken[strings.ToLower(name)] = true
		if _, err := q.ExecContext(ctx, `UPDATE `+list+` SET name = ? WHERE id = ?`, name, c.id); err != nil {
			return nil, writeFailed("renaming the category "+trunc(c.name), err)
		}
		out = append(out, Change{Kind: ChangeCategoryRenamed, Field: list, Old: c.name, New: name, Reason: c.reason})
	}
	return out, nil
}

// freeCategoryName is the first of "<base> <release>", "<base> <release> (2)", … that no category has (taken, in
// lower case), at most MaxNameLen characters (the base is shortened to fit).
func freeCategoryName(base, release string, taken map[string]bool) string {
	for n := 1; ; n++ {
		suffix := releaseSuffix(release)
		if n > 1 {
			suffix = fmt.Sprintf("%s (%d)", releaseSuffix(release), n)
		}
		b := []rune(base)
		if room := MaxNameLen - len([]rune(suffix)); len(b) > room {
			b = b[:room]
		}
		if name := strings.TrimSpace(string(b)) + suffix; !taken[strings.ToLower(name)] {
			return name
		}
	}
}
