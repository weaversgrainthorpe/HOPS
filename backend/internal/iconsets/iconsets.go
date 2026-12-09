// Package iconsets holds every built-in Iconify icon set whole, inside the HOPS binary, so every one
// of their icons draws with no internet: Material Design Icons (mdi, Apache-2.0, by Pictogrammers),
// Simple Icons (simple-icons, CC0-1.0), Font Awesome Free's fa6-solid, fa6-regular and fa6-brands
// (icons CC BY 4.0, by Fonticons, Inc.) and Iconoir (iconoir, MIT, by Luca Burgio). Font Awesome came
// first (Task 144); Material Design and Simple Icons joined it in Task 171, when HOPS stopped fetching
// any icon from the internet; Iconoir in Task R3.6c-IC (owner, 2026-12-09: "i suggest we include it").
//
// Each set is a HOPS icon pack (sets/<prefix>.pack, written by the frontend's
// scripts/generate-icon-bundle.mjs with scripts/iconPack.mjs, and checked by its --check): a sorted
// index read IN PLACE from the embedded data (never copied to the heap), and the icons' JSON in
// small blocks, each deflated on its own. A lookup binary-searches the index and unpacks only the
// blocks it needs, keeping the last few in a small cache (pack.go). So a set costs next to no memory
// however much of it is used, and the first icon takes milliseconds.
//
// The page carries only the few icons HOPS's own screens use (its offline bundle). For any other it
// asks HOPS (GET /api/icons/iconify/<prefix>.json?icons=a,b), and Subset answers in the Iconify API's
// own form. Check verifies every pack's checksum at start, so a damaged build is said at once.
package iconsets

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// The packs, embedded as strings: read-only data inside the binary, never copied to the heap and
// paged in only where a lookup touches them.
var (
	//go:embed sets/mdi.pack
	mdiPack string
	//go:embed sets/simple-icons.pack
	simpleIconsPack string
	//go:embed sets/fa6-solid.pack
	faSolidPack string
	//go:embed sets/fa6-regular.pack
	faRegularPack string
	//go:embed sets/fa6-brands.pack
	faBrandsPack string
	//go:embed sets/iconoir.pack
	iconoirPack string
)

var packs = map[string]*string{
	"mdi": &mdiPack, "simple-icons": &simpleIconsPack,
	"fa6-solid": &faSolidPack, "fa6-regular": &faRegularPack, "fa6-brands": &faBrandsPack,
	"iconoir": &iconoirPack,
}

// Prefixes are the sets, in the order the icon lists show them. Written once, here: iconnames uses
// it, and the browser's copy (frontend/src/lib/generated/lists.ts ICON_NAME_SETS) is generated from
// it (backend/cmd/twinsgen).
var Prefixes = []string{"mdi", "simple-icons", "fa6-solid", "fa6-regular", "fa6-brands", "iconoir"}

// MaxIcons is how many icons one request may ask for (a page asks for what it shows, in batches).
const MaxIcons = 200

// Label is a set's name in plain words, as the icon lists' Source names it.
func Label(prefix string) string {
	switch {
	case prefix == "mdi":
		return "Material Design"
	case prefix == "simple-icons":
		return "Simple Icons"
	case strings.HasPrefix(prefix, "fa6-"):
		return "Font Awesome"
	case prefix == "iconoir":
		return "Iconoir"
	}
	return prefix
}

// Phrase is how a sentence names a set's icons: "Material Design icons", "Simple Icons" (already
// a plural name), "Font Awesome icons", "Iconoir icons". For the start-up notice and the route's error.
func Phrase(prefix string) string {
	if prefix == "simple-icons" {
		return "Simple Icons"
	}
	return Label(prefix) + " icons"
}

type loaded struct {
	once sync.Once
	p    *pack
	err  error
}

var sets = func() map[string]*loaded {
	m := map[string]*loaded{}
	for _, p := range Prefixes {
		m[p] = &loaded{}
	}
	return m
}()

// IsPrefix reports whether prefix is one of the built-in sets.
func IsPrefix(prefix string) bool {
	_, ok := sets[prefix]
	return ok
}

// packData is a set's embedded pack (a string pointing into the binary: nothing is copied).
func packData(prefix string) (string, error) {
	d, ok := packs[prefix]
	if !ok || *d == "" {
		return "", fmt.Errorf("the %s icon pack is missing from this build", prefix)
	}
	return *d, nil
}

func get(prefix string) (*pack, error) {
	l, ok := sets[prefix]
	if !ok {
		return nil, fmt.Errorf("%q is not an icon set HOPS includes", prefix)
	}
	l.once.Do(func() {
		data, err := packData(prefix)
		if err != nil {
			l.err = fmt.Errorf("read the %s icon pack: %w", prefix, err)
			return
		}
		l.p, l.err = openPack(prefix, data, true)
	})
	return l.p, l.err
}

// Problem is one set that couldn't be read: which set, and why (the why is for the log only).
type Problem struct {
	Prefix string
	Err    error
}

// Check verifies every embedded pack at start (its header, and the checksum of every byte a lookup
// reads), keeping nothing, and lists the sets that are missing or damaged: HOPS's start-up notice
// (api: iconSetsNotice). Empty when every set is whole.
func Check() []Problem {
	var out []Problem
	for _, p := range Prefixes {
		data, err := packData(p)
		if err == nil {
			_, err = openPack(p, data, true)
		}
		if err != nil {
			out = append(out, Problem{Prefix: p, Err: err})
		}
	}
	return out
}

// Count is how many visible icons the set holds (aliases and hidden icons left out), from its header.
func Count(prefix string) (int, error) {
	p, err := get(prefix)
	if err != nil {
		return 0, err
	}
	return p.visible, nil
}

// Subset is the Iconify JSON for the named icons of one set: each icon found (an alias with the icon
// it names), the set's default size, and "not_found" for the rest, as the Iconify API answers. Every
// alias chain was resolved when the pack was built, so an alias always names an icon itself.
func Subset(prefix string, names []string) ([]byte, error) {
	p, err := get(prefix)
	if err != nil {
		return nil, err
	}
	icons := map[string]json.RawMessage{}
	aliases := map[string]json.RawMessage{}
	notFound := []string{}
	for _, n := range names {
		i, ok := p.find(n)
		if !ok {
			notFound = append(notFound, n)
			continue
		}
		e := p.entry(i)
		if e.alias {
			if e.target < 0 || e.target >= p.entries {
				return nil, fmt.Errorf("the %s icon pack is damaged in this build (alias %q names no entry)", prefix, n)
			}
			target := p.entry(e.target)
			if target.alias {
				return nil, fmt.Errorf("the %s icon pack is damaged in this build (alias %q names another alias)", prefix, n)
			}
			body, err := p.body(target)
			if err != nil {
				return nil, err
			}
			tname := p.name(e.target)
			icons[tname] = body
			parent, _ := json.Marshal(map[string]string{"parent": tname})
			aliases[n] = parent
			continue
		}
		body, err := p.body(e)
		if err != nil {
			return nil, err
		}
		icons[n] = body
	}
	out := map[string]any{"prefix": prefix, "icons": icons}
	if len(aliases) > 0 {
		out["aliases"] = aliases
	}
	if p.width > 0 {
		out["width"] = p.width
	}
	if p.height > 0 {
		out["height"] = p.height
	}
	if len(notFound) > 0 {
		out["not_found"] = notFound
	}
	return json.Marshal(out)
}

// Visible is every icon of the set a person can pick (aliases and hidden icons left out), A–Z as the pack keeps
// them. Each name is read in place from the embedded pack (no copy of the set).
func Visible(prefix string) ([]string, error) {
	p, err := get(prefix)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, p.visible)
	for i := 0; i < p.entries; i++ {
		if e := p.entry(i); e.alias || e.hidden {
			continue
		}
		out = append(out, p.name(i))
	}
	return out, nil
}
