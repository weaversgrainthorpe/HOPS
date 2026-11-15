package api

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The naming rule for copies, the same as the editor's (frontend/src/lib/editor/copyName.ts). A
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

// namesOfKind is the trimmed names of the `kind` items in `children`.
func namesOfKind(children []any, kind string) map[string]bool {
	out := map[string]bool{}
	for _, k := range children {
		if km, ok := k.(configdoc.Obj); ok && km["kind"] == kind {
			s, _ := km["name"].(string)
			out[strings.TrimSpace(s)] = true
		}
	}
	return out
}

// nameCopy renames the fresh copy `n` (in place) for the container holding `children` by the
// paste rule.
func nameCopy(n configdoc.Obj, children []any) {
	kind, _ := n["kind"].(string)
	name, _ := n["name"].(string)
	if nn := copyName(name, namesOfKind(children, kind), false); nn != name {
		n["name"] = nn
	}
}

// nameTabCopy renames the fresh tab copy `t` (in place) for a dashboard holding `tabs`.
func nameTabCopy(t configdoc.Obj, tabs []any) {
	taken := map[string]bool{}
	for _, x := range tabs {
		if xm, ok := x.(configdoc.Obj); ok {
			s, _ := xm["name"].(string)
			taken[strings.TrimSpace(s)] = true
		}
	}
	name, _ := t["name"].(string)
	if nn := copyName(name, taken, false); nn != name {
		t["name"] = nn
	}
}
