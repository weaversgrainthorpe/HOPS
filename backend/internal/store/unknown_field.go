package store

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
)

// UnknownField finds the first field of raw (a dashboard as a page sent it) that the model doesn't have, and says
// where it is in the words a refusal uses ("the tile "A" on the "Main" tab"), so a refused save says what and
// where in one sentence (review #9). ok is false when every field is known.
func UnknownField(raw []byte) (field, where string, ok bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "", "", false
	}
	return unknownIn(v, reflect.TypeOf(Dashboard{}), "the dashboard", nil, nil, false)
}

// MissingField finds the first field the model marks `wire:"required"` (a yes/no that is always stored, decision 5,
// whose absent can't be told from false) that raw leaves out or sends as null, and says where, as UnknownField does.
// A save that leaves one out is refused: it is never read as false, empty or no tabs (an empty list is a value).
func MissingField(raw []byte) (field, where string, ok bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "", "", false
	}
	return unknownIn(v, reflect.TypeOf(Dashboard{}), "the dashboard", nil, nil, true)
}

// unknownIn walks v as t: missing false finds a key t doesn't have; missing true, a required field v leaves out.
func unknownIn(v any, t reflect.Type, where string, tab, item map[string]any, missing bool) (string, string, bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		if t.Kind() == reflect.Slice {
			list, _ := v.([]any)
			for _, x := range list {
				if f, w, ok := unknownIn(x, t.Elem(), where, tab, item, missing); ok {
					return f, w, ok
				}
			}
			return "", "", false
		}
		t = t.Elem()
	}
	obj, isObj := v.(map[string]any)
	if t.Kind() != reflect.Struct || !isObj {
		return "", "", false
	}
	switch t {
	case reflect.TypeOf(Tab{}):
		tab, item = obj, nil
		where = tabWhereRaw(obj)
	case reflect.TypeOf(Item{}):
		where = itemWhereRaw(tab, item, obj) // item, still the one above: the folder it is inside, if any
		item = obj
	}
	fields := map[string]reflect.Type{}
	collect(t, fields)
	if missing {
		for _, name := range requiredOf(t) {
			// null is left out too: Go reads it as empty, so "tabs": null would save a dashboard with nothing on it.
			if x, ok := obj[name]; !ok || x == nil {
				return name, where, true
			}
		}
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys) // the same field each time when there are several
	for _, k := range keys {
		x := obj[k]
		ft, known := fields[k]
		if !known {
			if missing {
				continue // UnknownField's to say
			}
			return k, where, true
		}
		if f, w, ok := unknownIn(x, ft, where, tab, item, missing); ok {
			return f, w, ok
		}
	}
	return "", "", false
}

// requiredOf is t's JSON names of the fields tagged `wire:"required"`, in order.
func requiredOf(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		if f := t.Field(i); f.Tag.Get("wire") == "required" {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			out = append(out, name)
		}
	}
	return out
}

// collect is t's JSON field names and types, embedded structs' included.
func collect(t reflect.Type, into map[string]reflect.Type) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			collect(f.Type, into)
			continue
		}
		if name == "-" || !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		into[name] = f.Type
	}
}

func rawString(o map[string]any, k string) string {
	s, _ := o[k].(string)
	return s
}

func tabWhereRaw(t map[string]any) string { return tabWhere(&Tab{Name: rawString(t, "name")}) }

func itemWhereRaw(t, folder, it map[string]any) string {
	i := &Item{Kind: rawString(it, "kind"), Name: rawString(it, "name")}
	if t == nil {
		t = map[string]any{}
	}
	var in *Item
	if folder != nil {
		in = &Item{Kind: KindFolder, Name: rawString(folder, "name")}
	}
	return itemWhere(&Tab{Name: rawString(t, "name")}, in, i)
}

// DashboardAnswerOnly is the fields a read sends beside the dashboard (WireDashboard's own, computed per read and
// never stored), from the struct itself: never a hand-kept list. The browser's twin is the generated
// WIRE_DASHBOARD_ANSWER_ONLY.
func DashboardAnswerOnly() []string {
	t := reflect.TypeOf(WireDashboard{})
	var out []string
	for i := 0; i < t.NumField(); i++ {
		if f := t.Field(i); !f.Anonymous {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			out = append(out, name)
		}
	}
	return out
}
