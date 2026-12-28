package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// genericWord is the fallback icon called anything but "the plain icon" (review 3.6c list r11, R11-10: "generic one"
// and "generic picture" too, not only the exact phrase).
var genericWord = regexp.MustCompile(`(?i)generic (icon|one|picture)`)

// Owner O3 (2026-12-07; review 3.6c list r10, R10-11; tenet 12, R6 one name per idea): HOPS's fallback icon is "the
// plain icon" everywhere. No text HOPS shows (any string in the server's code) and no doc a reader reads says "generic
// icon".
func TestTheFallbackIconIsThePlainIconEverywhere(t *testing.T) {
	// Every Go file of the server: internal/ and cmd/ (review 3.6c list r11, R11-10).
	read := 0
	for _, root := range []string{"..", filepath.Join("..", "..", "cmd")} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			f, perr := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if perr != nil {
				return perr
			}
			read++
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && genericWord.MatchString(lit.Value) {
					t.Errorf("%s: %s", p, lit.Value)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("reading %s: %v", root, err)
		}
	}
	if read < 100 {
		t.Fatalf("read %d Go files", read)
	}
	// The docs a reader reads: the guides at the top of the repo, and the public site (docs/*.html).
	docs := []string{"USER_GUIDE.md", "README.md", "QUICKSTART.md", "DEPLOY.md", "DEPLOY-DETAILS.md", "CHANGELOG.md"}
	site, err := filepath.Glob(filepath.Join("..", "..", "..", "docs", "*.html"))
	if err != nil || len(site) == 0 {
		t.Fatalf("no site pages found: %v", err)
	}
	for _, p := range site {
		docs = append(docs, filepath.Join("docs", filepath.Base(p)))
	}
	for _, doc := range docs {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", doc))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if doc == "CHANGELOG.md" { // the releases before 3.2 said what they said
			if i := strings.Index(text, "\n## [3.1.0]"); i > 0 {
				text = text[:i]
			}
		}
		if m := genericWord.FindString(text); m != "" {
			t.Errorf("%s says %q", doc, m)
		}
	}
	t.Logf("read %d Go files (internal/ and cmd/) and %d docs (%d of them site pages)", read, len(docs), len(site))
}
