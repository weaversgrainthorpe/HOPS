package iconsets

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// The sets' own categories (data rework phase 3.4; owner 2026-11-29: "HOPS's groups + each set's own
// (Recommended)"): Material Design's, Font Awesome's and Iconoir's icons are listed by the categories their packages'
// metadata gives them, nothing guessed. sets/categories.txt.gz is written by the frontend's
// scripts/generate-icon-bundle.mjs (one line per categorised icon, "prefix:name<TAB>Category<TAB>…", sorted)
// and checked by its --check; it is read here once, on first use. An icon of a set with categories that is in
// none of them, and every icon of a set with none (Simple Icons), is in "Other" within its set (the store's
// catalogue says so; this file only knows the metadata).

//go:embed sets/categories.txt.gz
var categoriesPacked []byte

var (
	catsOnce sync.Once
	catsOf   map[string][]string // "mdi:home" → its categories, in the metadata's order (A–Z)
	catNames map[string][]string // a set's Source key ("mdi", "font-awesome") → its category names, A–Z
	catsErr  error
)

// SourceOf is the Source a set's icons are listed under: Font Awesome's three styles are one ("font-awesome"),
// every other set is its own prefix.
func SourceOf(prefix string) string {
	if strings.HasPrefix(prefix, "fa6-") {
		return "font-awesome"
	}
	return prefix
}

func loadCategories() {
	catsOf, catNames, catsErr = readCategories(categoriesPacked)
}

// readCategories reads the packed list. An unreadable or empty list is an error, never "no categories".
func readCategories(packed []byte) (map[string][]string, map[string][]string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, nil, fmt.Errorf("read the icon sets' categories: %w", err)
	}
	defer zr.Close()
	of := make(map[string][]string, 8000)
	names := map[string]map[string]bool{}
	intern := map[string]string{}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		prefix, _, ok := strings.Cut(parts[0], ":")
		if !ok || len(parts) < 2 || !IsPrefix(prefix) {
			return nil, nil, fmt.Errorf("read the icon sets' categories: a line HOPS doesn't recognise: %.60q", line)
		}
		src := SourceOf(prefix)
		if names[src] == nil {
			names[src] = map[string]bool{}
		}
		cats := make([]string, 0, len(parts)-1)
		for _, c := range parts[1:] {
			if c == "" {
				continue
			}
			if s, seen := intern[c]; seen {
				c = s
			} else {
				intern[c] = c
			}
			cats = append(cats, c)
			names[src][c] = true
		}
		of[parts[0]] = cats
	}
	if err := sc.Err(); err != nil {
		return nil, nil, fmt.Errorf("read the icon sets' categories: %w", err)
	}
	if len(of) == 0 {
		return nil, nil, errors.New("the icon sets' categories list is empty")
	}
	out := map[string][]string{}
	for src, set := range names {
		for n := range set {
			out[src] = append(out[src], n)
		}
		sort.Slice(out[src], func(i, j int) bool { return lessFold(out[src][i], out[src][j]) })
	}
	return of, out, nil
}

func lessFold(a, b string) bool {
	if la, lb := strings.ToLower(a), strings.ToLower(b); la != lb {
		return la < lb
	}
	return a < b
}

// CategoriesOf is the categories key ("mdi:home") has in its set's metadata; none for an icon in no category,
// or of a set with none. err only when the embedded list can't be read (a broken build): "couldn't read" is
// never "in no category" (R2).
func CategoriesOf(key string) ([]string, error) {
	catsOnce.Do(loadCategories)
	if catsErr != nil {
		return nil, catsErr
	}
	return catsOf[key], nil
}

// CategoryNames is every category of the Source src ("mdi", "font-awesome"), A–Z; none for a Source with no
// categories of its own (Simple Icons).
func CategoryNames(src string) ([]string, error) {
	catsOnce.Do(loadCategories)
	if catsErr != nil {
		return nil, catsErr
	}
	return append([]string(nil), catNames[src]...), nil
}

// CheckCategories reads the categories once at start, so a broken build is said to the admin at once (api's
// start-up notice), never an empty category list passed off as "none".
func CheckCategories() error {
	catsOnce.Do(loadCategories)
	return catsErr
}
