package database

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strconv"
	"strings"
	"testing"
)

// Every Problem* constant of this package is in BackupProblemKinds (the browser's generated copy
// is made from it), each once: a new problem kind can't be left out of the browser's words.
func TestBackupProblemKinds_ListEveryProblemConstant(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, v := range BackupProblemKinds {
		if listed[v] {
			t.Errorf("%q is listed twice", v)
		}
		listed[v] = true
	}
	found := 0
	for _, p := range pkgs {
		for _, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				vs, ok := n.(*ast.ValueSpec)
				if !ok {
					return true
				}
				for i, name := range vs.Names {
					if !strings.HasPrefix(name.Name, "Problem") || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, _ := strconv.Unquote(lit.Value)
					found++
					if !listed[v] {
						t.Errorf("%s (%q) is not in BackupProblemKinds", name.Name, v)
					}
				}
				return true
			})
		}
	}
	if found == 0 || found != len(BackupProblemKinds) {
		t.Errorf("found %d Problem constants, BackupProblemKinds has %d", found, len(BackupProblemKinds))
	}
}
