package converters

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// What an import from Homer, Dashy or Heimdall leaves out is listed, never dropped silently: each
// converter reads the file a second time as plain maps and lists every field it doesn't bring in,
// by kind and in plain words (tags, status checks, a theme) where the field is a known one, and by
// its own name otherwise. Only the field names are listed, never their values (a value can be an
// API key).

// iconAdvice ends a note about icons HOPS couldn't bring in.
const iconAdvice = "Each got the generic icon, or one matched by its name when Auto-match icons is ticked; to choose another, open the tile's dialog in edit mode and use Icon."

// leftKind is one kind of thing a level of the file can hold that HOPS doesn't bring in.
type leftKind struct {
	label  string   // what it is, in plain words: "tags"
	keys   []string // the fields that hold it
	advice string   // a sentence after the list, or ""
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
	if strings.TrimSpace(name) == "" {
		name = "(no name)"
	}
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

// notes is one line per kind found, then one line for the fields HOPS doesn't know.
func (l *leftOut) notes() []string {
	var out []string
	for i, k := range l.kinds {
		names := l.byKind[i]
		if len(names) == 0 {
			continue
		}
		line := fmt.Sprintf("Not brought in: %s on %s: %s.", k.label, countNoun(len(names), l.noun), noteList(names))
		if k.advice != "" {
			line += " " + k.advice
		}
		out = append(out, line)
	}
	if len(l.other) > 0 {
		keys := sortedKeys(l.other)
		var parts []string
		for _, key := range keys[:min(len(keys), maxKeysListed)] {
			parts = append(parts, fmt.Sprintf("%s (%s)", keyName(key), noteList(l.other[key])))
		}
		out = append(out, fmt.Sprintf("Not brought in: %s settings HOPS doesn't know: %s.", l.noun, keyListN(parts, len(keys), "; ")))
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
	return strconv.Quote(s)
}

// keyList joins field names for a note: at most maxKeysListed, then "and n more".
func keyList(names []string, sep string) string {
	return keyListN(names[:min(len(names), maxKeysListed)], len(names), sep)
}

// keyListN joins the names shown, out of total, then "and n more" for the rest.
func keyListN(shown []string, total int, sep string) string {
	out := strings.Join(shown, sep)
	if total > len(shown) {
		out += fmt.Sprintf("%sand %d more", sep, total-len(shown))
	}
	return out
}

// pageKind is one of the other dashboard's page-wide settings, in plain words.
type pageKind struct {
	key, label string
	names      func(v any) []string // the named things it holds (header links), or nil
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
				part += " (" + noteList(ns) + ")"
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
		parts = append(parts, "the settings "+keyList(unknown, ", "))
	}
	if len(parts) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("Not brought in: %s %s.", whose, joinAnd(parts))}
}

// withAdvice adds a sentence to the end of a one-line note (nothing when there is no note).
func withAdvice(lines []string, advice string) []string {
	if len(lines) == 0 {
		return lines
	}
	out := append([]string{}, lines...)
	out[len(out)-1] += " " + advice
	return out
}

// namesIn lists the field field of each map in a list (a list of header links' names).
func namesIn(field string) func(v any) []string {
	return func(v any) []string {
		var out []string
		for _, x := range asList(v) {
			if s := asString(asMap(x)[field]); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
}

// keysOf lists the field names of a map value.
func keysOf(v any) []string { return sortedKeys(asMap(v)) }

// truthy is false for false, 0 and "" (Dashy's statusCheck: false is a check that is off).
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
	}
	return v != nil
}

// notPinned is true for Heimdall's pinned: 0 (an app kept off its dashboard).
func notPinned(v any) bool { return !truthy(v) }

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

// countNoun is "1 tile" or "12 tiles".
func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// countOf is "1 <one>" or "12 <many>", for a noun whose plural isn't just an added s.
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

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
