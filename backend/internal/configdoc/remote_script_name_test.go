package configdoc

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// oldScriptTileName is the old name of the remote script tile, also over a line's end (in a comment too) or with
// markup or a hyphen in it.
var oldScriptTileName = regexp.MustCompile(`(?i)\bssh(?:[\s*/-]|<[^>]*>)+scripts?\b`)

// Owner, 2026-12-30 (Task 8.78; tenet 12, R6 one name per idea): the tile that runs a script through the HOPS helper is
// a "Remote script" tile everywhere: it uses no SSH, and SSH is the name of the tile that opens your SSH app. No Go
// file of HOPS or its helper (tests aside) and no doc a reader reads says its old name.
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
	}
	t.Logf("read %d Go files and %d docs", len(files), len(docs))
}
