package api

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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

// newNodeCopyNamer is the namer for nodes landing in the container holding `children`.
func newNodeCopyNamer(children []any) *copyNamer {
	return newCopyNamer(children, true)
}

// newTabCopyNamer is the namer for tabs landing in a dashboard holding `tabs`.
func newTabCopyNamer(tabs []any) *copyNamer {
	return newCopyNamer(tabs, false)
}

func newCopyNamer(list []any, byKind bool) *copyNamer {
	cn := &copyNamer{byKind: byKind, taken: map[string]map[string]bool{}}
	for _, x := range list {
		if xm, ok := x.(configdoc.Obj); ok {
			cn.add(xm)
		}
	}
	return cn
}

func (cn *copyNamer) kindOf(n configdoc.Obj) string {
	if !cn.byKind {
		return ""
	}
	k, _ := n["kind"].(string)
	return k
}

// add records that `n` (named as it is now) is in the place.
func (cn *copyNamer) add(n configdoc.Obj) {
	k := cn.kindOf(n)
	set := cn.taken[k]
	if set == nil {
		set = map[string]bool{}
		cn.taken[k] = set
	}
	s, _ := n["name"].(string)
	set[strings.TrimSpace(s)] = true
}

// name renames the fresh copy `n` (in place) by the paste rule and records it as taken, so the
// next copy into the same place sees it.
func (cn *copyNamer) name(n configdoc.Obj) {
	name, _ := n["name"].(string)
	if nn := copyName(name, cn.taken[cn.kindOf(n)], false); nn != name {
		n["name"] = nn
	}
	cn.add(n)
}
