package api

import (
	"regexp"
	"strconv"
	"strings"
)

// The naming rule for copies. Twin of the editor's copyName (frontend/src/lib/editor/copyName.ts);
// shared cases: backend/internal/api/testdata/copy_name_cases.json. A
// copy to another dashboard (Copy in Move or copy to…, or a Paste there) keeps its name unless
// the place it lands in already holds one of the same kind with that name; then it becomes
// "<name> (Copy)", "<name> (Copy 2)", and so on. A copy of a copy is numbered, never
// "X (Copy) (Copy)". A blank name stays blank. A move never renames.

var copyEnding = regexp.MustCompile(`(?i)\s*\(Copy(?: \d+)?\)$`)

// copyName is the name a copy called `name` gets in a place whose names (same kind) are `taken`.
// `always` is Duplicate's rule (always "(Copy)"); the server only ever copies with it false.
func copyName(name string, taken map[string]bool, always bool) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return name
	}
	if !always && !taken[trimmed] {
		return name
	}
	base := strings.TrimRight(copyEnding.ReplaceAllString(trimmed, ""), " \t")
	if base == "" {
		base = trimmed
	}
	for n := 1; ; n++ {
		c := base + " (Copy)"
		if n > 1 {
			c = base + " (Copy " + strconv.Itoa(n) + ")"
		}
		if !taken[c] {
			return c
		}
	}
}

// copyNamer names the copies landing in one place. It reads the names already there once, then
// adds each copy's name as the copy is named, so a transfer of N copies into a place holding M
// costs O(N+M), not O(N·(N+M)) (a whole tab copied into a full one stays fast on a Pi Zero).
type copyNamer struct {
	byKind bool                       // nodes clash only with their own kind; tabs with any tab
	taken  map[string]map[string]bool // kind ("" for tabs) -> trimmed names in the place
}

// newNamesCopyNamer is an empty namer (byKind: nodes clash only with their own kind; false for tabs): add the
// names already in the place with addName.
func newNamesCopyNamer(byKind bool) *copyNamer {
	return &copyNamer{byKind: byKind, taken: map[string]map[string]bool{}}
}

// addName records that a node of kind (any kind for tabs) called name is in the place.
func (cn *copyNamer) addName(kind, name string) {
	if !cn.byKind {
		kind = ""
	}
	set := cn.taken[kind]
	if set == nil {
		set = map[string]bool{}
		cn.taken[kind] = set
	}
	set[strings.TrimSpace(name)] = true
}

// nameFor is the name a fresh copy of kind called name gets in the place, recorded as taken, so the next copy
// into the same place sees it.
func (cn *copyNamer) nameFor(kind, name string) string {
	k := kind
	if !cn.byKind {
		k = ""
	}
	rule := copyName
	if !cn.byKind {
		rule = copyNameFitting // a tab's name has a limit; a tile's or folder's has none
	}
	nn := rule(name, cn.taken[k], false)
	cn.addName(kind, nn)
	return nn
}
