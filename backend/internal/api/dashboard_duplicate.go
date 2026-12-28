package api

import (
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// copyNameFitting is the copy rule's name (copyName) for a copied dashboard or tab, kept within MaxDashboardNameRunes
// (store.NameFitting): a long original loses letters from the end of its own part, never the "(Copy N)" ending, and the
// result is still a name not in taken. A name the rule doesn't change stays as it is. Twin of the editor's
// copyNameFitting (frontend/src/lib/editor/copyName.ts); shared cases:
// backend/internal/api/testdata/copy_name_cases.json.
func copyNameFitting(name string, taken map[string]bool, always bool) string {
	if c := copyName(name, taken, always); c == name || utf8.RuneCountInString(c) <= MaxDashboardNameRunes {
		return c
	}
	own := strings.TrimRight(copyEnding.ReplaceAllString(strings.TrimSpace(name), ""), " \t")
	return store.NameFitting(own, func(own string) string { return copyName(own, taken, true) })
}
