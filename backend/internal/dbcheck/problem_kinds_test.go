package dbcheck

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

// The database file's state is named only by the Physical* constants: a bare "damaged", "sound" or
// "unchecked" set on, compared with, or switched on a Physical field is refused here, so the
// browser's generated copy (PHYSICAL_STATES) can't drift from what the check really uses. It reads the
// packages that set a check's Physical: the store's check, and the old database package's (until it goes, b6b).
func TestPhysicalStates_NoBareStrings(t *testing.T) {
	pkgs := map[string]*ast.Package{}
	for _, dir := range []string{"../store", "../database"} {
		got, err := parser.ParseDir(token.NewFileSet(), dir, func(fi fs.FileInfo) bool {
			return !strings.HasSuffix(fi.Name(), "_test.go")
		}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			t.Fatalf("%s: no Go files read", dir)
		}
		for name, p := range got {
			pkgs[dir+"/"+name] = p
		}
	}
	isPhysical := func(e ast.Expr) bool {
		s, ok := e.(*ast.SelectorExpr)
		return ok && s.Sel.Name == "Physical"
	}
	isString := func(e ast.Expr) bool {
		l, ok := e.(*ast.BasicLit)
		return ok && l.Kind == token.STRING
	}
	for name, p := range pkgs {
		for fname, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BinaryExpr:
					if (isPhysical(x.X) && isString(x.Y)) || (isPhysical(x.Y) && isString(x.X)) {
						t.Errorf("%s/%s: a Physical compared with a bare string", name, fname)
					}
				case *ast.AssignStmt:
					for i, l := range x.Lhs {
						if isPhysical(l) && i < len(x.Rhs) && isString(x.Rhs[i]) {
							t.Errorf("%s/%s: a Physical set to a bare string", name, fname)
						}
					}
				case *ast.KeyValueExpr:
					if k, ok := x.Key.(*ast.Ident); ok && k.Name == "Physical" && isString(x.Value) {
						t.Errorf("%s/%s: Physical: a bare string", name, fname)
					}
				case *ast.SwitchStmt:
					if x.Tag != nil && isPhysical(x.Tag) {
						for _, s := range x.Body.List {
							for _, e := range s.(*ast.CaseClause).List {
								if isString(e) {
									t.Errorf("%s/%s: a case on Physical with a bare string", name, fname)
								}
							}
						}
					}
				}
				return true
			})
		}
	}
}
