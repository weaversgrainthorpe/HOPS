package store

import (
	"slices"
	"strings"
)

// Decision 4 at Save (owner, 2026-11-28: "Dropped when saved (Recommended)"; phase 3.2): a value that
// another choice hides is dropped when the dashboard is saved, and each drop is said back to the admin.
// While editing, the draft and Undo still bring a choice back; once saved, it is gone. The rules are
// CheckDashboard's decision-4 rules (check.go), which refuse a tree still holding such a value: DropHidden
// clears exactly what those rules refuse, so a tree it has run on is never refused for decision 4.

// Dropped is one value DropHidden left out: where it was and what it was, in plain words.
type Dropped struct {
	Where string // e.g. the note "Shopping" on the "Home" tab
	What  string // e.g. its pin (only a pinned note has a pin)
}

// Plain is the drop as one phrase: "the note "Shopping" on the "Home" tab: its pin (only a pinned note
// has a pin)".
func (x Dropped) Plain() string { return x.Where + ": " + x.What }

// DropHidden clears from d every value another of its choices hides (decision 4), and lists each. It
// changes d in place; nil d drops nothing.
func DropHidden(d *Dashboard) []Dropped {
	if d == nil {
		return nil
	}
	var out []Dropped
	drop := func(where, what string) { out = append(out, Dropped{Where: where, What: what}) }
	w := dashWhere(d)
	if d.Header.Left != "own" && d.Header.LeftText != "" {
		shows := "the HOPS logo"
		if d.Header.Left == "none" {
			shows = "nothing"
		}
		drop(w, "its header's own left text (the left side is set to show "+shows+")")
		d.Header.LeftText = ""
	}
	if d.Header.Title != "own" && d.Header.TitleText != "" {
		shows := "the dashboard's name"
		if d.Header.Title == "none" {
			shows = "no title"
		}
		drop(w, "its header's own title text (the header is set to show "+shows+")")
		d.Header.TitleText = ""
	}
	dropBackground(w, d.Background, drop)
	for _, t := range d.Tabs {
		if t != nil {
			dropIconLook(tabWhere(t), PlaceTab, &t.Look, drop)
			dropBackground(tabWhere(t), t.Background, drop)
		}
	}
	d.Walk(func(t *Tab, folders []*Item, it *Item) {
		w := itemWhere(t, innermost(folders), it)
		dropIconLook(w, it.Kind, &it.Look, drop)
		switch {
		case it.Folder != nil:
			dropFolder(w, len(folders) == 0, it, drop)
		case it.Link != nil:
			l := it.Link
			if !l.StatusCheck && (l.TimeoutSeconds != nil || l.MustContain != "" || len(l.UpCodes) > 0) {
				drop(w, "its status check settings (its status check is off)")
				l.TimeoutSeconds, l.MustContain, l.UpCodes = nil, "", nil
			}
		case it.Note != nil:
			dropNote(w, it.Note, drop)
		}
	})
	return out
}

// dropIconLook clears the icon background and icon opacity of a tab or item (kind: PlaceTab, or the item's) that draws
// no icon (NoIconDrawn): there is no icon for them to show on (Task 5.A3c, owner 2026-12-20), as a status check's
// settings go with the check off.
func dropIconLook(where, kind string, l *Look, drop func(where, what string)) {
	if !NoIconDrawn(kind, l.Icon) {
		return
	}
	var gone []string
	if l.IconBgColor != "" {
		gone = append(gone, "icon background")
	}
	if l.IconOpacity != nil {
		gone = append(gone, "icon opacity")
	}
	if len(gone) == 0 {
		return
	}
	drop(where, "its "+strings.Join(gone, " and ")+" (it has no icon)")
	l.IconBgColor, l.IconOpacity = "", nil
}

// dropBackground clears what b's kind doesn't use.
func dropBackground(where string, b *Background, drop func(where, what string)) {
	if b == nil {
		return
	}
	w := where + "'s background"
	kind := backgroundWords[b.Kind]
	if kind == "" {
		return // a kind HOPS doesn't know: CheckDashboard says so; nothing is guessed
	}
	gone := func(what string) { drop(w, "its "+what+" ("+kind+" has none)") }
	if b.Kind != BackgroundColour && b.Color != "" {
		gone("colour")
		b.Color = ""
	}
	if b.Kind != BackgroundPicture && b.Picture != "" {
		gone("single background")
		b.Picture = ""
	}
	if b.Kind != BackgroundSlideshow {
		if len(b.Images) > 0 {
			gone("slideshow backgrounds")
			b.Images = nil
		}
		if b.Interval != nil {
			gone("time per background")
			b.Interval = nil
		}
		if b.Transition != "" || b.TransitionDuration != nil {
			gone("transition")
			b.Transition, b.TransitionDuration = "", nil
		}
	}
	// A colour background keeps its overlay: it showed (owner, 2026-11-30: "Allow it, with sliders").
	if b.Kind == BackgroundColour && b.Fit != "" {
		gone("fit")
		b.Fit = ""
	}
}

// dropFolder clears what a folder's other choices hide; onTab: the folder is on a tab, not in a folder.
func dropFolder(w string, onTab bool, it *Item, drop func(where, what string)) {
	f := it.Folder
	if f.TabPosition != "" && !slices.Contains(FolderShapesWithTab, f.Shape) {
		drop(w, "its tab position (only a folder shape with a tab has one)")
		f.TabPosition = ""
	}
	if f.ItemSizing == "own" && f.ContentSize != "" && len(f.Items) > 0 {
		drop(w, "its contents size (when open, its tiles are each at their own size)")
		f.ContentSize = ""
	}
	if it.Icon != "" && it.Icon != "none" && !f.ShowTitle && f.MinimisedIcon != "own" {
		drop(w, "its icon (it isn't shown anywhere: its title is hidden, and closed it shows what's inside)")
		it.Icon = ""
	}
	if f.MaxTiles != nil && onTab {
		drop(w, "its most per page (only a folder inside a folder has one)")
		f.MaxTiles = nil
	}
	dropBackground(w, f.Background, drop)
}

// dropNote clears what a note's shape doesn't use, and a droop with the pin in the centre.
func dropNote(w string, n *Note, drop func(where, what string)) {
	is := noteWords[n.Shape]
	if is == "" {
		is = n.Shape
	}
	gone := func(what, only string) {
		drop(w, "its "+what+" (only "+only+" has one, and this note is "+is+")")
	}
	if n.Shape != "pinned" {
		if n.Pin != "" || n.PinColor != "" || n.PinMetal != "" || n.PinAt != "" || n.Droop {
			gone("pin", "a pinned note")
			n.Pin, n.PinColor, n.PinMetal, n.PinAt, n.Droop = "", "", "", "", false
		}
	} else if n.Droop && n.PinAt != "left" && n.PinAt != "right" {
		drop(w, "its droop (a note droops only when its pin is at the left or the right)")
		n.Droop = false
	}
	if n.Shape != "taped" && n.Tape != "" {
		gone("tape", "a taped note")
		n.Tape = ""
	}
	if n.Shape != "speech" && n.Shape != "thought" && n.Tail != "" {
		gone("tail", "a speech or thought bubble")
		n.Tail = ""
	}
	if n.Shape != "sticky" && n.Fold != "" {
		gone("fold", "a sticky note")
		n.Fold = ""
	}
}
