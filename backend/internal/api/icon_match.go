package api

import (
	"sort"
	"strings"
	"unicode"
)

// Auto-match icons (Task 151): a tile's name is matched to an icon in the library, in this order,
// the first step that finds one winning:
//
//  1. a brand alias ("pve", "hass", "tapo"), as a whole word of the name, two words run together, or
//     the whole name run together, never as part of a longer word ("ring" is not in "Monitoring");
//  2. the whole name, as an icon's name or id;
//  3. the whole name run together ("Home Assistant" is "homeassistant");
//  4. the whole name as whole words of an icon's id or name ("Speedtest" is in "ookla-speedtest");
//  5. one word of the name, as an icon's name or id ("Dashy on GitHub" is GitHub);
//  6. two words of the name run together, as an icon's name or id;
//  7. one word of the name as a whole word of an icon's id or name ("Speedtest Tracker" is
//     "ookla-speedtest").
//
// A word that ends in a common word of 4 letters or more is also tried by its front part, in steps 1,
// 5 and 7, when that part is a brand alias or distinctive ("WGDashboard" is WireGuard by the alias
// "wg"); the split is only ever at a whole common word (compoundFronts).
//
// Steps 4 to 7 never use a common word (iconStopWords): "link", "window", "server" or "docs" say what
// a tile is for, not which app it is, so "Unpinned Link" is not D-Link, "Maintenance window" is not
// Microsoft Windows and "Backup NAS" is not Docker Volume Backup. A name that is only common words
// matches only as a whole (steps 2 and 3: "Router" is the router icon). A word is used in step 5 only
// at 3 letters or more and in step 7 only at 4 or more (the minimums the matcher has always had), and
// part of a word never matches ("page" is not "Cloudflare Pages", "club" is not "Diners Club").

// iconStopWords are common words that never pick an icon on their own (steps 4 to 7).
var iconStopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`
		a an and the of for on in at to my our your new old main
		app apps application web website site page pages link links url home homepage start
		server servers service services system systems host hosts node nodes box cloud
		window windows door room rack core switch hub port panel portal dashboard board console
		admin manager management monitor monitoring status tracker tracking check
		backup backups storage nas disk drive share files file data database db
		doc docs documentation wiki notes note help guide manual reference
		test tests testing dev demo example sample random tile tiles spare
		lab homelab public private local remote internal external family personal work team
		media photo photos music video videos movies tv books news
		mail email chat calendar weather clock time speed exporter
		copy command terminal ssh shell
		api ui gui proxy vpn dns network net wifi router
		power ups pdu light lights camera cameras
		ideas idea list tools tool stuff things misc other
		club group center centre control controller hosting library
		client project uptime alert alerts open tiny assistant download downloads station
	`) {
		iconStopWords[w] = true
	}
}

// nameWords splits a name into lower-case words: runs of letters and digits ("Pi-hole" is "pi",
// "hole"; "Médiathèque – Ciné-club" is "médiathèque", "ciné", "club").
func nameWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// distinctive reports whether w can pick an icon on its own: not a common word, and at least min
// letters long.
func distinctive(w string, min int) bool {
	return len([]rune(w)) >= min && !iconStopWords[w]
}

// containsRun reports whether words holds run as consecutive whole words (sameWord).
func containsRun(words, run []string) bool {
	if len(run) == 0 || len(run) > len(words) {
		return false
	}
	for i := 0; i+len(run) <= len(words); i++ {
		ok := true
		for k := range run {
			if !sameWord(words[i+k], run[k]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// sameWord reports whether an icon's word is the name's word, or it with a version number after it
// ("nzbhydra2" is "nzbhydra").
func sameWord(iconWord, w string) bool {
	rest, ok := strings.CutPrefix(iconWord, w)
	return ok && strings.Trim(rest, "0123456789") == ""
}

// indexedIcon is a library icon with the words of its id and name.
type indexedIcon struct {
	iconRecord
	idWords, nameWords []string
}

// iconIndex is the library prepared once for matching many names.
type iconIndex []indexedIcon

func newIconIndex(icons []iconRecord) iconIndex {
	idx := make(iconIndex, len(icons))
	for i, ic := range icons {
		idx[i] = indexedIcon{iconRecord: ic, idWords: nameWords(ic.ID), nameWords: nameWords(ic.Name)}
	}
	return idx
}

// matchIconInMemory matches one name against a pre-loaded icon slice (see the order above).
func matchIconInMemory(name string, icons []iconRecord) (IconMatch, bool) {
	return newIconIndex(icons).match(name)
}

// where is the icons for which keep is true, in library order.
func (idx iconIndex) where(keep func(ic *indexedIcon) bool) []iconRecord {
	var out []iconRecord
	for i := range idx {
		if keep(&idx[i]) {
			out = append(out, idx[i].iconRecord)
		}
	}
	return out
}

// containing is the icons whose id or name holds run as whole words, the closest first (fewest
// other words, then by id), so "speedtest" prefers "speedtest" to "ookla-speedtest".
func (idx iconIndex) containing(run []string) []iconRecord {
	type hit struct {
		rec   iconRecord
		extra int
	}
	var hits []hit
	for i := range idx {
		ic := &idx[i]
		if len(ic.Name) < 4 {
			continue
		}
		switch {
		case containsRun(ic.idWords, run):
			hits = append(hits, hit{ic.iconRecord, len(ic.idWords) - len(run)})
		case containsRun(ic.nameWords, run):
			hits = append(hits, hit{ic.iconRecord, len(ic.nameWords) - len(run)})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].extra != hits[b].extra {
			return hits[a].extra < hits[b].extra
		}
		return hits[a].rec.ID < hits[b].rec.ID
	})
	out := make([]iconRecord, len(hits))
	for i, h := range hits {
		out[i] = h.rec
	}
	return out
}

func (idx iconIndex) match(name string) (IconMatch, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	words := nameWords(lower)
	if len(words) == 0 {
		return IconMatch{}, false
	}
	whole := strings.Join(words, "")
	named := func(key string) []iconRecord {
		return idx.where(func(ic *indexedIcon) bool { return ic.Name == key || ic.ID == key })
	}

	// 1. Brand aliases: a whole word, two words run together, or the whole name run together.
	// A word ending in a common word ("wgdashboard", "proxmoxbackup") also tries its front part.
	fronts := compoundFronts(words)
	keys := append(append([]string(nil), words...), fronts...)
	for i := 0; i+1 < len(words); i++ {
		keys = append(keys, words[i]+words[i+1])
	}
	keys = append(keys, whole)
	for _, k := range keys {
		if canonical, ok := brandAliases[k]; ok {
			if m, ok := bestMatch(named(canonical)); ok {
				return m, true
			}
		}
	}

	// 2. The whole name, as an icon's name or id.
	if m, ok := bestMatch(named(lower)); ok {
		return m, true
	}
	// 3. The whole name run together.
	if m, ok := bestMatch(idx.where(func(ic *indexedIcon) bool { return ic.Normalized == whole || ic.ID == whole })); ok {
		return m, true
	}

	// The words that can pick an icon on their own.
	anyDistinctive := len(fronts) > 0
	for _, w := range words {
		if distinctive(w, 3) {
			anyDistinctive = true
		}
	}
	if !anyDistinctive {
		return IconMatch{}, false
	}

	// 4. The whole name as whole words of an icon's id or name.
	if len(whole) >= 4 {
		if m, ok := bestMatch(idx.containing(words)); ok {
			return m, true
		}
	}
	// 5. One word (or a compound word's front part), as an icon's name or id.
	for _, w := range append(append([]string(nil), words...), fronts...) {
		if !distinctive(w, 3) {
			continue
		}
		if m, ok := bestMatch(named(w)); ok {
			return m, true
		}
	}
	// 6. Two words run together (one of them not a common word).
	for i := 0; i+1 < len(words); i++ {
		if !distinctive(words[i], 1) && !distinctive(words[i+1], 1) {
			continue
		}
		joined, hyphened := words[i]+words[i+1], words[i]+"-"+words[i+1]
		if m, ok := bestMatch(idx.where(func(ic *indexedIcon) bool {
			return ic.Name == hyphened || ic.ID == hyphened || ic.Name == joined || ic.ID == joined || ic.Normalized == joined
		})); ok {
			return m, true
		}
	}
	// 7. One word (or a compound word's front part) as a whole word of an icon's id or name.
	for _, w := range append(append([]string(nil), words...), fronts...) {
		if !distinctive(w, 4) {
			continue
		}
		if m, ok := bestMatch(idx.containing([]string{w})); ok {
			return m, true
		}
	}
	return IconMatch{}, false
}

// compoundFronts are the front parts of the name's words that end in a common word of 4 letters or
// more ("wgdashboard" is "wg" + "dashboard"), when the front part is a brand alias or a distinctive
// word of 4 letters or more ("homepage" gives nothing: "home" is common too). Only a whole common
// word is split off, never any other ending, so this is no prefix matching.
func compoundFronts(words []string) []string {
	var out []string
	for _, w := range words {
		var these []string
		for stop := range iconStopWords {
			if len(stop) < 4 || len(w) <= len(stop) || !strings.HasSuffix(w, stop) {
				continue
			}
			front := strings.TrimSuffix(w, stop)
			if _, alias := brandAliases[front]; alias || distinctive(front, 4) {
				these = append(these, front)
			}
		}
		sort.Strings(these) // the stop words are a map: one order every time
		out = append(out, these...)
	}
	return out
}
