package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The new schema's removed_pictures.reason list (store.RemovalReasons) holds exactly the kinds the
// picture copy writes today, until the phase that moves the picture copy onto the store package. The
// kinds are read from this package's own source (every why* constant whose value is a kind, a word
// with no spaces), so a kind added here without the store's list fails, with no third typed copy.
func TestRemovalReasonsMatchTheStoreList(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var kinds, sentences []string
	files := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatalf("%s can't be read: %v", e.Name(), err)
		}
		files++
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, sp := range g.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if !strings.HasPrefix(n.Name, "why") || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						t.Errorf("%s isn't a plain text constant, so this test can't read it", n.Name)
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(v, " ") {
						sentences = append(sentences, n.Name) // a sentence for the admin, not a kind
					} else {
						kinds = append(kinds, v)
					}
				}
			}
		}
	}
	if len(kinds) == 0 {
		t.Fatalf("no why* kinds found in %d files: the test read nothing", files)
	}
	there := slices.Clone(store.RemovalReasons)
	slices.Sort(kinds)
	slices.Sort(there)
	if !slices.Equal(kinds, there) {
		t.Errorf("the picture copy's kinds %v differ from store.RemovalReasons %v", kinds, there)
	}
	t.Logf("%d kinds from %d files (%d why* sentences left aside: %v)", len(kinds), files, len(sentences), sentences)
}
