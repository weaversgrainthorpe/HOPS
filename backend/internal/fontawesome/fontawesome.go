// Package fontawesome holds Font Awesome Free (icons CC BY 4.0, by Fonticons, Inc.) as three Iconify
// sets, fa6-solid, fa6-regular and fa6-brands, built into the HOPS binary so every one of their icons
// draws with no internet (Task 144). The sets are the @iconify-json/fa6-* packages' icons.json files,
// unchanged and gzipped, written by the frontend's scripts/generate-icon-bundle.mjs (npm run
// icons:bundle) and checked by its --check.
//
// The page never carries them: it asks for the icons it shows (GET /api/icons/iconify/<prefix>.json
// ?icons=a,b), and Subset answers in the Iconify API's own form. A set is read into memory the first
// time it is asked for, and kept.
package fontawesome

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

//go:embed sets/*.json.gz
var setsFS embed.FS

// Prefixes are the three sets, in the order the icon lists show them.
var Prefixes = []string{"fa6-solid", "fa6-regular", "fa6-brands"}

// MaxIcons is how many icons one request may ask for (a page asks for what it shows, in batches).
const MaxIcons = 200

// set is one Iconify set as stored: each icon's and alias's JSON as it is in the file.
type set struct {
	Prefix  string                     `json:"prefix"`
	Icons   map[string]json.RawMessage `json:"icons"`
	Aliases map[string]json.RawMessage `json:"aliases"`
	Width   json.RawMessage            `json:"width,omitempty"`
	Height  json.RawMessage            `json:"height,omitempty"`
	// visible is how many icons are not hidden (what the icon lists count).
	visible int
}

type loaded struct {
	once sync.Once
	s    *set
	err  error
}

var sets = func() map[string]*loaded {
	m := map[string]*loaded{}
	for _, p := range Prefixes {
		m[p] = &loaded{}
	}
	return m
}()

// IsPrefix reports whether prefix is one of the Font Awesome sets.
func IsPrefix(prefix string) bool {
	_, ok := sets[prefix]
	return ok
}

func get(prefix string) (*set, error) {
	l, ok := sets[prefix]
	if !ok {
		return nil, fmt.Errorf("%q is not a Font Awesome set", prefix)
	}
	l.once.Do(func() { l.s, l.err = read(prefix) })
	return l.s, l.err
}

func read(prefix string) (*set, error) {
	packed, err := setsFS.ReadFile("sets/" + prefix + ".json.gz")
	if err != nil {
		return nil, fmt.Errorf("read the %s icons: %w", prefix, err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("read the %s icons: %w", prefix, err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read the %s icons: %w", prefix, err)
	}
	var s set
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("read the %s icons: %w", prefix, err)
	}
	if s.Prefix != prefix || len(s.Icons) == 0 {
		return nil, fmt.Errorf("the %s icons are missing or damaged in this build", prefix)
	}
	for _, body := range s.Icons {
		var h struct {
			Hidden bool `json:"hidden"`
		}
		if json.Unmarshal(body, &h) == nil && !h.Hidden {
			s.visible++
		}
	}
	return &s, nil
}

// Count is how many visible icons the set holds (aliases and hidden icons left out).
func Count(prefix string) (int, error) {
	s, err := get(prefix)
	if err != nil {
		return 0, err
	}
	return s.visible, nil
}

// Subset is the Iconify JSON for the named icons of one set: each icon found (an alias with the icon
// it points at), the set's default size, and "not_found" for the rest, as the Iconify API answers.
func Subset(prefix string, names []string) ([]byte, error) {
	s, err := get(prefix)
	if err != nil {
		return nil, err
	}
	icons := map[string]json.RawMessage{}
	aliases := map[string]json.RawMessage{}
	notFound := []string{}
	for _, n := range names {
		if body, ok := s.Icons[n]; ok {
			icons[n] = body
			continue
		}
		// An alias (an old name) points at its parent icon, perhaps through another alias.
		cur, found := n, false
		for hops := 0; hops < 8; hops++ {
			a, ok := s.Aliases[cur]
			if !ok {
				break
			}
			aliases[cur] = a
			var p struct {
				Parent string `json:"parent"`
			}
			if json.Unmarshal(a, &p) != nil || p.Parent == "" {
				break
			}
			if body, ok := s.Icons[p.Parent]; ok {
				icons[p.Parent] = body
				found = true
				break
			}
			cur = p.Parent
		}
		if !found {
			delete(aliases, n)
			notFound = append(notFound, n)
		}
	}
	out := map[string]any{"prefix": prefix, "icons": icons}
	if len(aliases) > 0 {
		out["aliases"] = aliases
	}
	if len(s.Width) > 0 {
		out["width"] = s.Width
	}
	if len(s.Height) > 0 {
		out["height"] = s.Height
	}
	if len(notFound) > 0 {
		out["not_found"] = notFound
	}
	return json.Marshal(out)
}
