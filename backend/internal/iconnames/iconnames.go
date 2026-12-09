// Package iconnames knows every real icon name in the Iconify collections HOPS bundles (mdi,
// simple-icons, Font Awesome Free's fa6-solid, fa6-regular and fa6-brands, and iconoir), so a saved icon name can be checked before it is stored (Task 80 fix round 1, C5):
// "mdi:nope" is well formed but draws nothing. The list is names.txt.gz, written by the frontend's
// scripts/generate-icon-bundle.mjs (npm run icons:bundle) from the same data as the icon editor's
// type-ahead, and checked by its --check.
package iconnames

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

//go:embed names.txt.gz
var packed []byte

// Prefixes are the collections the list holds: a name with another prefix can't be checked here.
// They are the sets HOPS includes, written once in iconsets.Prefixes.
var Prefixes = iconsets.Prefixes

var (
	once  sync.Once
	names map[string]struct{}
	err   error
)

func load() {
	zr, e := gzip.NewReader(bytes.NewReader(packed))
	if e != nil {
		err = fmt.Errorf("read the icon names list: %w", e)
		return
	}
	defer zr.Close()
	m := make(map[string]struct{}, 20000)
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			m[line] = struct{}{}
		}
	}
	if e := sc.Err(); e != nil {
		err = fmt.Errorf("read the icon names list: %w", e)
		return
	}
	if len(m) == 0 {
		err = fmt.Errorf("the icon names list is empty")
		return
	}
	names = m
}

// Checked reports whether name's prefix is one the list holds.
func Checked(name string) bool {
	prefix, _, ok := strings.Cut(name, ":")
	if !ok {
		return false
	}
	for _, p := range Prefixes {
		if p == prefix {
			return true
		}
	}
	return false
}

// Known reports whether name ("mdi:server") is a real icon of a collection the list holds. The error
// is set only when the embedded list itself can't be read (a broken build): callers must say so,
// never treat it as "not known" quietly.
func Known(name string) (bool, error) {
	once.Do(load)
	if err != nil {
		return false, err
	}
	_, ok := names[name]
	return ok, nil
}
