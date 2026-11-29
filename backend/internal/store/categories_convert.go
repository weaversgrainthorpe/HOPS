package store

import (
	"context"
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
	cc.note(Change{Kind: ChangeBuiltInKept, Field: list, Old: b.Name, New: name})
	return nil
}

// yours adds a category of yours at pos with its icon, and answers its row's id; 0 when it can't be kept (listed).
func (cc catConv) yours(list, name, icon string, pos int) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		cc.note(Change{Kind: ChangeEntryDropped, Field: list, Reason: reasonNoName})
		return 0, nil
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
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
