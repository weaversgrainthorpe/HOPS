package store

import (
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Lines of the same kind in several places, all of which ask nothing of the reader, are one line with how many and
// where (Task 5.B1b, S1: 6 lines about a background's unused settings hid the lines that matter). A line that asks
// something stays its own: each is something to do.

// groupKey is what the lines of one group share, or "" for a line that is never grouped: one about no place, one of
// an import's preview (worded for what the import will do), and a kind whose lines each say something of their own
// (an old and a new value, the name a picture was given).
func groupKey(c Change) string {
	if c.Place.Kind == "" || c.beforeImport || c.LookAt() {
		return ""
	}
	at := c.Kind + "\x00" + strconv.FormatInt(c.At, 10)
	switch c.Kind {
	case ChangeHidden, ChangeColourWritten, ChangeFolderColour, ChangeOutsideCopied, ChangeOutsideBuiltIn,
		ChangeUnknownField, ChangeOldName:
		return at
	case ChangePictureMerged:
		return at + "\x00" + yoursList(c) + "\x00" + textOf(c.New)
	}
	return ""
}

// groupWords are the words of one group's lines (groupKey): the places of cs, facts in all.
func groupWords(cs []Change, facts int) string {
	where, places := groupPlaces(cs)
	things, inPlaces := counted.Text(facts), countOf(places, "place")
	const same = "Everything looks exactly as before. "
	var w string
	switch c := cs[0]; c.Kind {
	case ChangeHidden:
		w = "Tidy-up: HOPS removed " + things + " settings that were saved but never showed. " + same + "They were on: "
	case ChangeUnknownField:
		w = "Tidy-up: HOPS removed " + things + " saved settings it doesn't know, which nothing showed. " + same + "They were on: "
	case ChangeOldName:
		w = "Tidy-up: " + things + " settings were saved under old names HOPS once used. They now have today's names and " +
			"work the same. They are on: "
	case ChangeColourWritten:
		w = "Your dashboards: " + things + " backgrounds had no colour chosen, so HOPS showed dark slate. That colour is now " +
			"chosen. " + same + "They are on: "
	case ChangeFolderColour:
		w = "Your dashboards: " + things + " folders had an old colour background, which is now each folder's own colour. " +
			same + "They are: "
	case ChangeOutsideCopied:
		w = "Your dashboards: pictures from websites were used in " + inPlaces + ". HOPS now keeps its own copy of each, so " +
			"everything looks the same, even when a website is down. They are on: "
	case ChangeOutsideBuiltIn:
		w = "Your dashboards: pictures from websites that are HOPS's own built-in icons were used in " + inPlaces +
			", so HOPS now uses its own there. " + same + "They are on: "
	case ChangePictureMerged:
		w = "Your dashboards: a picture that is the same as " + quotedText(textOf(c.New)) + " in " + yoursList(c) + " was used in " +
			inPlaces + ", so HOPS keeps one copy and uses it there too. " + same + "They are: "
	}
	return w + where + ". " + nothingToDo
}

// groupPlaces names where cs are, each once and in their order, and how many places that is: `dashboard "Home";
// dashboard "Home", tab "Apps", folder "Media": the tiles "Plex" and "Radarr"`.
func groupPlaces(cs []Change) (words string, places int) {
	type holder struct {
		where string
		items []MovedItem
	}
	var holders []*holder
	byWhere := map[string]*holder{}
	seen := map[string]bool{}
	for _, c := range cs {
		p := c.Place
		if k := strings.Join([]string{p.Kind, p.Dashboard, p.Tab, p.Folder, p.Name, c.ID}, "\x00"); seen[k] {
			continue
		} else {
			seen[k] = true
		}
		places++
		where := "dashboard " + quotedText(nameOr(p.Dashboard))
		if p.Kind != PlaceDashboard {
			where += ", tab " + quotedText(nameOr(p.Tab))
		}
		item := p.Kind != PlaceDashboard && p.Kind != PlaceTab
		if item && p.Folder != "" {
			where += ", folder " + quotedText(nameOr(p.Folder))
		}
		k := where
		if item {
			k += "\x00"
		}
		h := byWhere[k]
		if h == nil {
			h = &holder{where: where}
			byWhere[k] = h
			holders = append(holders, h)
		}
		if item {
			h.items = append(h.items, MovedItem{Kind: p.Kind, Name: p.Name})
		}
	}
	all := make([]string, len(holders))
	for i, h := range holders {
		all[i] = h.where
		if len(h.items) > 0 {
			all[i] += ": " + itemsNamed(h.items)
		}
	}
	return strings.Join(all, "; "), places
}

// itemsNamed names tiles and folders, each kind together and those named alike once with how many: `the tiles "Plex",
// "Untitled" (2 of them) and "Radarr"`, `the tile "Plex" and the folder "Media"`.
func itemsNamed(items []MovedItem) string {
	var kinds []string
	names := map[string][]string{}
	number := map[string]int{}
	of := map[string]map[string]int{}
	for _, it := range items {
		kind, name := kindWord(it.Kind), quotedText(nameOr(it.Name))
		if of[kind] == nil {
			of[kind] = map[string]int{}
			kinds = append(kinds, kind)
		}
		if of[kind][name] == 0 {
			names[kind] = append(names[kind], name)
		}
		of[kind][name]++
		number[kind]++
	}
	var all []string
	for _, kind := range kinds {
		for i, name := range names[kind] {
			if n := of[kind][name]; n > 1 {
				names[kind][i] += " (" + counted.Text(n) + " of them)"
			}
		}
		many := ""
		if number[kind] > 1 {
			many = "s"
		}
		all = append(all, "the "+kind+many+" "+andList(names[kind]))
	}
	return andList(all)
}
