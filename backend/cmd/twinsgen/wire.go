package main

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// wire writes the TypeScript types of the read side's wire (design §4.1, data rework phase 3.1) from the store's
// Go structs, so the browser's types and the server's tree can't drift (R28; design §8, risk 7). A field the Go
// struct may leave out (omitempty, omitzero, or a pointer) is optional.
func wire(f *file) error {
	f.line("")
	f.line("/** The format number GET /api/config's answer carries for this wire form (Go: store.ReadFormat). */")
	f.line("export const READ_FORMAT = %d;", store.ReadFormat)
	roots := []any{store.WireIndexEntry{}, store.WireDashboard{}, store.WireDisplay{}, store.IndexEntry{},
		store.Dashboard{}, store.Header{}, store.DashSettings{}, store.Look{}, store.Tab{}, store.Item{},
		store.Placement{}, store.Folder{}, store.MaxTiles{}, store.Link{}, store.CodeRange{}, store.Note{},
		store.Script{}, store.Background{}, store.PictureEntry{}}
	named := map[reflect.Type]bool{}
	for _, r := range roots {
		named[reflect.TypeOf(r)] = true
	}
	for _, r := range roots {
		if err := wireInterface(f, reflect.TypeOf(r), named); err != nil {
			return err
		}
	}
	return nil
}

func wireInterface(f *file, t reflect.Type, named map[reflect.Type]bool) error {
	var extends []string
	var fields []string
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		ft := sf.Type
		if sf.Anonymous {
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if !named[ft] {
				return fmt.Errorf("store.%s embeds %s, which isn't in the list", t.Name(), ft.Name())
			}
			extends = append(extends, ft.Name())
			continue
		}
		tag := sf.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" || !sf.IsExported() {
			continue
		}
		if name == "" {
			return fmt.Errorf("store.%s.%s has no JSON name", t.Name(), sf.Name)
		}
		optional := strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") || ft.Kind() == reflect.Pointer
		ts, err := tsType(ft, named)
		if err != nil {
			return fmt.Errorf("store.%s.%s: %w", t.Name(), sf.Name, err)
		}
		q := ""
		if optional {
			q = "?"
		}
		fields = append(fields, fmt.Sprintf("  %s%s: %s;", name, q, ts))
	}
	f.line("")
	f.line("/** Go: store.%s */", t.Name())
	head := "export interface " + t.Name()
	if len(extends) > 0 {
		head += " extends " + strings.Join(extends, ", ")
	}
	f.line("%s {", head)
	for _, l := range fields {
		f.line("%s", l)
	}
	f.line("}")
	return nil
}

func tsType(t reflect.Type, named map[reflect.Type]bool) (string, error) {
	switch t.Kind() {
	case reflect.Pointer:
		return tsType(t.Elem(), named)
	case reflect.String:
		return "string", nil
	case reflect.Bool:
		return "boolean", nil
	case reflect.Int, reflect.Int64, reflect.Float64:
		return "number", nil
	case reflect.Slice:
		el, err := tsType(t.Elem(), named)
		if err != nil {
			return "", err
		}
		return el + "[]", nil
	case reflect.Struct:
		if !named[t] {
			return "", fmt.Errorf("%s isn't in the list", t.Name())
		}
		return t.Name(), nil
	}
	return "", fmt.Errorf("a %s has no TypeScript type here", t.Kind())
}
