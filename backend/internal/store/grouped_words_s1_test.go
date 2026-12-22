package store

import (
	"strings"
	"testing"
)

// Task 5.B1b, S1: lines of one kind that ask nothing are one line, with how many and where.
func TestLinesOfOneKindThatAskNothingAreOneLine(t *testing.T) {
	dashboard := Place{Kind: PlaceDashboard, Dashboard: "Sample", Part: PartBackground}
	tab := Place{Kind: PlaceTab, Dashboard: "Sample", Tab: "Home", Part: PartBackground}
	tile := func(name, folder string) Place {
		return Place{Kind: KindLink, Name: name, Dashboard: "Lab", Tab: "Main", Folder: folder}
	}
	hidden := func(p Place, id, field string) Change {
		return Change{Kind: ChangeHidden, Place: p, ID: id, Field: field, Reason: reasonNotSlideshow, Old: 5.0}
	}
	words := func(cs ...Change) (out []string, facts int) {
		for _, it := range groupedLines(cs) {
			out, facts = append(out, sentenceOf(it.Words)), facts+it.facts
			if it.LookAt && strings.Contains(it.Words, "They are on") {
				t.Errorf("a line to look at was grouped: %q", it.Words)
			}
		}
		return out, facts
	}
	one := func(want string, facts int, cs ...Change) {
		t.Helper()
		if got, n := words(cs...); len(got) != 1 || got[0] != want || n != facts {
			t.Errorf("got %d facts, %q\nwant %d, %q", n, got, facts, want)
		}
	}
	// 3.1's own Sample: its 6 lines.
	one(`Tidy-up: HOPS removed 6 settings that were saved but never showed. Everything looks exactly as before. They were on: `+
		`dashboard "Sample"; dashboard "Sample", tab "Home". Nothing to do.`, 6,
		hidden(dashboard, "d", "interval"), hidden(dashboard, "d", "transition"), hidden(dashboard, "d", "transitionDuration"),
		hidden(tab, "t", "interval"), hidden(tab, "t", "transition"), hidden(tab, "t", "transitionDuration"))
	copied := func(p Place, id string) Change {
		return Change{Kind: ChangeOutsideCopied, Place: p, ID: id, Field: "icon"}
	}
	one(`Your dashboards: pictures from websites were used in 4 places. HOPS now keeps its own copy of each, so everything `+
		`looks the same, even when a website is down. They are on: dashboard "Lab", tab "Main": the tiles "A" and "B"; `+
		`dashboard "Lab", tab "Main", folder "F": the tile "C"; dashboard "Sample", tab "Home". Nothing to do.`, 4,
		copied(tile("A", ""), "a"), copied(tile("C", "F"), "c"), copied(tile("B", ""), "b"), copied(tab, "t"))
	one(`Your dashboards: pictures from websites were used in 4 places. HOPS now keeps its own copy of each, so everything `+
		`looks the same, even when a website is down. They are on: dashboard "Lab", tab "Main": the tiles "A" (2 of them) and "B" `+
		`and the folder "G". Nothing to do.`, 4, copied(tile("A", ""), "a"), copied(tile("A", ""), "a2"), copied(tile("B", ""), "b"),
		copied(Place{Kind: KindFolder, Name: "G", Dashboard: "Lab", Tab: "Main"}, "g"))
	// Alone, a line keeps its own words; kinds don't mix; what asks something is never grouped.
	if got, _ := words(hidden(dashboard, "d", "interval")); len(got) != 1 || !strings.Contains(got[0], "time per background saved") {
		t.Errorf("%q", got)
	}
	if got, n := words(hidden(dashboard, "d", "interval"), copied(tab, "t"),
		Change{Kind: ChangeNoAddress, Place: tile("A", ""), ID: "a"}, Change{Kind: ChangeNoAddress, Place: tile("B", ""), ID: "b"}); len(got) != 4 || n != 4 {
		t.Errorf("%d facts: %q", n, got)
	}
	// Every kind that is grouped has words for it, and stays one that asks nothing.
	for _, l := range everyLine {
		a, b := l.c, l.c
		if groupKey(a) == "" {
			continue
		}
		a.ID, b.ID = "a", "b"
		b.Place.Dashboard, b.Place.Tab, b.Place.Name = "Another", "Another", "Another"
		got, n := words(a, b)
		if len(got) != 1 || n != 2 || !strings.Contains(got[0], `"Another"`) || !strings.HasSuffix(got[0], ". Nothing to do.") {
			t.Errorf("%s: %d facts, %q", l.name, n, got)
		}
	}
}
