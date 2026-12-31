package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The owner's rule for an upgrade (2026-12-08, superseding R24-1 "b": "this restore business is getting completely out
// of hand ... lets stop"): an upgrade that can't be made is rejected; the data is left as it was, and the HOPS the
// admin had before still opens it. Nothing of HOPS opens then but the "can't start" page: no Restore-while-failed.

// refusedUpgradeTextFiles are the files whose words the "can't start" page shows for a refused upgrade (the upgrade's What
// and ToDo, the safety backup's place, the start's own refusals).
var refusedUpgradeTextFiles = []string{
	filepath.Join("..", "store", "upgrade.go"),
	filepath.Join("..", "store", "oldtables.go"),
	filepath.Join("..", "store", "convert.go"),
	filepath.Join("..", "..", "cmd", "hops", "startup_upgrade.go"),
}

// sourceTexts is every string an upgrade's words can be made of in file: each constant, with the constants it is built
// from put in (another package's constant as «pkg.Name»), and each string literal on its own.
func sourceTexts(t *testing.T, file string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	exprs := map[string]ast.Expr{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			for i, n := range v.Names {
				if i < len(v.Values) {
					exprs[n.Name] = v.Values[i]
				}
			}
		}
	}
	var eval func(e ast.Expr, depth int) string
	eval = func(e ast.Expr, depth int) string {
		if depth > 20 {
			return ""
		}
		switch x := e.(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil {
				return s
			}
		case *ast.BinaryExpr:
			return eval(x.X, depth+1) + eval(x.Y, depth+1)
		case *ast.ParenExpr:
			return eval(x.X, depth+1)
		case *ast.Ident:
			if v, ok := exprs[x.Name]; ok {
				return eval(v, depth+1)
			}
		case *ast.SelectorExpr:
			if p, ok := x.X.(*ast.Ident); ok {
				return "«" + p.Name + "." + x.Sel.Name + "»"
			}
		}
		return ""
	}
	var out []string
	for _, e := range exprs {
		out = append(out, eval(e, 0))
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

// Settings isn't open while a start is refused, so no words of a refused upgrade name a Settings page or ask for Restore.
// The one text here that does is the report's, after an upgrade that went through (backupPlace).
func TestTheRefusedUpgradesWordsNameNoSettingsPage(t *testing.T) {
	const reports = `" on Settings › Backups`
	checked, reportsFound := 0, false
	for _, file := range refusedUpgradeTextFiles {
		for _, text := range sourceTexts(t, file) {
			checked++
			if text == reports {
				reportsFound = true
				continue
			}
			if strings.Contains(text, "Settings ›") || strings.Contains(text, "«dbcheck.RestoreButton»") {
				t.Errorf("%s: %q points at Settings, which isn't open while a start is refused", filepath.Base(file), text)
			}
		}
	}
	if checked < 50 || !reportsFound {
		t.Fatalf("read %d texts, the report's one among them: %v: the test read nothing it could check", checked, reportsFound)
	}
}
