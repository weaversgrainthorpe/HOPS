package converters

import (
	"fmt"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// What an import from Homer, Dashy or Heimdall leaves out is listed, never dropped silently: each
// converter reads the file a second time as plain maps and lists every field it doesn't bring in,
// by kind and in plain words (tags, status checks, a theme) where the field is a known one, and by
// its own name otherwise. Only the field names are listed, never their values (a value can be an
// API key).

// leftKind is one kind of thing a level of the file can hold that HOPS doesn't bring in.
type leftKind struct {
	label  string   // what it is, in plain words: "tags"
	keys   []string // the fields that hold it
	advice string   // a sentence after the list, or ""
	// nothing: the kind needs nothing from the admin; its note ends "Nothing to do." (review 3.6c list r15, R15-1).
	nothing bool
	// present reports whether a value really holds the thing (nil: any value but null does).
	present func(v any) bool
}

// leftOut collects, for one level of a file (its tiles, or its folders), the names of those that
// had something HOPS doesn't bring in, by kind.
type leftOut struct {
	noun   string          // "tile", "folder", "app"
	used   map[string]bool // fields brought in, or with nothing in them to bring (an id, a timestamp)
	kinds  []leftKind
	byKind [][]string
	other  map[string][]string // a field HOPS doesn't know: the names that had it
}

func newLeftOut(noun string, used []string, kinds ...leftKind) *leftOut {
	l := &leftOut{noun: noun, used: map[string]bool{}, kinds: kinds, byKind: make([][]string, len(kinds)), other: map[string][]string{}}
	for _, k := range used {
		l.used[k] = true
	}
	return l
}

// check records what one tile (or folder) named name has that HOPS doesn't bring in.
func (l *leftOut) check(fields map[string]any, name string) {
	hit := make([]bool, len(l.kinds))
	for _, key := range sortedKeys(fields) {
		v := fields[key]
		if v == nil {
			continue
		}
		if i, ok := l.kindOf(key); ok {
			if l.kinds[i].present == nil || l.kinds[i].present(v) {
				hit[i] = true
			}
			continue
		}
		if !l.used[key] {
			l.other[key] = append(l.other[key], name)
		}
	}
	for i, h := range hit {
		if h {
			l.byKind[i] = append(l.byKind[i], name)
		}
	}
}

func (l *leftOut) kindOf(key string) (int, bool) {
	for i, k := range l.kinds {
		for _, kk := range k.keys {
			if kk == key {
				return i, true
			}
		}
	}
	return 0, false
}

// notes is one line per kind found, then one line for the fields HOPS doesn't know (kept out, nothing to do).
func (l *leftOut) notes() []Note {
	var out []Note
	for i, k := range l.kinds {
		names := l.byKind[i]
		if len(names) == 0 {
			continue
		}
		line := fmt.Sprintf("Not brought in: %s on %s: %s.", k.label, countNoun(len(names), l.noun), noteList(names))
		if k.advice != "" {
			line += " " + k.advice
		}
		if k.nothing {
			out = append(out, nothingNote(line))
		} else {
			out = append(out, checkNote(line))
		}
	}
	if len(l.other) > 0 {
		keys := sortedKeys(l.other)
		var parts []string
		for _, key := range keys[:min(len(keys), maxKeysListed)] {
			parts = append(parts, fmt.Sprintf("%s (%s)", keyName(key), noteList(l.other[key])))
		}
		out = append(out, nothingNote(fmt.Sprintf("Not brought in: %s settings HOPS doesn't know: %s.", l.noun, keyListN(parts, len(keys), "; "))))
	}
	return out
}

// maxKeysListed is the most field names one note lists; past it, "and n more" (review M7).
const maxKeysListed = 20

// keyName is a field's name for a note, quoted and cut short (24 characters and "…"): a field name
// is the file's own text and can be any length (review M7).
func keyName(k string) string {
	c, cut := capRunes(k, 64)
	s := snippet(c)
	if cut && !strings.HasSuffix(s, "…") {
		s += "…"
	}
	return plainerr.Quoted(s)
}

// keyList joins field names for a note: at most maxKeysListed, then "and n more".
func keyList(names []string, sep string) string {
	return keyListN(names[:min(len(names), maxKeysListed)], len(names), sep)
}

// keyListN joins the names shown, out of total, then "and n more" for the rest.
func keyListN(shown []string, total int, sep string) string {
	out := strings.Join(shown, sep)
	if total > len(shown) {
		out += sep + "and " + counted.Text(total-len(shown)) + " more"
	}
	return out
}

// pageKind is one of the other dashboard's page-wide settings, in plain words.
type pageKind struct {
	key, label string
	names      func(v any) []string // the settings it holds, already in words (Dashy's app settings), or nil
}

// pageLeftOut is one line naming the other dashboard's page-wide settings HOPS doesn't bring in
// (theme, colours, header links, ...), or none.
func pageLeftOut(whose string, fields map[string]any, used []string, kinds []pageKind) []string {
	isUsed := map[string]bool{}
	for _, k := range used {
		isUsed[k] = true
	}
	var parts, unknown []string
	seen := map[string]bool{}
	labels := map[string]bool{}
	for _, k := range kinds {
		v, ok := fields[k.key]
		if !ok || v == nil {
			continue
		}
		seen[k.key] = true
		if labels[k.label] {
			continue // colours and a stylesheet are one "theme and colours"
		}
		labels[k.label] = true
		part := k.label
		if k.names != nil {
			if ns := k.names(v); len(ns) > 0 {
				part += " (" + noteListAsIs(ns) + ")" // the settings in words (dashyAppNames), not names
			}
		}
		parts = append(parts, part)
	}
	for _, key := range sortedKeys(fields) {
		if !seen[key] && !isUsed[key] && fields[key] != nil {
			unknown = append(unknown, keyName(key))
		}
	}
	if len(unknown) > 0 {
		// "Homer's settings …" alone, "Homer's footer and the settings …" after another part (Task 5.A6).
		the := "the "
		if len(parts) == 0 {
			the = ""
		}
		parts = append(parts, the+"settings "+keyList(unknown, ", "))
	}
	if len(parts) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("Not brought in: %s %s.", whose, joinAnd(parts))}
}

// pageNote is the page-wide line as a note (none when there is no line): with the advice that applies (a HOPS theme,
// status checks), or, when none does, a note that needs nothing (review 3.6c list r15, R15-1).
func pageNote(lines []string, advice ...string) []Note {
	if len(lines) == 0 {
		return nil
	}
	line := lines[0]
	if len(advice) == 0 {
		return []Note{nothingNote(line)}
	}
	return []Note{checkNote(line + " " + strings.Join(advice, " "))}
}

// keysOf lists the field names of a map value.
func keysOf(v any) []string { return sortedKeys(asMap(v)) }

// truthy is false for false, 0, "" and an empty list (Dashy's statusCheck: false is a check that is off).
func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "false"
	case []any:
		return len(x) > 0
	}
	return v != nil
}

func asMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case map[any]any: // YAML with a key that isn't a string
		out := make(map[string]any, len(m))
		for k, x := range m {
			out[fmt.Sprint(k)] = x
		}
		return out
	}
	return nil
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func asString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// countNoun is "1 tile" or "12 tiles", in the one number style.
func countNoun(n int, noun string) string { return counted.Words(n, noun, noun+"s") }

// joinOr is "a, b or c".
func joinOr(parts []string) string {
	if len(parts) <= 1 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " or " + parts[len(parts)-1]
}

// joinAnd is "a, b and c".
func joinAnd(parts []string) string {
	if len(parts) <= 1 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}
