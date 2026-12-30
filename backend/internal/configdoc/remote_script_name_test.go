package configdoc

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// oldScriptTileName is the old name of the remote script tile, also over a line's end (in a comment too), over 2
// strings joined with +, or with markup or a hyphen in it.
var oldScriptTileName = regexp.MustCompile(`(?i)\bssh(?:[\s*/-]|<[^>]*>|["'\x60]\s*\+\s*["'\x60])+scripts?\b`)

// shortScriptTileName is "script tile", with the "remote" before it (group 1) when it is there: without it, it is a
// second name for the same tile. A space, a line's end, a + that joins 2 strings or markup parts its words, so
// an identifier (script_tiles, not-a-script-tile) is never one.
var shortScriptTileName = regexp.MustCompile(`(?i)(\bremote(?:[\s*/]|<[^>]*>|["'\x60]\s*\+\s*["'\x60])+)?\bscript(?:[\s*/]|<[^>]*>|["'\x60]\s*\+\s*["'\x60])+tiles?\b`)

// Owner, 2026-12-30 (Task 8.78; tenet 12, R6 one name per idea): the tile that runs a script through the HOPS helper is
// a "Remote script" tile everywhere: it uses no SSH, and SSH is the name of the tile that opens your SSH app. No Go
// file of HOPS or its helper (tests aside) and no doc a reader reads says its old name, or "script tile" without
// "remote".
func TestTheRemoteScriptTileHasOneName(t *testing.T) {
	top := filepath.Join("..", "..", "..")
	var files []string
	for _, root := range []string{"backend", "helper"} {
		err := filepath.WalkDir(filepath.Join(top, root), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return err
		})
		if err != nil {
			t.Fatalf("reading %s: %v", root, err)
		}
	}
	if len(files) < 300 {
		t.Fatalf("found only %d Go files", len(files))
	}
	// The docs a reader reads: the guides at the top of the repo, and the public site (docs/*.html).
	site, err := filepath.Glob(filepath.Join(top, "docs", "*.html"))
	if err != nil || len(site) == 0 {
		t.Fatalf("no site pages found: %v", err)
	}
	docs := site
	for _, d := range []string{"USER_GUIDE.md", "README.md", "QUICKSTART.md", "DEPLOY.md", "DEPLOY-DETAILS.md",
		"SECURITY.md", "CHANGELOG.md", "ROADMAP.md", "CONTRIBUTING.md"} {
		docs = append(docs, filepath.Join(top, d))
	}
	for _, p := range append(files, docs...) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if filepath.Base(p) == "CHANGELOG.md" { // the releases before 3.2 said what they said
			if i := strings.Index(text, "\n## [3.1.0]"); i > 0 {
				text = text[:i]
			}
		}
		for _, at := range oldScriptTileName.FindAllStringIndex(text, -1) {
			t.Errorf("%s:%d says %q: the tile's name is Remote script", filepath.ToSlash(p),
				strings.Count(text[:at[0]], "\n")+1, text[at[0]:at[1]])
		}
		for _, at := range shortScriptTileName.FindAllStringSubmatchIndex(text, -1) {
			if at[2] < 0 {
				t.Errorf("%s:%d says %q: the tile's name is a remote script tile", filepath.ToSlash(p),
					strings.Count(text[:at[0]], "\n")+1, text[at[0]:at[1]])
			}
		}
	}
	t.Logf("read %d Go files and %d docs", len(files), len(docs))
}

// The short name is found however it is written; the full name, the script itself and identifiers are left alone.
func TestTheShortScriptTileNameIsFound(t *testing.T) {
	short := func(s string) bool {
		m := shortScriptTileName.FindStringSubmatch(s)
		return m != nil && m[1] == ""
	}
	for _, s := range []string{"A script tile", "Script tiles", "a note or script\n// tile", "**script** tile", "<b>script</b> tile",
		"as every script \"+\n\t\t\t\"tile"} {
		if !short(s) {
			t.Errorf("not found: %q", s)
		}
	}
	for _, s := range []string{"a remote script tile", "Remote script tiles", "a remote\n\t// script tile", "a remote script\n// tile",
		"a remote \"+\n\t\"script tile",
		"**Remote script** tile", "Run script", "script_tiles", "not-a-script-tile", "ScriptTileAt"} {
		if short(s) {
			t.Errorf("found, and it isn't the short name: %q", s)
		}
	}
}
