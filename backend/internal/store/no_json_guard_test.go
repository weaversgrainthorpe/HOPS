package store

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The no-json-in-database guard (design §2.0: "No JSON in any column (the only JSON is in files that travel: exports,
// backup archives' manifest)"; the owner's approval, 2026-12-15; scripts/check-tenets.sh runs it,
// scripts/lib/tenet_guards.py reads the GUARD-* lines and each `no-json-in-database:` line).
//
//  1. The store imports encoding/json only in the files of jsonFiles, each with its reason. A store file that imports
//     it and isn't listed is a breach; so is a listed file that no longer imports it (the list never keeps a stale
//     reason).
//  2. No value made by JSON reaches the database: in every Go package of backend/ (tests aside), a value that comes
//     from json.Marshal or json.MarshalIndent, from what a json.Encoder wrote, or from a json.RawMessage, is never an
//     argument of Exec, ExecContext, Query, QueryContext, QueryRow or QueryRowContext, nor of a function that hands
//     its arguments on to one of those.
//
// Why a Go syntax-tree check and not a source scan: a line-by-line scan sees names, so `b, _ := json.Marshal(v)` then
// `args = append(args, string(b))` then `tx.Exec(q, args...)` is three unrelated lines to it, and renaming `b` hides
// it. This check follows each value by the variable it is (the parser's own resolution of each name, not its
// spelling), through assignments, conversions, appends, slices, struct and map writes, ranges and closures, until
// nothing more is reached; a function that returns such a value makes its callers' results such values too (in
// its package, or called from another one by its package's name); and a function that passes its own arguments to
// the database is a door to the database too. It sees only the source, not the types, so it is cautious: a
// variable a JSON value touched once counts as JSON from then on.
//
// What it can't see (said on the guard's "not covered" line too): a JSON value passed through a struct field, a
// channel, a map or an interface to a function that reads it from there and writes it; a method called on another
// package's value (only package-level functions are followed across packages); a value built by hand to look like
// JSON (fmt.Sprintf(`{"a":%q}`, x)); SQL run through an interface the code doesn't call by one of the six names;
// the tests.

// jsonFiles are the store's files that may import encoding/json, each with why: every one reads or writes a file
// that travels, or reads what an older HOPS kept as JSON to convert it. None of them writes JSON to the database.
var jsonFiles = map[string]string{
	"backup_archive.go":     "a backup archive's own manifest (manifest.json), the one JSON a backup carries (design §2.0)",
	"datafolder.go":         "reads the files an older HOPS kept beside its database (backgrounds.json, the attic's index.json, backups/.notices.json, a backup's .images.json) to convert them at the upgrade",
	"import.go":             "reads an export file, which is JSON, at import",
	"import_old.go":         "reads an older HOPS's export file (HOPS 2, 3.0, 3.1), which is JSON, at import",
	"old_safety_backup.go":  "writes the safety backup of older data in the older form, with its record of pictures (<name>.images.json) that the upgrade reads and converts",
	"oldtables_entries.go":  "reads the lists an older HOPS kept as JSON text in its tables, to convert them at the upgrade",
	"oldtables_settings.go": "reads the lists an older HOPS kept as JSON text in app_settings, to convert them at the upgrade",
	"outside_once.go":       "copies an older dashboards document in memory (a JSON round trip) before the one-time copy of outside pictures reads it",
	"restore_convert.go":    "reads the JSON an older backup holds, to convert it at its restore",
	"settings_service.go":   "gives the trusted proxies to the settings' own check (settings.CheckValue) as the JSON list it reads; never stored",
	"unknown_field.go":      "reads a dashboard as the page sent it (JSON) to name a field HOPS doesn't know",
	"upgrade.go":            "reads an older HOPS's dashboards document (JSON in its config table) to convert it at the upgrade",
}

// sqlDoors are the database/sql methods that send their arguments to the database.
var sqlDoors = map[string]bool{"Exec": true, "ExecContext": true, "Query": true, "QueryContext": true,
	"QueryRow": true, "QueryRowContext": true}

// jsonPkg is one Go package's non-test files, parsed.
type jsonPkg struct {
	path  string // its import path, relative to the module ("internal/store")
	files map[string]*ast.File
}

// jsonFlow follows JSON values through the packages given.
type jsonFlow struct {
	fset *token.FileSet
	pkgs []*jsonPkg
	// returnsJSON: functions with a result that is a JSON value, and which (a mask: bit i, result i), by
	// "<pkg path>.<Func>", or "<pkg path>.(<Method>)" for a method (by its name in its package).
	returnsJSON map[string]uint64
	// passes: functions whose results (a mask) are reached from their arguments, keyed as returnsJSON: a JSON value
	// given to one makes those results JSON values.
	passes map[string]uint64
	// doors: functions that hand an argument on to the database, keyed as returnsJSON.
	doors map[string]uint64
	// variadic: doors whose last argument is a list (…): every argument from there on is that one.
	variadic map[string]int
	// counts for the coverage line
	sources, sinks int
}

// parseJSONPkgs parses every non-test Go file under root (the module's folder), by package folder. files, when not
// nil, replaces the disk: relative path → source (the canaries).
func parseJSONPkgs(fset *token.FileSet, root string, files map[string]string) ([]*jsonPkg, int, error) {
	byDir := map[string]*jsonPkg{}
	n := 0
	add := func(rel, src string) error {
		f, err := parser.ParseFile(fset, rel, src, parser.ParseComments)
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		p := byDir[dir]
		if p == nil {
			p = &jsonPkg{path: dir, files: map[string]*ast.File{}}
			byDir[dir] = p
		}
		p.files[rel] = f
		n++
		return nil
	}
	if files != nil {
		for rel, src := range files {
			if err := add(rel, src); err != nil {
				return nil, 0, err
			}
		}
	} else {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if name := d.Name(); path != root && (name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return add(filepath.ToSlash(rel), string(b))
		})
		if err != nil {
			return nil, 0, err
		}
	}
	var out []*jsonPkg
	for _, p := range byDir {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, n, nil
}

// importName is the name file f uses for the package at path ("" when it doesn't import it).
func importName(f *ast.File, path string) string {
	for _, s := range f.Imports {
		p, err := strconv.Unquote(s.Path.Value)
		if err != nil || p != path {
			continue
		}
		if s.Name != nil {
			return s.Name.Name
		}
		return path[strings.LastIndex(path, "/")+1:]
	}
	return ""
}

// modulePrefix is HOPS's module path: an import of one of its packages is modulePrefix + the package's folder.
const modulePrefix = "github.com/weaversgrainthorpe/HOPS/"

// varKey is a variable's identity: the parser's object for it, else (a package-level name from another file) its
// package and name.
func varKey(pkg string, id *ast.Ident) any {
	if id.Obj != nil {
		return id.Obj
	}
	return pkg + "#" + id.Name
}

// place is what a value is kept in: a variable, or a field of one (path ".a.b"). An element (x[i]), a pointer's
// target (*x) and an address (&x) are kept in x itself.
type jsonPlace struct {
	root any
	path string
}

// jsonPlaceOf is the place e names (ok false: e names none, a call's result say).
func jsonPlaceOf(pkg string, e ast.Expr) (jsonPlace, bool) {
	switch v := e.(type) {
	case *ast.Ident:
		if v.Name == "_" {
			return jsonPlace{}, false
		}
		return jsonPlace{root: varKey(pkg, v)}, true
	case *ast.SelectorExpr:
		p, ok := jsonPlaceOf(pkg, v.X)
		if !ok {
			return p, false
		}
		p.path += "." + v.Sel.Name
		return p, true
	case *ast.IndexExpr:
		return jsonPlaceOf(pkg, v.X)
	case *ast.SliceExpr:
		return jsonPlaceOf(pkg, v.X)
	case *ast.StarExpr:
		return jsonPlaceOf(pkg, v.X)
	case *ast.UnaryExpr:
		return jsonPlaceOf(pkg, v.X)
	case *ast.ParenExpr:
		return jsonPlaceOf(pkg, v.X)
	}
	return jsonPlace{}, false
}

// holds: p, or a place p is inside (x for x.a.b), is marked.
func jsonHolds(marked map[jsonPlace]bool, p jsonPlace) bool {
	for {
		if marked[p] {
			return true
		}
		i := strings.LastIndex(p.path, ".")
		if i < 0 {
			return false
		}
		p.path = p.path[:i]
	}
}

// funcKey names the function a call calls, as returnsJSON and doors key it ("" when it can't be told).
func (fl *jsonFlow) funcKey(pkg *jsonPkg, f *ast.File, call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return pkg.path + "." + fn.Name
	case *ast.SelectorExpr:
		if x, ok := fn.X.(*ast.Ident); ok && x.Obj == nil {
			for _, s := range f.Imports {
				p, _ := strconv.Unquote(s.Path.Value)
				if !strings.HasPrefix(p, modulePrefix) {
					continue
				}
				name := p[strings.LastIndex(p, "/")+1:]
				if s.Name != nil {
					name = s.Name.Name
				}
				if name == x.Name {
					return strings.TrimPrefix(p, modulePrefix) + "." + fn.Sel.Name
				}
			}
		}
		if t := typeOf(fn.X); t != "" {
			return pkg.path + ".(" + t + "." + fn.Sel.Name + ")"
		}
		return pkg.path + ".(*." + fn.Sel.Name + ")" // a method of a value whose type isn't read here: any type's
	}
	return ""
}

// typeOf is the name of the type of the variable e, when the source says it where e is declared: a parameter or
// receiver (x *T), a var with its type, or x := T{…} / &T{…}. "" when it can't be told.
func typeOf(e ast.Expr) string {
	id, ok := e.(*ast.Ident)
	if !ok || id.Obj == nil {
		return ""
	}
	switch d := id.Obj.Decl.(type) {
	case *ast.Field:
		return typeName(d.Type)
	case *ast.ValueSpec:
		if d.Type != nil {
			return typeName(d.Type)
		}
		for i, n := range d.Names {
			if n.Name == id.Name && i < len(d.Values) && len(d.Values) == len(d.Names) {
				return litType(d.Values[i])
			}
		}
	case *ast.AssignStmt:
		for i, l := range d.Lhs {
			if n, ok := l.(*ast.Ident); ok && n.Name == id.Name && len(d.Lhs) == len(d.Rhs) {
				return litType(d.Rhs[i])
			}
		}
	}
	return ""
}

// typeName is a type's own name in this package (T for T and *T); "" for any other type.
func typeName(t ast.Expr) string {
	switch v := t.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return typeName(v.X)
	}
	return ""
}

// litType is the type a composite value is written as (T{…}, &T{…}); "" for anything else.
func litType(e ast.Expr) string {
	if u, ok := e.(*ast.UnaryExpr); ok {
		e = u.X
	}
	if c, ok := e.(*ast.CompositeLit); ok {
		return typeName(c.Type)
	}
	return ""
}

// wildcard is a method's key for a call whose value's type isn't read: "<pkg>.(*.<Method>)" (every type's method of
// that name counts); "" for a function.
func wildcard(key string) string {
	i := strings.Index(key, ".(")
	if i < 0 || !strings.HasSuffix(key, ")") {
		return ""
	}
	inner := key[i+2 : len(key)-1]
	j := strings.LastIndex(inner, ".")
	return key[:i] + ".(*." + inner[j+1:] + ")"
}

// isImported: e is a package's name in f (os in os.WriteFile), not a variable.
func isImported(f *ast.File, e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok || id.Obj != nil {
		return false
	}
	for _, s := range f.Imports {
		p, _ := strconv.Unquote(s.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if s.Name != nil {
			name = s.Name.Name
		}
		if name == id.Name {
			return true
		}
	}
	return false
}

// declKey is a function declaration's key.
func declKey(pkg *jsonPkg, d *ast.FuncDecl) string {
	if d.Recv != nil && len(d.Recv.List) == 1 {
		return pkg.path + ".(" + typeName(d.Recv.List[0].Type) + "." + d.Name.Name + ")"
	}
	return pkg.path + "." + d.Name.Name
}

// isSource: the call makes a JSON value (json.Marshal, json.MarshalIndent, json.RawMessage(…)).
func isSource(call *ast.CallExpr, jsonName string) bool {
	if jsonName == "" {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == jsonName && x.Obj == nil &&
		(sel.Sel.Name == "Marshal" || sel.Sel.Name == "MarshalIndent" || sel.Sel.Name == "RawMessage")
}

// writtenBy is the writer a JSON call writes into: json.NewEncoder(w) → w; json.Compact/Indent/HTMLEscape(dst, …) → dst.
func writtenBy(call *ast.CallExpr, jsonName string) ast.Expr {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || jsonName == "" || len(call.Args) == 0 {
		return nil
	}
	if x, ok := sel.X.(*ast.Ident); !ok || x.Name != jsonName || x.Obj != nil {
		return nil
	}
	switch sel.Sel.Name {
	case "NewEncoder", "Compact", "Indent", "HTMLEscape":
		return call.Args[0]
	}
	return nil
}

// results is which results of the call are JSON values, as a mask (bit i: result i): json.Marshal's and
// json.MarshalIndent's first (the second is its error), a json.RawMessage conversion, and what returnsJSON says of a
// function of HOPS's.
func (fl *jsonFlow) results(pkg *jsonPkg, f *ast.File, jsonName string, call *ast.CallExpr) uint64 {
	if isSource(call, jsonName) {
		return 1
	}
	return fl.returnsJSON[fl.funcKey(pkg, f, call)]
}

// keeps are the standard functions whose result is their arguments' value, reworked: a JSON value in, a JSON value
// out ("pkg.Func"; the builtin append as "append").
var keeps = map[string]bool{"append": true, "fmt.Sprint": true, "fmt.Sprintf": true, "fmt.Sprintln": true,
	"fmt.Append": true, "fmt.Appendf": true, "strings.Join": true, "strings.TrimSpace": true, "strings.Trim": true,
	"strings.TrimPrefix": true, "strings.TrimSuffix": true, "strings.ReplaceAll": true, "strings.Replace": true,
	"strings.ToLower": true, "strings.ToUpper": true, "strings.Clone": true, "strings.Repeat": true, "bytes.Clone": true,
	"bytes.TrimSpace": true, "bytes.Join": true, "bytes.NewBuffer": true, "bytes.NewBufferString": true,
	"bytes.NewReader": true, "strings.NewReader": true, "sql.Named": true, "sql.NullString": true,
	"base64.StdEncoding.EncodeToString": true, "hex.EncodeToString": true, "string": true}

// keepsMethods are the methods whose result is their value's: buf.String(), buf.Bytes().
var keepsMethods = map[string]bool{"String": true, "Bytes": true, "Clone": true}

// isConversion: the call converts its one argument to a type (string(b), []byte(s), any(x), MyText(s)): its value
// is the argument's.
func isConversion(call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		if fn.Obj != nil {
			return fn.Obj.Kind == ast.Typ
		}
		switch fn.Name {
		case "string", "any", "byte", "rune":
			return true
		}
	case *ast.ArrayType, *ast.InterfaceType, *ast.MapType:
		return true
	case *ast.ParenExpr:
		return true
	}
	return false
}

// stdName is "pkg.Func" for a call of a package's function, or "pkg.Var.Func" (base64.StdEncoding.EncodeToString).
func stdName(f *ast.File, call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		if fn.Obj == nil {
			return fn.Name
		}
	case *ast.SelectorExpr:
		if isImported(f, fn.X) {
			return fn.X.(*ast.Ident).Name + "." + fn.Sel.Name
		}
		if inner, ok := fn.X.(*ast.SelectorExpr); ok && isImported(f, inner.X) {
			return inner.X.(*ast.Ident).Name + "." + inner.Sel.Name + "." + fn.Sel.Name
		}
	}
	return ""
}

// callJSON is which results of the call are JSON values, as a mask: what it makes (results), and its first result
// when it only reworks a JSON value it is given (a conversion, a standard function of keeps, a method of keepsMethods
// on a JSON value, or a function of HOPS's whose result is reached from its arguments).
func (fl *jsonFlow) callJSON(pkg *jsonPkg, f *ast.File, jsonName string, marked map[jsonPlace]bool, call *ast.CallExpr) uint64 {
	mask := fl.results(pkg, f, jsonName, call)
	argsJSON := func() bool {
		for _, a := range call.Args {
			if fl.tainted(pkg, f, jsonName, marked, a) {
				return true
			}
		}
		return false
	}
	switch {
	case isConversion(call), keeps[stdName(f, call)]:
		if argsJSON() {
			mask |= 1
		}
	default:
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && keepsMethods[sel.Sel.Name] && !isImported(f, sel.X) &&
			fl.tainted(pkg, f, jsonName, marked, sel.X) {
			mask |= 1
		}
		if p := fl.passes[fl.funcKey(pkg, f, call)]; p != 0 && argsJSON() {
			mask |= p
		}
	}
	return mask
}

// tainted: e holds a JSON value (a marked place, or a call whose result is one: callJSON). A call's arguments are
// read only through callJSON: a JSON value given to a function that reads it (json.Unmarshal, a parser) is not its
// result.
func (fl *jsonFlow) tainted(pkg *jsonPkg, f *ast.File, jsonName string, marked map[jsonPlace]bool, e ast.Expr) bool {
	if e == nil {
		return false
	}
	hit := false
	ast.Inspect(e, func(n ast.Node) bool {
		if hit {
			return false
		}
		switch v := n.(type) {
		case *ast.FuncLit:
			return false // a function value is not its body's values
		case *ast.Ident, *ast.SelectorExpr:
			if p, ok := jsonPlaceOf(pkg.path, v.(ast.Expr)); ok && jsonHolds(marked, p) {
				hit = true
			}
		case *ast.CallExpr:
			hit = fl.callJSON(pkg, f, jsonName, marked, v)&1 != 0
			return false
		}
		return !hit
	})
	return hit
}

// nestedReturns are the return statements of the function literals inside body: they return from those, not from
// the function being followed.
func nestedReturns(body *ast.BlockStmt) map[*ast.ReturnStmt]bool {
	out := map[*ast.ReturnStmt]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			ast.Inspect(lit.Body, func(m ast.Node) bool {
				if r, ok := m.(*ast.ReturnStmt); ok {
					out[r] = true
				}
				return true
			})
		}
		return true
	})
	return out
}

// mark follows a function body from the marked places until nothing more is reached, and answers which of its
// results are JSON values (a mask, as results). visit, when not nil, is called for each call met, with the marks
// complete. named are the function's named results (for a bare return).
func (fl *jsonFlow) mark(pkg *jsonPkg, f *ast.File, jsonName string, body *ast.BlockStmt, named []*ast.Ident,
	marked map[jsonPlace]bool, visit func(call *ast.CallExpr)) (returns uint64) {
	if body == nil {
		return 0
	}
	set := func(e ast.Expr) bool {
		if p, ok := jsonPlaceOf(pkg.path, e); ok && !marked[p] {
			marked[p] = true
			return true
		}
		return false
	}
	inner := nestedReturns(body)
	for changed := true; changed; {
		changed = false
		ast.Inspect(body, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt:
				if call, ok := v.Rhs[0].(*ast.CallExpr); ok && len(v.Rhs) == 1 && len(v.Lhs) > 1 {
					// a, err := f(…): the results the call makes JSON, or reworks from a JSON value it is given.
					mask := fl.callJSON(pkg, f, jsonName, marked, call)
					for i, l := range v.Lhs {
						if mask&(1<<uint(i)) != 0 {
							changed = set(l) || changed
						}
					}
					break
				}
				for i, r := range v.Rhs {
					if fl.tainted(pkg, f, jsonName, marked, r) {
						if len(v.Lhs) == len(v.Rhs) {
							changed = set(v.Lhs[i]) || changed
						} else {
							for _, l := range v.Lhs {
								changed = set(l) || changed
							}
						}
					}
				}
			case *ast.ValueSpec:
				if len(v.Values) == 1 && len(v.Names) > 1 {
					if call, ok := v.Values[0].(*ast.CallExpr); ok {
						mask := fl.callJSON(pkg, f, jsonName, marked, call)
						for i, l := range v.Names {
							if mask&(1<<uint(i)) != 0 {
								changed = set(l) || changed
							}
						}
					}
					break
				}
				for i, r := range v.Values {
					if fl.tainted(pkg, f, jsonName, marked, r) && i < len(v.Names) {
						changed = set(v.Names[i]) || changed
					}
				}
			case *ast.RangeStmt:
				if fl.tainted(pkg, f, jsonName, marked, v.X) {
					if v.Key != nil {
						changed = set(v.Key) || changed
					}
					if v.Value != nil {
						changed = set(v.Value) || changed
					}
				}
			case *ast.CallExpr:
				if w := writtenBy(v, jsonName); w != nil {
					changed = set(w) || changed
				}
				// A JSON value written into a writer or builder (buf.Write(b), sb.WriteString(s), fmt.Fprint(w, s),
				// io.Copy(w, r)) makes the writer JSON too.
				if sel, ok := v.Fun.(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "Write") && !isImported(f, sel.X) {
					for _, a := range v.Args {
						if fl.tainted(pkg, f, jsonName, marked, a) {
							changed = set(sel.X) || changed
						}
					}
				}
				if sel, ok := v.Fun.(*ast.SelectorExpr); ok && (strings.HasPrefix(sel.Sel.Name, "Fprint") || sel.Sel.Name == "Copy") &&
					len(v.Args) > 1 {
					for _, a := range v.Args[1:] {
						if fl.tainted(pkg, f, jsonName, marked, a) {
							changed = set(v.Args[0]) || changed
						}
					}
				}
			case *ast.ReturnStmt:
				if inner[v] {
					break
				}
				if len(v.Results) == 0 {
					for i, nm := range named {
						if p, ok := jsonPlaceOf(pkg.path, nm); ok && jsonHolds(marked, p) {
							returns |= 1 << uint(i)
						}
					}
					break
				}
				if call, ok := v.Results[0].(*ast.CallExpr); ok && len(v.Results) == 1 {
					returns |= fl.callJSON(pkg, f, jsonName, marked, call) // return f(…): f's results, as they are
				}
				for i, r := range v.Results {
					if fl.tainted(pkg, f, jsonName, marked, r) {
						returns |= 1 << uint(i)
					}
				}
			}
			return true
		})
	}
	if visit != nil {
		ast.Inspect(body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				visit(c)
			}
			return true
		})
	}
	return returns
}

// namedResults are a function's named results, in order (nil when they aren't named).
func namedResults(t *ast.FuncType) []*ast.Ident {
	var out []*ast.Ident
	if t.Results == nil {
		return nil
	}
	for _, fld := range t.Results.List {
		if len(fld.Names) == 0 {
			return nil
		}
		out = append(out, fld.Names...)
	}
	return out
}

// isDoor: the call sends its arguments to the database (one of the six database/sql methods, or a function that
// hands its arguments on to one).
func (fl *jsonFlow) isDoor(pkg *jsonPkg, f *ast.File, call *ast.CallExpr) bool {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sqlDoors[sel.Sel.Name] {
		return true
	}
	return fl.doors[fl.funcKey(pkg, f, call)] != 0
}

// each calls fn for every function declaration of every package, with its file and that file's name for json.
func (fl *jsonFlow) each(fn func(pkg *jsonPkg, f *ast.File, jsonName string, d *ast.FuncDecl)) {
	for _, p := range fl.pkgs {
		names := make([]string, 0, len(p.files))
		for n := range p.files {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			f := p.files[n]
			jsonName := importName(f, "encoding/json")
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					fn(p, f, jsonName, fd)
				}
			}
		}
	}
}

// findings is every place a JSON value reaches the database, as "file:line: …".
func (fl *jsonFlow) findings() []string {
	fl.returnsJSON, fl.passes, fl.doors, fl.variadic = map[string]uint64{}, map[string]uint64{}, map[string]uint64{}, map[string]int{}
	// The functions that return JSON, and the doors: both until nothing more is learnt (a helper of a helper).
	for changed := true; changed; {
		changed = false
		fl.each(func(pkg *jsonPkg, f *ast.File, jsonName string, d *ast.FuncDecl) {
			key := declKey(pkg, d)
			if m := fl.mark(pkg, f, jsonName, d.Body, namedResults(d.Type), map[jsonPlace]bool{}, nil); m&^fl.returnsJSON[key] != 0 {
				fl.returnsJSON[key] |= m
				if w := wildcard(key); w != "" {
					fl.returnsJSON[w] |= m
				}
				changed = true
			}
			if d.Type.Params == nil {
				return
			}
			// Its own arguments, followed as JSON would be, each on its own: one that reaches what a door sends to the
			// database makes this function a door at that argument. Its results reached from them: passes.
			var params []jsonPlace
			for _, fld := range d.Type.Params.List {
				if _, ok := fld.Type.(*ast.Ellipsis); ok {
					fl.variadic[key] = len(params)
					if w := wildcard(key); w != "" {
						fl.variadic[w] = len(params)
					}
				}
				for _, nm := range fld.Names {
					p, _ := jsonPlaceOf(pkg.path, nm)
					params = append(params, p)
				}
			}
			for i, p := range params {
				if i >= 64 || p.root == nil {
					continue
				}
				one := map[jsonPlace]bool{p: true}
				door := false
				reached := fl.mark(pkg, f, "", d.Body, namedResults(d.Type), one, func(c *ast.CallExpr) {
					if door || !fl.isDoor(pkg, f, c) {
						return
					}
					for _, a := range fl.values(pkg, f, c) {
						if fl.tainted(pkg, f, "", one, a) {
							door = true
						}
					}
				})
				if reached&^fl.passes[key] != 0 {
					fl.passes[key] |= reached
					if w := wildcard(key); w != "" {
						fl.passes[w] |= reached
					}
					changed = true
				}
				if bit := uint64(1) << uint(i); door && fl.doors[key]&bit == 0 {
					fl.doors[key] |= bit
					if w := wildcard(key); w != "" {
						fl.doors[w] |= bit
					}
					changed = true
				}
			}
		})
	}
	var out []string
	fl.sources, fl.sinks = 0, 0
	fl.each(func(pkg *jsonPkg, f *ast.File, jsonName string, d *ast.FuncDecl) {
		marked := map[jsonPlace]bool{}
		fl.mark(pkg, f, jsonName, d.Body, namedResults(d.Type), marked, func(c *ast.CallExpr) {
			if isSource(c, jsonName) || writtenBy(c, jsonName) != nil {
				fl.sources++
			}
			if !fl.isDoor(pkg, f, c) {
				return
			}
			fl.sinks++
			for _, a := range fl.values(pkg, f, c) {
				if fl.tainted(pkg, f, jsonName, marked, a) {
					pos := fl.fset.Position(c.Pos())
					out = append(out, fmt.Sprintf("%s:%d: a value made by JSON is sent to the database here (in %s): "+
						"no column holds JSON (design §2.0); store the list as rows of its own table, or the value as its own columns",
						pos.Filename, pos.Line, d.Name.Name))
					return
				}
			}
		})
	})
	sort.Strings(out)
	return out
}

// values are the arguments of a call that go to the database: for the six database/sql methods, all but the context;
// for a door of HOPS's, those that reach one of them.
func (fl *jsonFlow) values(pkg *jsonPkg, f *ast.File, c *ast.CallExpr) []ast.Expr {
	if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sqlDoors[sel.Sel.Name] {
		if strings.HasSuffix(sel.Sel.Name, "Context") && len(c.Args) > 0 {
			return c.Args[1:] // the query text and its values, not the context
		}
		return c.Args
	}
	key := fl.funcKey(pkg, f, c)
	mask, last := fl.doors[key], -1
	if v, ok := fl.variadic[key]; ok {
		last = v
	}
	var out []ast.Expr
	for i, a := range c.Args {
		j := i
		if last >= 0 && j > last {
			j = last
		}
		if j < 64 && mask&(uint64(1)<<uint(j)) != 0 {
			out = append(out, a)
		}
	}
	return out
}

// importFindings is every store file that imports encoding/json against the list: unlisted, or listed and no
// longer importing it.
func importFindings(files map[string]*ast.File, list map[string]string) (out []string, importing int) {
	seen := map[string]bool{}
	for rel, f := range files {
		name := filepath.Base(rel)
		if importName(f, "encoding/json") == "" {
			continue
		}
		importing++
		seen[name] = true
		if _, ok := list[name]; !ok {
			out = append(out, fmt.Sprintf("%s:1: the store imports encoding/json in a file not on the list of "+
				"files that may (jsonFiles in internal/store/no_json_guard_test.go): keep JSON out of the store, or ask the "+
				"owner to add the file with its reason", rel))
		}
	}
	for name := range list {
		if !seen[name] {
			out = append(out, fmt.Sprintf("internal/store/%s: on the list of files that may import encoding/json, "+
				"but it doesn't (or is gone): remove it from jsonFiles in internal/store/no_json_guard_test.go", name))
		}
	}
	sort.Strings(out)
	return out, importing
}

// jsonCheck runs both checks over the packages parsed from root (or the canary files).
func jsonCheck(root string, files map[string]string, list map[string]string) (found []string, fl *jsonFlow, nfiles, importing int, err error) {
	fl = &jsonFlow{fset: token.NewFileSet()}
	fl.pkgs, nfiles, err = parseJSONPkgs(fl.fset, root, files)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	found = fl.findings()
	for _, p := range fl.pkgs {
		if p.path == "internal/store" {
			more, n := importFindings(p.files, list)
			found = append(found, more...)
			importing = n
		}
	}
	return found, fl, nfiles, importing, nil
}

// named counts a map's functions, the wildcard keys aside.
func named(m map[string]uint64) int {
	n := 0
	for k, v := range m {
		if v != 0 && !strings.Contains(k, ".(*.") {
			n++
		}
	}
	return n
}

const canaryHead = "package store\n\nimport (\n\t\"bytes\"\n\t\"database/sql\"\n\t\"encoding/json\"\n)\n\nvar _ = bytes.MinRead\n\n"

func TestGuardNoJSONInDatabase(t *testing.T) {
	// G1: every planted breach is caught and every clean sample passes, by the same check the real code goes
	// through, before the real code is trusted to it.
	listed := map[string]string{"c.go": "the canary"}
	mustFlag := []struct{ why, src string }{
		{"a marshalled value sent to Exec", canaryHead + `func f(db *sql.DB, v any) { b, _ := json.Marshal(v); db.Exec("INSERT INTO t VALUES (?)", string(b)) }`},
		{"under another name, through an argument list, to ExecContext",
			canaryHead + `func f(tx *sql.Tx, v any) { payload, _ := json.MarshalIndent(v, "", " "); args := []any{1}; args = append(args, payload); tx.ExecContext(nil, "q", args...) }`},
		{"through a helper that returns it, to QueryRow",
			canaryHead + `func text(v any) string { b, _ := json.Marshal(v); return string(b) }
func f(db *sql.DB) { db.QueryRow("SELECT 1 WHERE ? = ?", 1, text(2)) }`},
		{"through a function that hands its arguments to the database",
			canaryHead + `type w struct{ tx *sql.Tx }
func (x *w) put(args ...any) { x.tx.Exec("q", args...) }
func f(x *w, v any) { s, _ := json.Marshal(v); x.put(1, s) }`},
		{"what an encoder wrote into a buffer",
			canaryHead + `func f(db *sql.DB, v any) { var buf bytes.Buffer; _ = json.NewEncoder(&buf).Encode(v); db.Exec("q", buf.String()) }`},
		{"json imported under another name",
			"package store\n\nimport (\n\t\"database/sql\"\n\tenc \"encoding/json\"\n)\n\n" +
				`func f(db *sql.DB, v any) { b, _ := enc.Marshal(v); db.Query("q", b) }`},
		{"inside a closure, through a struct field",
			canaryHead + `type row struct{ data string }
func f(db *sql.DB, v any) { var r row; b, _ := json.Marshal(v); r.data = string(b); do := func() { db.Exec("q", r.data) }; do() }`},
		{"a json.RawMessage sent to the database", canaryHead + `func f(db *sql.DB, raw []byte) { db.Exec("q", json.RawMessage(raw)) }`},
	}
	for _, c := range mustFlag {
		got, _, _, _, err := jsonCheck("", map[string]string{"internal/store/c.go": c.src}, listed)
		if err != nil {
			t.Fatalf("GUARD BROKEN: the canary %q can't be read: %v", c.why, err)
		}
		if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "is sent to the database") {
			t.Fatalf("GUARD BROKEN: the planted breach %q wasn't caught (found %v)", c.why, got)
		}
	}
	// A helper in another package that makes the JSON, called by its package's name.
	got, _, _, _, err := jsonCheck("", map[string]string{
		"internal/other/o.go": "package other\n\nimport \"encoding/json\"\n\nfunc Text(v any) string { b, _ := json.Marshal(v); return string(b) }\n",
		"internal/store/c.go": "package store\n\nimport (\n\t\"database/sql\"\n\n\t\"github.com/weaversgrainthorpe/HOPS/internal/other\"\n)\n\n" +
			`func f(db *sql.DB) { db.Exec("q", other.Text(1)) }`,
	}, map[string]string{})
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "internal/store/c.go:") {
		t.Fatalf("GUARD BROKEN: JSON made by another package's helper wasn't caught: %v %v", got, err)
	}
	// The list: a store file importing json that isn't on it, and an entry whose file no longer does.
	got, _, _, _, err = jsonCheck("", map[string]string{"internal/store/c.go": canaryHead + "var _ = json.Valid\n",
		"internal/store/d.go": "package store\n"}, map[string]string{"d.go": "x"})
	if err != nil || len(got) != 2 || !strings.Contains(got[0], "c.go:1: the store imports encoding/json in a file not on the list") ||
		!strings.Contains(got[1], "d.go: on the list") {
		t.Fatalf("GUARD BROKEN: the import list's canaries weren't caught as they must be: %v %v", got, err)
	}
	mustPass := []struct{ why, src string }{
		{"JSON written to a file, other values to the database",
			canaryHead + `func f(db *sql.DB, v any, id int) { b, _ := json.Marshal(v); _ = os_WriteFile("m.json", b); db.Exec("UPDATE t SET n = ? WHERE id = ?", 1, id) }
func os_WriteFile(string, []byte) error { return nil }`},
		{"a value read from JSON, then stored as plain text",
			canaryHead + `func f(db *sql.DB, raw []byte) { var name string; _ = json.Unmarshal(raw, &name); db.Exec("UPDATE t SET name = ?", name) }`},
		{"JSON given to a check only, the list stored as rows",
			canaryHead + `func f(db *sql.DB, cidrs []string) { b, _ := json.Marshal(cidrs); check(string(b)); for _, c := range cidrs { db.Exec("INSERT INTO p VALUES (?)", c) } }
func check(string) {}`},
		{"a variable only named like JSON", canaryHead + `func f(db *sql.DB) { jsonText := "plain"; db.Exec("q", jsonText) }`},
		{"a url's Query()", canaryHead + `type u struct{}
func (u) Query() map[string]string { return nil }
func f(x u, v any) { b, _ := json.Marshal(v); _ = b; _ = x.Query() }`},
	}
	for _, c := range mustPass {
		got, _, _, _, err := jsonCheck("", map[string]string{"internal/store/c.go": c.src}, listed)
		if err != nil || len(got) != 0 {
			t.Fatalf("GUARD BROKEN: the clean sample %q was flagged: %v %v", c.why, got, err)
		}
	}
	t.Log("GUARD-CANARY ok")

	// The real code: every package of backend/, tests aside.
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: backend/ can't be found: %v", err)
	}
	found, fl, nfiles, importing, err := jsonCheck(root, nil, jsonFiles)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the Go files can't be read: %v", err)
	}
	if nfiles == 0 || importing == 0 || fl.sinks == 0 {
		t.Fatalf("GUARD COULDN'T CHECK: read %d Go files, %d store files importing json, %d calls to the database: "+
			"nothing to check means nothing checked", nfiles, importing, fl.sinks)
	}
	for _, f := range found {
		t.Errorf("no-json-in-database: %s", f)
	}
	t.Logf("GUARD-COVERAGE %d Go files in %d packages of backend/ (tests aside): %d calls to the database checked, "+
		"%d places that make JSON followed, %d functions that return JSON, %d that rework what they are given, %d that "+
		"pass their arguments to the database; %d store files import encoding/json, against a list of %d with reasons",
		nfiles, len(fl.pkgs), fl.sinks, fl.sources, named(fl.returnsJSON), named(fl.passes), named(fl.doors), importing, len(jsonFiles))
}
