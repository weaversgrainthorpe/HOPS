package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Every key HOPS's own code reads from the settings (Text, Int, Bool) or follows (Subscribe) has a
// column to read, and is read as the kind it is. The real settings panic on any other key, so a job
// that asked for one would stop HOPS the first time it ran; this test asks each one first.
//
// It reads HOPS's own Go source for every such call, and makes the same call on real settings. A call
// whose key is worked out while HOPS runs must be one of the few listed in settingKeyTables, each
// with the whole table its key comes from, and every key of that table is asked.
func TestEverySettingReadHasAColumn(t *testing.T) {
	_, _, _ = setupTestRouterInDir(t, t.TempDir()) // quiets the log the way every api test does
	live := testLiveSettings(t, nil, nil)
	keyOf := settingKeyConstants(t)

	ask := func(where, method, key string) {
		t.Helper()
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("%s: %s(%q) can't be answered: %v", where, method, key, p)
			}
		}()
		switch method {
		case "Text":
			live.Text(key)
		case "Int":
			live.Int(key)
		case "Bool":
			live.Bool(key)
		case "Subscribe":
			live.Subscribe(key, func() {})
		}
	}

	calls, tablesUsed, otherNames := 0, map[string]bool{}, map[string]int{}
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		// The settings package's own code (the definitions, the old service, the test reader) names its
		// keys without "settings.", and reads none of its own accord. The store's settings files pass a
		// caller's key along (a key worked out while HOPS runs), so there only a call that names its key
		// is asked.
		if strings.HasPrefix(rel, "internal/settings/") {
			return nil
		}
		passesKeysAlong := strings.HasPrefix(rel, "internal/store/settings_")
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method := sel.Sel.Name
			if !(method == "Subscribe" && len(call.Args) == 2) && !((method == "Text" || method == "Int" || method == "Bool") && len(call.Args) == 1) {
				return true
			}
			where := fmt.Sprintf("%s:%d", rel, fset.Position(call.Pos()).Line)
			// A call that names its key (settings.KeyXxx) is a settings read whatever the code calls its
			// reader (r.settings, svc, s, live, …): the call is what is matched, never the name.
			if name, constant := settingKeyName(call.Args[0]); constant {
				calls++
				if !settingsReceiver(sel.X) {
					otherNames[rel]++
				}
				key, known := keyOf[name]
				if !known {
					t.Errorf("%s: settings.%s is no setting key", where, name)
					return true
				}
				ask(where, method, key)
				return true
			}
			// A key worked out while HOPS runs can only be told from any other Text/Int/Bool call by
			// what the code calls its reader.
			if passesKeysAlong || !settingsReceiver(sel.X) {
				return true
			}
			calls++
			arg := exprText(call.Args[0])
			table, listed := settingKeyTables[filepath.ToSlash(filepath.Dir(rel))+" "+arg]
			if !listed {
				t.Errorf("%s: %s(%s) reads a key worked out while HOPS runs, from a table this test doesn't know. "+
					"Add the table to settingKeyTables so every key in it is asked.", where, method, arg)
				return true
			}
			tablesUsed[filepath.ToSlash(filepath.Dir(rel))+" "+arg] = true
			keys := table(method)
			if len(keys) == 0 {
				t.Errorf("%s: the table for %s is empty", where, arg)
			}
			for _, key := range keys {
				ask(where, method, key)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Zero found is a failed search, not a pass.
	if calls < 40 {
		t.Fatalf("found only %d settings reads in HOPS's code: the search no longer sees them", calls)
	}
	// Two readers the search once passed over, because their code calls its settings "s": the recovery
	// page's sign-in limit and the port kept for the recovery page. Seeing them proves the call is matched.
	for _, file := range []string{"cmd/hops/main.go", "internal/store/settings_service.go"} {
		if otherNames[file] == 0 {
			t.Errorf("no settings read under another name found in %s: the search no longer sees a reader by its call", file)
		}
	}
	for name := range settingKeyTables {
		if !tablesUsed[name] {
			t.Errorf("settingKeyTables lists %q, which no code reads any more: remove it", name)
		}
	}
}

// settingKeyTables: the reads whose key is worked out while HOPS runs, as "<folder> <the key's
// expression>", each with every key that expression can be.
var settingKeyTables = map[string]func(method string) []string{
	// A dashboard's own setting falls back to its global one: every global key the table names.
	// Each is read as text; the amounts among them (the three passed to toInt) also as numbers.
	"internal/configdoc gk": func(method string) []string {
		var keys []string
		for _, gk := range configdoc.SettingKeys {
			if d, _ := settings.Lookup(gk); method == "Int" && (d.Type == "bool" || len(d.Enum) > 0) {
				continue
			}
			keys = append(keys, gk)
		}
		return keys
	},
	// The largest upload of each kind.
	"internal/api k.upload.key":         uploadKindKeys,
	"internal/api uploadIcon.key":       uploadKindKeys,
	"internal/api uploadBackground.key": uploadKindKeys,
	"internal/api uploadImport.key":     uploadKindKeys,
	"internal/api uploadBackup.key":     uploadKindKeys,
	"internal/api kind.key":             uploadKindKeys,
	// The syslog sender follows each of its settings.
	"cmd/hops key": func(string) []string { return SyslogKeys },
}

func uploadKindKeys(string) []string {
	return []string{uploadBackground.key, uploadIcon.key, uploadImport.key, uploadBackup.key}
}

// settingsReceiver: x is what HOPS's code calls its settings where the key is worked out while HOPS runs
// (r.settings, o.settings, svc, settingsSvc). A call that names its key is matched whatever x is.
func settingsReceiver(x ast.Expr) bool {
	name := ""
	switch v := x.(type) {
	case *ast.Ident:
		name = v.Name
	case *ast.SelectorExpr:
		name = v.Sel.Name
	}
	return name == "settings" || name == "svc" || name == "settingsSvc"
}

// settingKeyName: e is settings.KeyXxx (the constant's name).
func settingKeyName(e ast.Expr) (string, bool) {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "settings" || !strings.HasPrefix(sel.Sel.Name, "Key") {
		return "", false
	}
	return sel.Sel.Name, true
}

func exprText(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprText(v.X) + "." + v.Sel.Name
	}
	return fmt.Sprintf("%T", e)
}

// settingKeyConstants is every Key constant of the settings package, by name, read from its source,
// and checked against the definitions (so a constant with no definition is caught here too).
func settingKeyConstants(t *testing.T) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "settings", "settings.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 || !strings.HasPrefix(spec.Names[0].Name, "Key") {
			return true
		}
		if lit, ok := spec.Values[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if v, err := strconv.Unquote(lit.Value); err == nil {
				out[spec.Names[0].Name] = v
			}
		}
		return true
	})
	if len(out) < len(settings.Definitions) {
		t.Fatalf("read %d Key constants from settings.go, fewer than the %d definitions", len(out), len(settings.Definitions))
	}
	return out
}
