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

// v2GlobalLinesByNeed is v2GlobalLines split by what each needs from the reader (store.V2SettingNeedsNothing, from the
// branch that words it): those that need something, then those that need nothing (review 3.6c list r11, R11-3).
func v2GlobalLinesByNeed(globals []configdoc.V2Global, from store.V2SettingsFrom) (need, nothing []string) {
	need, nothing = []string{}, []string{}
	for _, g := range globals {
		line := store.V2SettingWords(g, from) + "."
		if store.V2SettingNeedsNothing(g, from) {
			nothing = append(nothing, line)
		} else {
			need = append(need, line)
		}
	}
	return need, nothing
}

// v2FromUpgrade: HOPS 2's settings met by the start-up v2→v3 migration: its safety backup "Before the upgrade to
// <release>" holds the style sheet (the release by store.ReleaseOf, the store's one rule: review 3.6c list r3, P10).
func v2FromUpgrade() store.V2SettingsFrom {
	return store.V2SettingsFrom{UpgradeTo: store.ReleaseOf(version.String())}
}

// v2DefaultViewAt is the index in imported of the dashboard HOPS 2's "Default view" opened (the first at that path,
// as configdoc names it), or -1 when the file has no such setting or no such dashboard was read. Found before the
// merge changes any path.
func v2DefaultViewAt(globals []configdoc.V2Global, imported []configdoc.Obj) int {
	for _, g := range globals {
		if g.Setting != configdoc.V2DefaultView {
			continue
		}
		for i, d := range imported {
			if p, _ := d["path"].(string); configdoc.V2SameView(g.Value, p) {
				return i
			}
		}
	}
	return -1
}

// v2ImportedLines are an import's HOPS 2 settings lines once the choices are made: the Default view's dashboard
// named as it is in HOPS now (after Keep both, its copy's name), or said not to be imported (review 3.6c list r3, P4).
// They come in two groups, by what each needs from the admin, as the store says (store.V2SettingNeedsNothing, never by
// matching the words; review 3.6c list r10, R10-2): check, under Check these, and nothing, under Nothing to do.
func v2ImportedLines(globals []configdoc.V2Global, imported []configdoc.Obj, viewAt int, skipped func(int) bool) (check, nothing []string) {
	now := &store.ImportedDashboard{}
	if viewAt >= 0 && !skipped(viewAt) {
		now.Name = dashboardLabel(imported[viewAt])
	}
	return v2GlobalLinesByNeed(globals, store.V2SettingsFrom{Imported: true, DefaultView: now})
}

// v2NothingWords is the import result's sentence for n HOPS 2 settings that need nothing (under Nothing to do; review
// 3.6c list r10, R10-2). "" for none.
func v2NothingWords(n int) string {
	if n == 0 {
		return ""
	}
	return ". " + counted.Words(n, "of HOPS 2's settings in the file has no place in HOPS 3 and changes nothing you see",
		"of HOPS 2's settings in the file have no place in HOPS 3 and change nothing you see") + "; " +
		listedBelow(n, groupNothingToDo)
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

// importLines is what an import couldn't bring in as it was: HOPS 2's settings that need something (v2) and those that
// need nothing (v2Nothing), kept apart by what they are because the import words them again once the admin's choices
// are known, and every other line (a converter's, the addresses', the clean-up's, the pictures copied from other
// sites). pictures are the preview's own lines for the pictures the file says it lacks (previewPictures.lines): the
// import says those itself, one line each, once it has tried them. Never picked by position (review 3.6c list r4, R4-9).
type importLines struct{ v2, other, pictures, nothing, v2Nothing []string }

// preview is the one list the preview shows, ordered by need as the result is: HOPS 2's settings that need something,
// then the rest, then the pictures the file lacks, then another dashboard's notes that need nothing and HOPS 2's
// settings that need nothing (review 3.6c list r11, R11-3; r12, R12-9; r15, R15-1); never null.
func (l importLines) preview() []string {
	return append(append(append(append(append([]string{}, l.v2...), l.other...), l.pictures...), l.nothing...), l.v2Nothing...)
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

// after is the list the import's result shows: HOPS 2's settings as worded after the choices, then the rest.
func (l importLines) after(v2 []string) []string {
	return append(append([]string{}, v2...), l.other...)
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
