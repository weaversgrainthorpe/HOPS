package configdoc

// RemoveUnknownFields deletes from dashboard d every field UnknownFields lists
// and returns how many it removed. Its walker mirrors UnknownFields in
// knownfields.go and must change with it.
func RemoveUnknownFields(d Obj) int {
	n := 0
	strip := func(o Obj, known []string) {
		for _, k := range unknownKeys(o, known) {
			delete(o, k)
			n++
		}
	}
	nested := func(o Obj, key string, known []string) {
		if sub, ok := o[key].(Obj); ok {
			strip(sub, known)
		}
	}
	strip(d, DashboardFields)
	nested(d, "settings", settingsKeys)
	nested(d, "header", HeaderFields)
	nested(d, "theme", ThemeFields)
	nested(d, "background", BackgroundFields)
	var walk func(c Obj)
	walk = func(c Obj) {
		strip(c, ContainerFields)
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			node, ok := k.(Obj)
			if !ok {
				continue
			}
			nested(node, "placement", PlacementFields)
			switch node["kind"] {
			case "tile":
				strip(node, TileFields)
				nested(node, "statusCheck", StatusCheckFields)
			case "folder":
				strip(node, FolderFields)
				nested(node, "background", BackgroundFields)
				nested(node, "maxTiles", MaxTilesFields)
				if content, ok := node["content"].(Obj); ok {
					walk(content)
				}
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, ok := t.(Obj)
		if !ok {
			continue
		}
		strip(tm, TabFields)
		nested(tm, "background", BackgroundFields)
		if root, ok := tm["root"].(Obj); ok {
			walk(root)
		}
	}
	return n
}
