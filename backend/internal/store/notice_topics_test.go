package store

import (
	"slices"
	"strings"
	"testing"
)

// Owner, 2026-12-23: "reported elements should be grouped by type". Every line a report can hold has a topic of its
// own, never Other, and reads as a sentence under its heading.
func TestEveryReportLineHasATopic(t *testing.T) {
	check := func(name, kind, words string) {
		t.Helper()
		topic, under := LineTopic(kind, words)
		if topic == topicOther || !slices.Contains(LineTopics, topic) {
			t.Errorf("%s: topic %q for %q", name, topic, words)
		}
		if strings.HasPrefix(under, topic+": ") || under == "" {
			t.Errorf("%s: %q says its heading again", name, under)
		}
		if c := under[:1]; c != strings.ToUpper(c) {
			t.Errorf("%s: doesn't start as a sentence: %q", name, under)
		}
		t.Logf("%s | %s", topic, under)
	}
	for _, l := range everyLine {
		check(l.name, "", pageLine(l.c))
	}
	for _, l := range everyMergedLine {
		for _, it := range alikeAsOne(l.cs) {
			check(l.name, it.Kind, sentenceOf(it.Words))
		}
	}
	for kind, words := range reportItemWords() {
		check(kind, kind, words(NoticeItem{Kind: kind, Subject: "1"}))
	}
}

func TestLineTopic(t *testing.T) {
	for _, c := range []struct{ kind, words, topic, under string }{
		{"", "Backups: the first clean-up waits.", "Backups", "The first clean-up waits."},
		{"", "Your dashboards: 2 folders were closed.", "Dashboards", "2 folders were closed."},
		{"", `Dashboard "My: home", tab "Apps": the tile "A" changed.`, "Dashboards", `Dashboard "My: home", tab "Apps": the tile "A" changed.`},
		{"", `Icons: "router" is kept.`, "Icons", `"router" is kept.`},
		{"pictures-removed", "Some pictures couldn't be kept.", "Pictures", "Some pictures couldn't be kept."},
		{"", "Something new: it changed.", "Other", "Something new: it changed."},
	} {
		if topic, under := LineTopic(c.kind, c.words); topic != c.topic || under != c.under {
			t.Errorf("LineTopic(%q) = %q, %q", c.words, topic, under)
		}
	}
}

func TestSortLines(t *testing.T) {
	lines := []NoticeLine{
		{Text: "1", Group: LineGroupNothingToDo, Topic: "Backups"}, {Text: "2", Group: LineGroupNothingToDo, Topic: "Settings"},
		{Text: "3", Group: LineGroupNothingToDo, Topic: "Backups"}, {Text: "4", Group: LineGroupLookAt, Topic: "Discovery"},
		{Text: "5", Group: LineGroupLookAt, Topic: "Dashboards"},
	}
	SortLines(lines)
	got := ""
	for _, l := range lines {
		got += l.Text
	}
	if got != "54213" {
		t.Errorf("order %s, want 54213", got)
	}
}
