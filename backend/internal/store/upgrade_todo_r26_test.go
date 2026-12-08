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

// A rejected upgrade (owner, 2026-12-08: "if they cannot be fixed the import (upgrade) is rejected"; no
// Restore-while-failed): dashboards in no form any HOPS wrote, none at all, or data the conversion can't take, all say
// one thing: the data is unchanged, and the HOPS the admin had before still opens it; and they ask for a report, which
// the page words once, with where HOPS's log is (review R26-7: never a second request inside the step).
func TestARejectedUpgradeSaysTheOlderHOPSStillOpensTheData(t *testing.T) {
	refused := func(setup string) *UpgradeFailure {
		t.Helper()
		db := openTest(t)
		if _, err := db.Exec(setup); err != nil {
			t.Fatal(err)
		}
		_, err := FindForm(context.Background(), db)
		var uf *UpgradeFailure
		if !errors.As(err, &uf) {
			t.Fatalf("%s: %v", setup, err)
		}
		return uf
	}
	u := &upgrade{release: "3.2.0"}
	for name, uf := range map[string]*UpgradeFailure{
		"not json":  refused(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT); INSERT INTO config VALUES (1, 'not json')`),
		"no row":    refused(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT)`),
		"no config": refused(`CREATE TABLE icons (id TEXT)`),
		"convert":   u.fail(UpgradeFailConvert, errors.New("a tile with no kind")),
	} {
		plain := uf.Plain()
		if !strings.HasSuffix(plain, "Start the HOPS you had before again: it still opens your data") {
			t.Errorf("%s: %q doesn't say the HOPS you had before still opens your data", name, plain)
		}
		for _, never := range []string{"Restore", "Settings ›", "report", database.RestoreButton} {
			if strings.Contains(uf.ToDo, never) {
				t.Errorf("%s: the step %q has %q", name, uf.ToDo, never)
			}
		}
		if !uf.AsksForReport() {
			t.Errorf("%s: no report asked for: %q", name, plain)
		}
	}
}
