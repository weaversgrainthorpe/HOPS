package store

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Fix round 26 (review R24-3, R24-1): every upgrade failure ends with what to do.

// Every failure a step of the upgrade can end in says what to do: the kinds fail() words, for any error a step gives.
func TestEveryUpgradeFailureSaysWhatToDo(t *testing.T) {
	u := &upgrade{release: "3.2.0"}
	for _, kind := range []string{UpgradeFailUnreadable, UpgradeFailBackup, UpgradeFailConvert} {
		for _, err := range []error{errors.New("disk I/O error"), failure("HOPS couldn't read its old table of icons, so it changed nothing and keeps your data as it was", "reading icons", errors.New("x"))} {
			f := u.fail(kind, err)
			if f.ToDo == "" || !strings.HasSuffix(f.Plain(), f.ToDo) {
				t.Errorf("%s (%v): no step to take: %q", kind, err, f.Plain())
			}
		}
	}
}

// Every failure upgrade.go words itself (an &UpgradeFailure{…} literal) gives its ToDo.
func TestEveryUpgradeFailureLiteralHasItsToDo(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "upgrade.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if id, ok := lit.Type.(*ast.Ident); !ok || id.Name != "UpgradeFailure" {
			return true
		}
		seen++
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "ToDo" {
					return true
				}
			}
		}
		// fail() fills in its ToDo by kind (the test above).
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Kind" {
					if v, ok := kv.Value.(*ast.Ident); ok && v.Name == "kind" {
						return true
					}
				}
			}
		}
		t.Errorf("%s: an UpgradeFailure with no ToDo", fset.Position(lit.Pos()))
		return true
	})
	if seen < 5 {
		t.Fatalf("only %d UpgradeFailure literals found: the test read nothing it could check", seen)
	}
}

// Dashboards in no form any HOPS wrote: the page says how to put back a backup, with the button's name, and what
// happens then (owner's ruling R24-1, 2026-12-08: Restore works while an upgrade has failed).
func TestUnreadableDashboardsSayHowToPutBackABackup(t *testing.T) {
	db := openTest(t)
	if _, err := db.Exec(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO config (id, data) VALUES (1, 'not json')`); err != nil {
		t.Fatal(err)
	}
	_, err := FindForm(context.Background(), db)
	var uf *UpgradeFailure
	if !errors.As(err, &uf) {
		t.Fatalf("%v", err)
	}
	plain := uf.Plain()
	for _, want := range []string{"on Settings › Backups, click " + database.RestoreButton, "HOPS restarts, puts that backup in place, and then tries the upgrade again"} {
		if !strings.Contains(plain, want) {
			t.Errorf("%q lacks %q", plain, want)
		}
	}
}
