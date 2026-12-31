package store

import (
	"maps"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 166, on the tables since phase 3.9 b12s (R17): an import never keeps a password or a key from an address. Every
// file an import reads (an export of this HOPS, a 3.x export, HOPS 2's dashboards, and the HOPS 2 dashboards a Homer,
// Dashy or Heimdall file is made into) goes through stripImportSecrets as it is read (readAnyFile), so before the
// preview, before any picture is fetched from another website and before anything is saved, so a key never reaches a
// fetch, the database, a backup, an export or a viewer. Each address loses a `user:password@` and each key, token or
// password in its query (configdoc.StripURLSecretsNamed, THE rule; the rest of the address is kept as written):
//   - a tile's address and away address;
//   - an icon's and a background's picture address (a dashboard's, tab's, folder's or tile's; a slideshow's pictures);
//     the pictures a 3.x export carries are found by their address without the key, as the dashboards now use it.
// An export of this HOPS carries its pictures inside it, so only its tiles' addresses can hold one. The result and the
// preview list each place by name, and what was taken out by name (the login part, a parameter's name), never its value
// (ImportSecrets; worded for the reader by the caller). A tile or an away address the import then leaves out
// (import_addresses.go) loses its password or key too but isn't listed here: nothing is there to put one back in.

// ImportSecrets is every place an import took a password or key out of, in the file's order.
type ImportSecrets struct {
	Places []SecretPlace
	// Dashboards: how many dashboards the file has (a place names its dashboard only when there is more than one).
	Dashboards int
}

// SecretPlace is one dashboard, tab, folder or tile whose address or picture address lost a password or key. Each list
// names what was taken out (configdoc.StripURLSecretsNamed: configdoc.LoginPart, a parameter's name), never a value.
type SecretPlace struct {
	Dashboard string // its dashboard's name: in the file, and in an import's result as it is called here now (nameAsHere)
	Kind      string // "dashboard", "tab", "folder" or "tile"
	Name      string // its name in the file; a dashboard's as Dashboard
	// Address and Away: what a tile's address and away address lost. Icon and Background: what its icon's and
	// background's picture address lost.
	Address, Away, Icon, Background []string
	index                           int // its dashboard's place in the file, for the choices (onlyChosenSecrets)
}

// onlyChosenSecrets is s without the places on the dashboards the choices skip (nil choices: every dashboard).
func onlyChosenSecrets(s ImportSecrets, choices []ImportChoice) ImportSecrets {
	if choices == nil || len(choices) != s.Dashboards {
		return s // choices that don't fit the file: the import refuses them
	}
	out := ImportSecrets{Dashboards: s.Dashboards}
	for _, p := range s.Places {
		if choices[p.index].Do != ImportSkip {
			out.Places = append(out.Places, p)
		}
	}
	return out
}

// stripImportSecrets takes every password and key out of the file just read (file, or old), changing it in place.
func stripImportSecrets(file *Export, old *oldImport) ImportSecrets {
	if old != nil {
		s := StripDocSecrets(old.doc)
		old.pics.stripSecrets()
		return s
	}
	var s ImportSecrets
	if file == nil {
		return s
	}
	s.Dashboards = len(file.Dashboards)
	for i, d := range file.Dashboards {
		var items func([]*Item)
		items = func(list []*Item) {
			for _, it := range list {
				if it.Link != nil {
					p := SecretPlace{Dashboard: d.Name, Kind: "tile", Name: it.Name, index: i}
					it.Link.URL, p.Address = stripNamed(it.Link.URL)
					it.Link.AwayURL, p.Away = stripNamed(it.Link.AwayURL)
					if tileAddressRefused(it.Link.AwayURL) {
						p.Away = nil
					}
					if !tileAddressRefused(it.Link.URL) && len(p.Address)+len(p.Away) > 0 {
						s.Places = append(s.Places, p)
					}
				}
				if it.Folder != nil {
					items(it.Folder.Items)
				}
			}
		}
		for _, t := range d.Tabs {
			items(t.Items)
		}
	}
	return s
}

// StripDocSecrets takes every password and key out of the dashboards of doc, a dashboards document in any form an
// older file has (HOPS 2's tabs, folders and tiles, or 3.x's), changing it in place.
func StripDocSecrets(doc configdoc.Obj) ImportSecrets {
	list, _ := doc["dashboards"].([]any)
	s := ImportSecrets{Dashboards: len(list)}
	for i, x := range list {
		d, ok := x.(configdoc.Obj)
		if !ok {
			continue
		}
		st := docStripper{out: &s, dash: configdoc.Untitled(stringOf(d["name"])), index: i}
		st.pictures("dashboard", d, nil)
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			if tab, ok := t.(configdoc.Obj); ok {
				st.pictures("tab", tab, nil)
			}
		}
		for _, t := range tabs {
			tab, ok := t.(configdoc.Obj)
			if !ok {
				continue
			}
			if root, ok := tab["root"].(configdoc.Obj); ok {
				st.nodes(root["children"]) // 3.x
			}
			groups, _ := tab["groups"].([]any) // HOPS 2: each group is a folder of tiles
			for _, g := range groups {
				if group, ok := g.(configdoc.Obj); ok {
					st.pictures("folder", group, nil)
					st.nodes(group["entries"])
				}
			}
		}
	}
	return s
}

// docStripper is StripDocSecrets on one dashboard.
type docStripper struct {
	out   *ImportSecrets
	dash  string
	index int
}

// nodes strips the tiles and folders in children (3.x's, with what is in each folder; HOPS 2's tiles).
func (st docStripper) nodes(children any) {
	list, _ := children.([]any)
	for _, c := range list {
		n, ok := c.(configdoc.Obj)
		if !ok {
			continue
		}
		if n["kind"] == "folder" {
			st.pictures("folder", n, nil)
			if content, ok := n["content"].(configdoc.Obj); ok {
				st.nodes(content["children"])
			}
			continue
		}
		p := SecretPlace{}
		p.Address = stripField(n, "url")
		p.Away = stripField(n, configdoc.AwayURLKey)
		if tileAddressRefused(stringOf(n[configdoc.AwayURLKey])) {
			p.Away = nil
		}
		into := st
		if tileLeftOutForAddress(n) {
			into.out = &ImportSecrets{}
		}
		into.pictures("tile", n, &p)
	}
}

// pictures strips o's icon and background picture addresses, and adds o's place when anything was taken out of it
// (with p's address lines, for a tile).
func (st docStripper) pictures(kind string, o configdoc.Obj, p *SecretPlace) {
	if p == nil {
		p = &SecretPlace{}
	}
	p.Dashboard, p.Kind, p.Name, p.index = st.dash, kind, stringOf(o["name"]), st.index
	p.Icon = stripField(o, "iconUrl")
	p.Background = stripBackground(o["background"])
	if len(p.Address)+len(p.Away)+len(p.Icon)+len(p.Background) > 0 {
		st.out.Places = append(st.out.Places, *p)
	}
}

// stripField strips o[key] when it is a string, returning what was taken out.
func stripField(o configdoc.Obj, key string) []string {
	s, ok := o[key].(string)
	if !ok {
		return nil
	}
	clean, removed := stripNamed(s)
	if len(removed) > 0 {
		o[key] = clean
	}
	return removed
}

// stripBackground strips a background's picture and each slideshow picture, returning what was taken out (each name
// once).
func stripBackground(raw any) []string {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return nil
	}
	removed := stripField(bg, "value")
	if imgs, ok := bg["images"].([]any); ok {
		for i, im := range imgs {
			if s, ok := im.(string); ok {
				clean, r := stripNamed(s)
				if len(r) > 0 {
					imgs[i] = clean
				}
				for _, n := range r {
					if !slices.Contains(removed, n) {
						removed = append(removed, n)
					}
				}
			}
		}
	}
	return removed
}

// stripNamed is configdoc.StripURLSecretsNamed, keeping s exactly as written when nothing is taken out.
func stripNamed(s string) (string, []string) {
	clean, removed := configdoc.StripURLSecretsNamed(s)
	if len(removed) == 0 {
		return s, nil
	}
	return clean, removed
}

// stripSecrets keys each picture a 3.x export carries by its address without a password or key, as the dashboards
// use it once stripped (when two then share an address, the one first in address order is kept).
func (p filePictures) stripSecrets() {
	keys := slices.Sorted(maps.Keys(p))
	for _, k := range keys {
		clean, removed := stripNamed(strings.TrimSpace(k))
		if len(removed) == 0 {
			continue
		}
		v := p[k]
		delete(p, k)
		if _, has := p[clean]; !has {
			p[clean] = v
		}
	}
}

// stringOf is v when it is a string, else "".
func stringOf(v any) string {
	s, _ := v.(string)
	return s
}
