package api

import (
	"fmt"
	"hash/fnv"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// HOPS 2 app-wide settings that HOPS 3 does not use (configdoc.V2Globals):
// told to the user, never dropped silently. The start-up upgrade shows them
// as a one-time notice; an import lists them with the things not carried over.

// noticeV2SettingsPrefix starts the id of the upgrade's not-carried notice;
// the rest is a hash of its text.
const noticeV2SettingsPrefix = "v2-settings-not-carried-"

// v2GlobalLines is one sentence per setting not carried over, in the upgrade list's words (store.V2SettingWords:
// one wording for HOPS 2's settings and the Theme settings button; review 3.6c list r2, N4), from where they came.
func v2GlobalLines(globals []configdoc.V2Global, from store.V2SettingsFrom) []string {
	out := make([]string, 0, len(globals))
	for _, g := range globals {
		out = append(out, store.V2SettingWords(g, from)+".")
	}
	return out
}

// v2FromUpgrade: HOPS 2's settings met by the start-up v2→v3 migration: its safety backup "Before the upgrade to
// <release>" holds the style sheet (the release by store.ReleaseOf, the store's one rule: review 3.6c list r3, P10).
func v2FromUpgrade() store.V2SettingsFrom {
	return store.V2SettingsFrom{UpgradeTo: store.ReleaseOf(version.String())}
}

// v2NoteState holds, for this process, the upgrade's not-carried notice text
// until it is dismissed.
type v2NoteState struct {
	mu   sync.Mutex
	text string
}

func (s *v2NoteState) set(lines []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text = strings.Join(lines, " ")
}

// notice returns the current notice, or false when there is none.
func (s *v2NoteState) notice() (notice, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.text == "" {
		return notice{}, false
	}
	h := fnv.New32a()
	h.Write([]byte(s.text)) // #nosec G104 -- hash.Hash.Write never returns an error
	return notice{ID: fmt.Sprintf("%s%08x", noticeV2SettingsPrefix, h.Sum32()), Text: s.text}, true
}

func (s *v2NoteState) isCurrent(id string) bool {
	n, ok := s.notice()
	return ok && n.ID == id
}

// clearIf drops the notice when id is still it (dismissed).
func (s *v2NoteState) clearIf(id string) {
	if s.isCurrent(id) {
		s.mu.Lock()
		s.text = ""
		s.mu.Unlock()
	}
}

// The Import dialog's three groups of lines, by what each needs from the admin (review 3.6c list r9, R9-1; the
// page's importProblems, importNotes and importNothingToDo): Check these (something didn't come across or needs the
// admin), You may want to look at (changed, nothing lost) and Nothing to do (kept, nothing you see changed).
const (
	groupCheckThese  = "Check these"
	groupLookAt      = "You may want to look at"
	groupNothingToDo = "Nothing to do"
)

// listedBelow ends an import result's count of n lines the dialog lists under heading.
func listedBelow(n int, heading string) string {
	if n == 1 {
		return "it is listed below, under " + heading
	}
	return "each is listed below, under " + heading
}

// splitConverterNotes keeps another dashboard's notes apart by what each needs, as its converter flagged it where it
// worded the note, never by reading its words (review 3.6c list r15, R15-1): check, under Check these, and nothing,
// under Nothing to do.
func splitConverterNotes(notes []converters.Note) (check, nothing []string) {
	for _, n := range notes {
		if n.NothingToDo {
			nothing = append(nothing, n.Text)
		} else {
			check = append(check, n.Text)
		}
	}
	return check, nothing
}

// notCarriedNothingWords is the import result's sentence for n notes of another dashboard's file that need nothing
// (under Nothing to do; review 3.6c list r15, R15-1). "" for none.
func notCarriedNothingWords(n int) string {
	if n == 0 {
		return ""
	}
	return ". " + counted.Words(n, "part of the file couldn't come across as it was, and needs nothing from you",
		"parts of the file couldn't come across as they were, and need nothing from you") + "; " +
		listedBelow(n, groupNothingToDo)
}

// nonNil is l, or an empty list (an answer's list is never null).
func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// notCarriedWords is the import result's sentence for what the file had that couldn't come across (n lines, v2 of
// them HOPS 2's settings), each line below saying what HOPS did and what to do, if anything: counted plain words in the
// one number style (review 3.6c list r3, P12, R29; r4, R4-5, R4-7). "" for none.
func notCarriedWords(n, v2 int) string {
	switch {
	case n == 0:
		return ""
	case v2 == n:
		return ". " + counted.Words(n, "of HOPS 2's settings in the file has no place in HOPS 3, so it wasn't imported",
			"of HOPS 2's settings in the file have no place in HOPS 3, so they weren't imported") + "; " + listedBelow(n, groupCheckThese) +
			", with what to do instead"
	case v2 > 0: // n > v2 ≥ 1
		return ". " + counted.Text(n) + " parts of the file couldn't come across as they were (" +
			counted.Words(v2, "of them a HOPS 2 setting", "of them HOPS 2 settings") + "); " + listedBelow(n, groupCheckThese)
	}
	// "Parts of the file", not "things": each is listed below, by what it is (review 3.6c list r4, R4-7).
	return ". " + counted.Words(n, "part of the file couldn't come across as it was", "parts of the file couldn't come across as they were") +
		"; " + listedBelow(n, groupCheckThese)
}
