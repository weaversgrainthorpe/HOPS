package configdoc

import (
	"fmt"
	"sort"
)

// A dashboard save names fields HOPS doesn't recognise rather than storing them
// silently; fields the dashboard already stores (kept by an older import) stay
// exempt, so they never block an edit. "Already stored" is matched by an
// node-id key, not the array index UnknownField.Path uses, so reordering
// tiles or moving a tile or folder keeps each stored field exempt.

// UnknownFieldsOnSave is the fields of incoming that HOPS doesn't recognise and
// that stored does not already hold under the same id-based key. Where is as
// UnknownFields gives it.
func UnknownFieldsOnSave(incoming, stored Obj) []UnknownField {
	have := map[string]bool{}
	for _, k := range UnknownFieldKeys(stored) {
		have[k] = true
	}
	keys := unknownFieldKeysByPath(incoming)
	var out []UnknownField
	for _, f := range UnknownFields(incoming) {
		if !have[keys[f.Path]] {
			out = append(out, f)
		}
	}
	return out
}

// UnknownFieldKeys is the id-based key of every unknown field in d, sorted:
// dashboard.foo, tile:<id>.foo, tile:<id>/statusCheck.foo,
// folder:<id>/content.foo, tab:<id>/root.foo. Each node is keyed by its own id
// alone, so moving it keeps its stored fields exempt. A node without an id uses
// its index under its parent's key (tab:<id>/root/tile[2].foo) instead.
func UnknownFieldKeys(d Obj) []string {
	m := unknownFieldKeysByPath(d)
	out := make([]string, 0, len(m))
	for _, k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// unknownFieldKeysByPath maps UnknownField.Path to the id-based key, walking
// the same places UnknownFields does. Its walker mirrors UnknownFields in
// knownfields.go (and RemoveUnknownFields in unknownremove.go): change them together.
func unknownFieldKeysByPath(d Obj) map[string]string {
	out := map[string]string{}
	add := func(o Obj, known []string, path, key string) {
		for _, k := range unknownKeys(o, known) {
			out[joinPath(path, k)] = key + "." + k
		}
	}
	nested := func(o Obj, sub string, known []string, path, key string) {
		if so, ok := o[sub].(Obj); ok {
			add(so, known, joinPath(path, sub), key+"/"+sub)
		}
	}
	// seg is a node's key: its own id (so moving it between folders or tabs
	// keeps its stored fields exempt), or, for a node without an id, its index
	// under the parent's key.
	seg := func(parent, kind string, n Obj, i int) string {
		if id, ok := n["id"].(string); ok && id != "" {
			return kind + ":" + id
		}
		if parent == "" {
			return fmt.Sprintf("%s[%d]", kind, i)
		}
		return fmt.Sprintf("%s/%s[%d]", parent, kind, i)
	}
	add(d, DashboardFields, "", "dashboard")
	nested(d, "settings", settingsKeys, "", "dashboard")
	nested(d, "header", HeaderFields, "", "dashboard")
	nested(d, "theme", ThemeFields, "", "dashboard")
	nested(d, "background", BackgroundFields, "", "dashboard")
	var walk func(c Obj, path, key string)
	walk = func(c Obj, path, key string) {
		add(c, ContainerFields, path, key)
		kids, _ := c["children"].([]any)
		for i, k := range kids {
			n, ok := k.(Obj)
			if !ok {
				continue
			}
			np := fmt.Sprintf("%s.children[%d]", path, i)
			kind, _ := n["kind"].(string)
			nk := seg(key, kindWord(kind), n, i)
			nested(n, "placement", PlacementFields, np, nk)
			switch kind {
			case "tile":
				add(n, TileFields, np, nk)
				nested(n, "statusCheck", StatusCheckFields, np, nk)
			case "folder":
				add(n, FolderFields, np, nk)
				nested(n, "openSize", OpenSizeFields, np, nk)
				nested(n, "background", BackgroundFields, np, nk)
				if content, ok := n["content"].(Obj); ok {
					walk(content, np+".content", nk+"/content")
				}
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for i, t := range tabs {
		tm, ok := t.(Obj)
		if !ok {
			continue
		}
		tp := fmt.Sprintf("tabs[%d]", i)
		tk := seg("", "tab", tm, i)
		add(tm, TabFields, tp, tk)
		nested(tm, "background", BackgroundFields, tp, tk)
		if root, ok := tm["root"].(Obj); ok {
			walk(root, tp+".root", tk+"/root")
		}
	}
	return out
}
