package api

import (
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// copyNameFitting is the copy rule's name for a copy of `name`, kept within MaxDashboardNameRunes (store.NameFitting): a
// long original loses letters from the end of its own part, never the "(Copy N)" ending, and the result is still a
// name no dashboard uses.
func copyNameFitting(name string, taken map[string]bool) string {
	if c := copyName(name, taken, true); utf8.RuneCountInString(c) <= MaxDashboardNameRunes {
		return c
	}
	own := strings.TrimRight(copyEnding.ReplaceAllString(strings.TrimSpace(name), ""), " \t")
	return store.NameFitting(own, func(own string) string { return copyName(own, taken, true) })
}
