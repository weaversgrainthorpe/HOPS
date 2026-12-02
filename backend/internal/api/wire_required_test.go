package api

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The required-field principle (controller's ruling, 2026-12-01, after review step 17 finding 2): every field the read
// always sends is `wire:"required"`, so a save that leaves it out is refused by name; a field the read leaves out at
// its default stays optional, absent meaning that default. Three lists must agree, field for field, on every type of
// the dashboard's tree:
//   - Go's required set: the fields tagged `wire:"required"` (what MissingField refuses);
//   - what the read always sends: every field written without omitempty; and each required key is present in every
//     read case that holds its type (read_cases.generated.json);
//   - the browser's required keys: the generated wire.ts interface's fields without "?".
//
// A field added to one list and not the others fails here, naming the type and the field.
func TestWireRequiredAgrees(t *testing.T) {
	types := map[string]reflect.Type{}
	var walk func(rt reflect.Type)
	walk = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || types[rt.Name()] != nil {
			return
		}
		types[rt.Name()] = rt
		for i := 0; i < rt.NumField(); i++ {
			walk(rt.Field(i).Type)
		}
	}
	walk(reflect.TypeOf(store.Dashboard{}))
	if len(types) < 10 {
		t.Fatalf("only %d types in the dashboard's tree", len(types))
	}

	ts := tsRequired(t)
	always := readAlwaysSends(t)
	// The read cases must really hold the tree, or the read leg below checks nothing: never only logged.
	for _, must := range []string{"Dashboard", "Tab", "Item"} {
		if _, ok := always[must]; !ok {
			t.Fatalf("no read case holds a %s (read_cases.generated.json): the read leg would check nothing", must)
		}
	}
	for name, rt := range types {
		goReq, written := map[string]bool{}, map[string]bool{}
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.Anonymous {
				continue // Look: its own type, checked as one
			}
			key, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.Tag.Get("wire") == "required" {
				goReq[key] = true
			}
			if !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero") {
				written[key] = true
			}
		}
		agree(t, name, "Go's required tags", goReq, "the fields the read always writes", written)
		tsKeys, ok := ts[name]
		if !ok {
			t.Errorf("%s: no generated interface in wire.ts", name)
		} else {
			agree(t, name, "Go's required tags", goReq, "wire.ts's required keys", tsKeys)
		}
		if sent, ok := always[name]; ok {
			// Every required key is in every read case (a case may also happen to hold an optional key each time).
			for k := range goReq {
				if !sent[k] {
					t.Errorf("%s: %q is required, but a read case leaves it out", name, k)
				}
			}
		} else {
			t.Logf("%s: no read case holds one (checked against the written fields and wire.ts only)", name)
		}
	}
}

func agree(t *testing.T, typ, aName string, a map[string]bool, bName string, b map[string]bool) {
	t.Helper()
	var onlyA, onlyB []string
	for k := range a {
		if !b[k] {
			onlyA = append(onlyA, k)
		}
	}
	for k := range b {
		if !a[k] {
			onlyB = append(onlyB, k)
		}
	}
	sort.Strings(onlyA)
	sort.Strings(onlyB)
	if len(onlyA) > 0 || len(onlyB) > 0 {
		t.Errorf("%s: %s has %v that %s doesn't; %s has %v that %s doesn't", typ, aName, onlyA, bName, bName, onlyB, aName)
	}
}

// tsRequired is each generated interface's own required keys (those without "?"), by its Go type's name.
func tsRequired(t *testing.T) map[string]map[string]bool {
	t.Helper()
	src, err := os.ReadFile("../../../frontend/src/lib/generated/wire.ts")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?s)/\*\* Go: store\.(\w+) \*/\nexport interface \w+(?: extends [\w, ]+)? \{(.*?)\n\}`)
	field := regexp.MustCompile(`^\s*(\w+)(\??):`)
	out := map[string]map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		keys := map[string]bool{}
		for _, line := range strings.Split(m[2], "\n") {
			if f := field.FindStringSubmatch(line); f != nil && f[2] == "" {
				keys[f[1]] = true
			}
		}
		out[m[1]] = keys
	}
	return out
}

// readAlwaysSends is, for each type the read cases hold, the keys present in every one of them (the dashboard's
// read-only fields, WireDashboard's own, left out).
func readAlwaysSends(t *testing.T) map[string]map[string]bool {
	t.Helper()
	raw, err := os.ReadFile("testdata/read_cases.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Wire []map[string]any `json:"wire"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{}
	add := func(typ string, v any) {
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		keys := map[string]bool{}
		for k := range obj {
			keys[k] = true
		}
		if prev, ok := out[typ]; ok {
			for k := range prev {
				if !keys[k] {
					delete(prev, k)
				}
			}
			return
		}
		out[typ] = keys
	}
	list := func(v any) []any { l, _ := v.([]any); return l }
	obj := func(v any) map[string]any { o, _ := v.(map[string]any); return o }
	var item func(v any)
	item = func(v any) {
		it := obj(v)
		add("Item", it)
		if p, ok := it["placement"]; ok {
			add("Placement", p)
		}
		for part, typ := range map[string]string{"folder": "Folder", "link": "Link", "note": "Note", "script": "Script"} {
			if p, ok := it[part]; ok {
				add(typ, p)
			}
		}
		if f := obj(it["folder"]); f != nil {
			if m, ok := f["maxTiles"]; ok {
				add("MaxTiles", m)
			}
			if b, ok := f["background"]; ok {
				add("Background", b)
			}
			for _, x := range list(f["items"]) {
				item(x)
			}
		}
		for _, u := range list(obj(it["link"])["upCodes"]) {
			add("CodeRange", u)
		}
	}
	for _, c := range cases {
		for _, d := range c.Wire {
			dash := map[string]any{}
			for k, v := range d {
				dash[k] = v
			}
			for _, k := range store.DashboardAnswerOnly() {
				delete(dash, k)
			}
			add("Dashboard", dash)
			if h, ok := d["header"]; ok {
				add("Header", h)
			}
			if s, ok := d["settings"]; ok {
				add("DashSettings", s)
			}
			if b, ok := d["background"]; ok {
				add("Background", b)
			}
			for _, tv := range list(d["tabs"]) {
				tab := obj(tv)
				add("Tab", tab)
				if b, ok := tab["background"]; ok {
					add("Background", b)
				}
				for _, x := range list(tab["items"]) {
					item(x)
				}
			}
		}
	}
	return out
}
