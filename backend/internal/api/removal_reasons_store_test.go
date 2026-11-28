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

// whyKinds reads every why* name declared in the files: a text constant with no spaces is a kind; one
// with spaces is a sentence for the admin. Anything it can't read as one or the other (a why* declared
// with var, a constant with no value of its own, a value that isn't plain text) is a problem, never
// skipped.
func whyKinds(files map[string]*ast.File) (kinds, sentences, problems []string) {
	for name, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || (g.Tok != token.CONST && g.Tok != token.VAR) {
				continue
			}
			for _, sp := range g.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if !strings.HasPrefix(n.Name, "why") {
						continue
					}
					switch {
					case g.Tok == token.VAR:
						problems = append(problems, name+": "+n.Name+" is a var; a why* kind must be a text constant")
						continue
					case i >= len(vs.Values):
						problems = append(problems, name+": "+n.Name+" has no value of its own; give it its text")
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						problems = append(problems, name+": "+n.Name+" isn't a plain text constant, so it can't be read")
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err != nil {
						problems = append(problems, name+": "+n.Name+": "+err.Error())
						continue
					}
					if strings.Contains(v, " ") {
						sentences = append(sentences, n.Name)
					} else {
						kinds = append(kinds, v)
					}
				}
			}
		}
	}
	return kinds, sentences, problems
}

func parsePlanted(t *testing.T, src string) map[string]*ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "planted.go", "package api\n\n"+src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*ast.File{"planted.go": f}
}

func TestWhyKindsSaysWhatItCantRead(t *testing.T) {
	for _, src := range []string{
		`var whyPlanted = "planted"`,
		"const (\n\twhyA = \"a\"\n\twhyB\n)",
		`const whyJoined = "a" + "b"`,
	} {
		if _, _, problems := whyKinds(parsePlanted(t, src)); len(problems) == 0 {
			t.Errorf("a why* it can't read went by without a word:\n%s", src)
		}
	}
	kinds, sentences, problems := whyKinds(parsePlanted(t, "const (\n\twhyGood = \"good\"\n\twhyWords = \"Two words\"\n)\nconst other = 1"))
	if len(problems) != 0 || !slices.Equal(kinds, []string{"good"}) || !slices.Equal(sentences, []string{"whyWords"}) {
		t.Errorf("a clean sample: kinds %v, sentences %v, problems %v", kinds, sentences, problems)
	}
}

// The new schema's removed_pictures.reason list (store.RemovalReasons) holds exactly the kinds the
// picture copy writes today, until the phase that moves the picture copy onto the store package. The
// kinds are read from this package's own source, so a kind added here without the store's list fails,
// with no third typed copy.
func TestRemovalReasonsMatchTheStoreList(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatalf("%s can't be read: %v", e.Name(), err)
		}
		files[e.Name()] = f
	}
	kinds, sentences, problems := whyKinds(files)
	for _, p := range problems {
		t.Error(p)
	}
	if len(kinds) == 0 {
		t.Fatalf("no why* kinds found in %d files: the test read nothing", len(files))
	}
	there := slices.Clone(store.RemovalReasons)
	slices.Sort(kinds)
	slices.Sort(there)
	if !slices.Equal(kinds, there) {
		t.Errorf("the picture copy's kinds %v differ from store.RemovalReasons %v", kinds, there)
	}
	t.Logf("%d kinds from %d files (%d why* sentences left aside: %v)", len(kinds), len(files), len(sentences), sentences)
}
