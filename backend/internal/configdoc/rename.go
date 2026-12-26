package configdoc

import (
	"fmt"
	"strings"
)

// Rename records one id changed by MigrateV2WithLayout because an earlier
// object in the v2 document already used it.
type Rename struct {
	// Path locates the v2 object, e.g. "dashboards[1].tabs[0].groups[2]".
	Path string `json:"path"`
	// Kind is the v3 kind: dashboard, tab, folder or tile.
	Kind string `json:"kind"`
	// DashboardID is the (new) id of the owning dashboard.
	DashboardID string `json:"dashboardId"`
	OldID       string `json:"oldId"`
	NewID       string `json:"newId"`
}

// v2Node is one id-bearing object of a v2 document, in document order.
type v2Node struct {
	obj    Obj
	path   string
	kind   string
	dashIx int // index into the dashboards list
}

// v2Nodes lists every dashboard, tab, group and entry object of a v2
// document depth-first in array order. Non-object items are skipped (the
// converter and Verify report them).
func v2Nodes(v2 Obj) []v2Node {
	var out []v2Node
	dashes, _ := v2["dashboards"].([]any)
	for i, d := range dashes {
		dm, ok := d.(Obj)
		if !ok {
			continue
		}
		dp := fmt.Sprintf("dashboards[%d]", i)
		out = append(out, v2Node{dm, dp, "dashboard", i})
		tabs, _ := dm["tabs"].([]any)
		for j, t := range tabs {
			tm, ok := t.(Obj)
			if !ok {
				continue
			}
			tp := fmt.Sprintf("%s.tabs[%d]", dp, j)
			out = append(out, v2Node{tm, tp, "tab", i})
			groups, _ := tm["groups"].([]any)
			for k, g := range groups {
				gm, ok := g.(Obj)
				if !ok {
					continue
				}
				gp := fmt.Sprintf("%s.groups[%d]", tp, k)
				out = append(out, v2Node{gm, gp, "folder", i})
				entries, _ := gm["entries"].([]any)
				for l, e := range entries {
					if em, ok := e.(Obj); ok {
						out = append(out, v2Node{em, fmt.Sprintf("%s.entries[%d]", gp, l), "tile", i})
					}
				}
			}
		}
	}
	return out
}

// firstOccurrence maps every non-empty string id in a v2 document to the
// path of the first object (document order) that carries it.
func firstOccurrence(nodes []v2Node) map[string]string {
	first := map[string]string{}
	for _, n := range nodes {
		if id, ok := n.obj["id"].(string); ok && id != "" {
			if _, seen := first[id]; !seen {
				first[id] = n.path
			}
		}
	}
	return first
}

// ReservedDashboardIDs are ids no dashboard may carry: /api/dashboards/order
// and /api/dashboards/transfer are collection routes that would shadow them.
var ReservedDashboardIDs = map[string]bool{"order": true, "transfer": true}

// IsReservedDashboardID reports whether id is reserved (see ReservedDashboardIDs).
func IsReservedDashboardID(id string) bool { return ReservedDashboardIDs[id] }

// ReservedDashboardSegments are first address segments HOPS itself serves (frontend pages, server routes and the files
// at the root of the built page): a dashboard there would be shadowed and unreachable. "pictures" isn't one: a
// dashboard named "Pictures" has it in released data, so /pictures answers with the page (the router), and only the
// addresses under it are pictures. TestEveryAddressADashboardCanHaveOpensThePage holds this list to what the router
// serves. The browser's copy is generated (frontend/src/lib/generated/addresses.ts).
var ReservedDashboardSegments = map[string]bool{
	"add": true, "admin": true, "settings": true, "api": true, "icons": true,
	"backgrounds": true, "presets": true, "_app": true,
	"apple-touch-icon.png": true, "favicon-16.png": true, "favicon-32.png": true, "favicon.svg": true,
	"hops-icon-small.svg": true, "hops-icon.svg": true, "icon-192.png": true, "icon-512.png": true,
	"icon-maskable-512.png": true, "icon-maskable.svg": true, "logo.svg": true, "manifest.webmanifest": true,
	"robots.txt": true, "service-worker.js": true,
}

// OneAddressForm is a dashboard's address p in its one form: "/" and p without the slashes at its start or end. "x",
// "/x", "//x" and "/x/" reach the same dashboard (the browser opens "/x/" as the route "x"), so they are one address:
// the save stores it so, and every clash check and the routes compare it so (layout review #5, Task 5.A3b). Letter
// case counts, as in web addresses.
// Twin of the browser's onePathForm (frontend/src/lib/utils/dashboardPath.ts); shared cases: backend/internal/api/testdata/dashboard_name_path_rules.json.
func OneAddressForm(p string) string { return "/" + strings.Trim(p, "/") }

// OnePartAddress is p as an address of one part, each "/" inside it made "-" ("/home/media" and "//home/media/" are
// "/home-media"), or p itself when it has one part already. The dashboard route opens an address of one part only, so
// the upgrade and every import give a dashboard at an address of several parts this one (Task 5.A3c, owner
// 2026-12-20), and the save's refusal of one offers it.
// Twin of the browser's onePartPath (frontend/src/lib/utils/dashboardPath.ts); shared cases: backend/internal/api/testdata/dashboard_name_path_rules.json.
func OnePartAddress(p string) string {
	inner := strings.Trim(p, "/")
	if !strings.Contains(inner, "/") {
		return p
	}
	return "/" + strings.Join(strings.FieldsFunc(inner, func(r rune) bool { return r == '/' }), "-")
}

// AddressFromName is the address HOPS makes from a dashboard's name for a new dashboard: the New dashboard dialog's
// suggestion (the browser's twin), Duplicate's copy, Discovery's new dashboard and a Homer or Dashy import. Its plain
// letters in lower case and its digits; an accented Latin letter as the plain letters AddressLetterFolds gives it
// ("é" is "e", "ß" is "ss"); an accent typed apart from its letter (U+0300–U+036F) left out; every run of anything
// else (spaces, punctuation, emoji, other alphabets) one "-", none at either end; at most AddressFromNameMaxChars
// characters, with a "-" the cut leaves at the end dropped. Examples:
//
//	"Home"          → "/home"
//	"Network Tools" → "/network-tools"
//	"Pi-hole + DNS" → "/pi-hole-dns"
//	"Café Été"      → "/cafe-ete"
//
// A name with none of those letters or digits is "/dashboard". It doesn't move one of HOPS's own pages ("Settings" is
// "/settings") or check the address is free: each caller numbers a taken one, or a HOPS page, by the one clash rule
// (sampleplace; the browser's suggestDashboardPath). An existing dashboard's address is never made again by it.
// Twin of the browser's addressFromName (frontend/src/lib/utils/dashboardPath.ts); shared cases: backend/internal/configdoc/testdata/address_from_name_cases.json.
func AddressFromName(name string) string {
	var b strings.Builder
	dash := false // a "-" is owed before the next letter (never at the start)
	for _, r := range name {
		var s string
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			s = string(r)
		case r >= 'A' && r <= 'Z':
			s = string(r + ('a' - 'A'))
		case r >= 0x300 && r <= 0x36f:
			continue // an accent typed apart from its letter ("e" then U+0301): the letter is kept as it is
		default:
			s = addressFolds[r]
		}
		if s == "" {
			dash = b.Len() > 0
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteString(s)
	}
	out := b.String() // ASCII only, so a byte is a character
	if len(out) > AddressFromNameMaxChars {
		out = strings.TrimRight(out[:AddressFromNameMaxChars], "-")
	}
	if out == "" {
		out = "dashboard"
	}
	return "/" + out
}

// AddressFromNameMaxChars is the most characters AddressFromName keeps after the "/": a long name still gives an
// address that can be read and typed. A save takes a longer address you type yourself; this only bounds the one HOPS
// makes. The browser's copy is generated (frontend/src/lib/generated/addresses.ts).
const AddressFromNameMaxChars = 60

// AddressLetterFolds is the one accent table AddressFromName uses: each plain spelling, and the letters, capital and
// small, written with it. It covers every letter of Latin-1 (À to ÿ; × and ÷ are not letters) and of Latin
// Extended-A (Ā to ſ), and the Romanian Ș, ș, Ț and ț; any other character is not a letter to the rule. A letter
// with an accent folds as the browser's own accent removal (NFKD) folds it; the letters that has no plain form for
// are spelled: Æ "ae", Œ "oe", ß "ss", Þ "th", Ĳ "ij", Ð and Đ "d", Ø "o", Ł "l", Ħ "h", Ŧ "t", Ŋ "n", ĸ "k", ı "i".
// The browser's copy is generated from it (frontend/src/lib/generated/addresses.ts, R28).
var AddressLetterFolds = map[string]string{
	"a":  "ÀÁÂÃÄÅàáâãäåĀāĂăĄą",
	"ae": "Ææ",
	"c":  "ÇçĆćĈĉĊċČč",
	"d":  "ÐðĎďĐđ",
	"e":  "ÈÉÊËèéêëĒēĔĕĖėĘęĚě",
	"g":  "ĜĝĞğĠġĢģ",
	"h":  "ĤĥĦħ",
	"i":  "ÌÍÎÏìíîïĨĩĪīĬĭĮįİı",
	"ij": "Ĳĳ",
	"j":  "Ĵĵ",
	"k":  "Ķķĸ",
	"l":  "ĹĺĻļĽľĿŀŁł",
	"n":  "ÑñŃńŅņŇňŉŊŋ",
	"o":  "ÒÓÔÕÖØòóôõöøŌōŎŏŐő",
	"oe": "Œœ",
	"r":  "ŔŕŖŗŘř",
	"s":  "ŚśŜŝŞşŠšſȘș",
	"ss": "ß",
	"t":  "ŢţŤťŦŧȚț",
	"th": "Þþ",
	"u":  "ÙÚÛÜùúûüŨũŪūŬŭŮůŰűŲų",
	"w":  "Ŵŵ",
	"y":  "ÝýÿŶŷŸ",
	"z":  "ŹźŻżŽž",
}

// addressFolds is AddressLetterFolds by letter.
var addressFolds = func() map[rune]string {
	m := map[rune]string{}
	for to, letters := range AddressLetterFolds {
		for _, r := range letters {
			m[r] = to
		}
	}
	return m
}()

// HOPSPageOf is the HOPS page address p's first segment is ("/settings" for "/Settings/x"), or "" when it is none.
func HOPSPageOf(p string) string {
	first := strings.ToLower(strings.SplitN(strings.TrimLeft(strings.TrimSpace(p), "/"), "/", 2)[0])
	if ReservedDashboardSegments[first] {
		return "/" + first
	}
	return ""
}

// HOPSOwnWords is what page (HOPSPageOf's answer) is, in a message: "one of HOPS's own pages", or its files for a name
// with an ending ("/robots.txt"). Twin of the browser's dashboardPathProblem (frontend/src/lib/utils/dashboardPath.ts);
// shared cases: backend/internal/api/testdata/dashboard_name_path_rules.json.
func HOPSOwnWords(page string) string {
	if strings.Contains(page, ".") {
		return "one of HOPS's own files"
	}
	return "one of HOPS's own pages"
}

// renameDuplicates rewrites, in place, the id of every object that repeats
// an id already used earlier in document order. The first occurrence keeps
// its id; later ones become <old>-<owning dashboard id> (dashboards:
// <old>-2, <old>-3, ...), with -2, -3, ... appended until unused. New ids
// never collide with any id present anywhere in the input.
func renameDuplicates(v2 Obj) []Rename {
	nodes := v2Nodes(v2)
	first := firstOccurrence(nodes)
	taken := map[string]bool{}
	for id := range first {
		taken[id] = true
	}
	dashID := map[int]string{}
	var renames []Rename
	for _, n := range nodes {
		id, ok := n.obj["id"].(string)
		if !ok || id == "" {
			continue
		}
		if first[id] != n.path || (n.kind == "dashboard" && IsReservedDashboardID(id)) {
			var cand string
			if n.kind == "dashboard" {
				for s := 2; ; s++ {
					if cand = fmt.Sprintf("%s-%d", id, s); !taken[cand] {
						break
					}
				}
			} else {
				base := id + "-" + dashID[n.dashIx]
				cand = base
				for s := 2; taken[cand]; s++ {
					cand = fmt.Sprintf("%s-%d", base, s)
				}
			}
			taken[cand] = true
			n.obj["id"] = cand
			if n.kind == "dashboard" {
				dashID[n.dashIx] = cand
			}
			renames = append(renames, Rename{Path: n.path, Kind: n.kind, DashboardID: dashID[n.dashIx], OldID: id, NewID: cand})
			continue
		}
		if n.kind == "dashboard" {
			dashID[n.dashIx] = id
		}
	}
	return renames
}
