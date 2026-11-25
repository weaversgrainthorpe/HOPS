// Package iconsets holds every built-in Iconify icon set whole, inside the HOPS binary, so every one
// of their icons draws with no internet: Material Design Icons (mdi, Apache-2.0, by Pictogrammers),
// Simple Icons (simple-icons, CC0-1.0) and Font Awesome Free's fa6-solid, fa6-regular and fa6-brands
// (icons CC BY 4.0, by Fonticons, Inc.). Font Awesome came first (Task 144); Material Design and
// Simple Icons joined it in Task 171, when HOPS stopped fetching any icon from the internet. The sets
// are the @iconify-json/<prefix> packages' icons.json files, unchanged and gzipped, written by the
// frontend's scripts/generate-icon-bundle.mjs (npm run icons:bundle) and checked by its --check.
//
// The page carries only the few icons HOPS's own screens use (its offline bundle). For any other it
// asks HOPS (GET /api/icons/iconify/<prefix>.json?icons=a,b), and Subset answers in the Iconify API's
// own form. A set is read into memory the first time it is asked for, and kept; Check reads each one
// through once at start, without keeping it, so a damaged build is said at once.
package iconsets

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
)

//go:embed sets/*.json.gz
var setsFS embed.FS

// Prefixes are the sets, in the order the icon lists show them.
var Prefixes = []string{"mdi", "simple-icons", "fa6-solid", "fa6-regular", "fa6-brands"}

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
	}
	return prefix
}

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

// IsPrefix reports whether prefix is one of the built-in sets.
func IsPrefix(prefix string) bool {
	_, ok := sets[prefix]
	return ok
}

func get(prefix string) (*set, error) {
	l, ok := sets[prefix]
	if !ok {
		return nil, fmt.Errorf("%q is not an icon set HOPS includes", prefix)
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
	// Decoded straight from the stream, so the whole unpacked file is never held as well as the set.
	var s set
	if err := json.NewDecoder(zr).Decode(&s); err != nil {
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

// Check reads every embedded set through once (its gzip checksum, and that it is the set it says),
// keeping nothing, and says in plain words which sets are missing or damaged: HOPS's start-up notice
// (api: iconSetsNotice). nil when every set is whole.
func Check() error {
	var errs []error
	for _, p := range Prefixes {
		data, err := setsFS.ReadFile("sets/" + p + ".json.gz")
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && !missing {
			errs = append(errs, fmt.Errorf("the %s icons couldn't be read (%v)", Label(p), err))
			continue
		}
		if err := checkOne(p, data, !missing); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// checkOne checks one set's stored bytes: present, a whole gzip stream, and a JSON object whose
// first field names this set. Only the first field is decoded; the rest is read through for the
// checksum, so the check holds next to nothing in memory.
func checkOne(prefix string, packed []byte, present bool) error {
	label := Label(prefix)
	if !present {
		return fmt.Errorf("the %s icons are missing from this build", label)
	}
	damaged := func(why string) error { return fmt.Errorf("the %s icons are damaged in this build (%s)", label, why) }
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return damaged("not a packed file")
	}
	defer zr.Close()
	var head bytes.Buffer
	if _, err := io.CopyN(&head, zr, 64); err != nil && err != io.EOF {
		return damaged("unreadable")
	}
	if _, err := io.Copy(io.Discard, zr); err != nil {
		return damaged("its checksum doesn't match")
	}
	dec := json.NewDecoder(bytes.NewReader(head.Bytes()))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return damaged("not an icon set")
	}
	if k, err := dec.Token(); err != nil || k != "prefix" {
		return damaged("not an icon set")
	}
	if v, err := dec.Token(); err != nil || v != prefix {
		return damaged("it holds another set")
	}
	return nil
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
