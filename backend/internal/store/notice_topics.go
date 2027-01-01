package store

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A report's lines are gathered by what they are about (owner, 2026-12-23: "reported elements should be grouped by
// type: Dashboard. Backups, Tidy-up, etc"): in each of its two groups, one small heading for each topic, its lines
// under it. A line's words start with where ("Backups: HOPS keeps …"), so its topic is that label, which the heading
// then says once for all its lines; a line naming its place (`Dashboard "Home", tab "Apps": …`, `Each of the 2
// dashboards named "Home": …`) keeps its words whole under Dashboards.

// The topics whose heading isn't simply the label of its lines.
const (
	topicDashboards = "Dashboards"
	topicPictures   = "Pictures"
	topicData       = "Your saved data"
	topicOther      = "Other"
)

// LineTopics are the topics in the order a report shows them: trouble with the data first, then what the reader sees,
// then HOPS's own housekeeping.
var LineTopics = []string{"Your database", topicData, topicDashboards, "Icons", "Backgrounds", topicPictures, "Discovery",
	"Status checks", "Settings", "Signing in", "Backups", "HOPS's data folder", "Tidy-up", topicOther}

// kindTopics are the topics of the report's items whose words start with no label.
var kindTopics = map[string]string{
	"restore-facts-lost": topicData, "damaged-before-restore": topicData, "upgrade-not-recorded": topicData,
	"upgrade-tidy-not-recorded": topicData, "restore-backgrounds-kept": "Backgrounds", "pictures-removed": topicPictures,
	ItemIconUnchecked: "Icons", ItemBackgroundUnchecked: "Backgrounds",
	ItemComputerDropped: "Settings", ItemComputerAgain: "Settings", ItemComputerBack: "Settings", // Settings › HOPS helpers
	ItemComputersUnread: "Settings",
}

// LineTopic is the topic of a report's line and its words as they read under that heading (words: the line's own;
// kind: its item's, "" for a line of the listing).
func LineTopic(kind, words string) (topic, under string) {
	if t := kindTopics[kind]; t != "" {
		return t, words
	}
	if strings.HasPrefix(words, `Dashboard "`) || strings.HasPrefix(words, "Each of the ") {
		return topicDashboards, words
	}
	label, rest, ok := strings.Cut(words, ": ")
	if label == "Your dashboards" {
		label = topicDashboards
	}
	if !ok || label == topicOther || !slices.Contains(LineTopics, label) {
		return topicOther, words
	}
	r, n := utf8.DecodeRuneInString(rest)
	return label, string(unicode.ToUpper(r)) + rest[n:]
}

// SortLines puts a report's lines in the order it shows them: by group, then by topic, otherwise as they came.
func SortLines(lines []NoticeLine) {
	slices.SortStableFunc(lines, func(a, b NoticeLine) int {
		if d := slices.Index(LineGroups, a.Group) - slices.Index(LineGroups, b.Group); d != 0 {
			return d
		}
		return slices.Index(LineTopics, a.Topic) - slices.Index(LineTopics, b.Topic)
	})
}
