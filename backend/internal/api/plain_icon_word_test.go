package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Owner O3 (2026-12-07; review 3.6c list r10, R10-11; tenet 12, R6 one name per idea): HOPS's fallback icon is "the
// plain icon" everywhere. No text HOPS shows (any string in the server's code) and no doc a reader reads says "generic
// icon".
func TestTheFallbackIconIsThePlainIconEverywhere(t *testing.T) {
	read := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, perr := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if perr != nil {
			return perr
		}
		read++
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.Contains(strings.ToLower(lit.Value), "generic icon") {
				t.Errorf("%s: %s", p, lit.Value)
			}
			return true
		})
		return nil
	})
	if err != nil || read < 100 {
		t.Fatalf("read %d Go files: %v", read, err)
	}
	for _, doc := range []string{"USER_GUIDE.md", "README.md", "QUICKSTART.md", "DEPLOY.md", "CHANGELOG.md"} {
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
		if strings.Contains(strings.ToLower(text), "generic icon") {
			t.Errorf("%s says \"generic icon\"", doc)
		}
	}
}
