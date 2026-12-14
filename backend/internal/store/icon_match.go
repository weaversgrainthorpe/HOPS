package store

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

// A MatchIcon is one icon of the library the matcher picks from.
type MatchIcon struct {
	ID, Name string // as the library has them (any case); ID is "" for an icon of yours (its number names nothing)
	Ref      string // what a tile gets: a built-in's key or "yours:<id>"
	// HasPicture: an app icon or one of yours (a picture), preferred over a set icon at the same step.
	HasPicture bool
}

// indexedIcon is a library icon in lower case, with the words of its id and name.
type indexedIcon struct {
	MatchIcon
	name, id, normalized string // lower case; normalized: the name with spaces, hyphens and underscores removed
	idWords, nameWords   []string
}

// An IconMatcher is the library prepared once for matching many names.
type IconMatcher struct{ idx []indexedIcon }

// NewIconMatcher prepares icons, in the library's order (which decides between two icons found at the same step).
func NewIconMatcher(icons []MatchIcon) *IconMatcher {
	m := &IconMatcher{idx: make([]indexedIcon, len(icons))}
	for i, ic := range icons {
		name, id := strings.ToLower(ic.Name), strings.ToLower(ic.ID)
		m.idx[i] = indexedIcon{MatchIcon: ic, name: name, id: id,
			normalized: strings.NewReplacer(" ", "", "-", "", "_", "").Replace(name),
			idWords:    nameWords(id), nameWords: nameWords(name)}
	}
	return m
}

// where is the icons for which keep is true, in library order.
func (m *IconMatcher) where(keep func(ic *indexedIcon) bool) []MatchIcon {
	var out []MatchIcon
	for i := range m.idx {
		if keep(&m.idx[i]) {
			out = append(out, m.idx[i].MatchIcon)
		}
	}
	return out
}

// containing is the icons whose id or name holds run as whole words, the closest first (fewest
// other words, then by id), so "speedtest" prefers "speedtest" to "ookla-speedtest".
func (m *IconMatcher) containing(run []string) []MatchIcon {
	type hit struct {
		rec   MatchIcon
		id    string
		extra int
	}
	var hits []hit
	for i := range m.idx {
		ic := &m.idx[i]
		if len(ic.name) < 4 {
			continue
		}
		switch {
		case containsRun(ic.idWords, run):
			hits = append(hits, hit{ic.MatchIcon, ic.id, len(ic.idWords) - len(run)})
		case containsRun(ic.nameWords, run):
			hits = append(hits, hit{ic.MatchIcon, ic.id, len(ic.nameWords) - len(run)})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].extra != hits[b].extra {
			return hits[a].extra < hits[b].extra
		}
		return hits[a].id < hits[b].id
	})
	out := make([]MatchIcon, len(hits))
	for i, h := range hits {
		out[i] = h.rec
	}
	return out
}

// Match is the icon for a tile named name, by the steps above; false when none is found.
func (m *IconMatcher) Match(name string) (MatchIcon, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	words := nameWords(lower)
	if len(words) == 0 {
		return MatchIcon{}, false
	}
	whole := strings.Join(words, "")
	named := func(key string) []MatchIcon {
		return m.where(func(ic *indexedIcon) bool { return ic.name == key || ic.id == key })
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
			if hit, ok := bestMatch(named(canonical)); ok {
				return hit, true
			}
		}
	}

	// 2. The whole name, as an icon's name or id.
	if hit, ok := bestMatch(named(lower)); ok {
		return hit, true
	}
	// 3. The whole name run together.
	if hit, ok := bestMatch(m.where(func(ic *indexedIcon) bool { return ic.normalized == whole || ic.id == whole })); ok {
		return hit, true
	}

	// The words that can pick an icon on their own.
	anyDistinctive := len(fronts) > 0
	for _, w := range words {
		if distinctive(w, 3) {
			anyDistinctive = true
		}
	}
	if !anyDistinctive {
		return MatchIcon{}, false
	}

	// 4. The whole name as whole words of an icon's id or name.
	if len(whole) >= 4 {
		if hit, ok := bestMatch(m.containing(words)); ok {
			return hit, true
		}
	}
	// 5. One word (or a compound word's front part), as an icon's name or id.
	for _, w := range append(append([]string(nil), words...), fronts...) {
		if !distinctive(w, 3) {
			continue
		}
		if hit, ok := bestMatch(named(w)); ok {
			return hit, true
		}
	}
	// 6. Two words run together (one of them not a common word).
	for i := 0; i+1 < len(words); i++ {
		if !distinctive(words[i], 1) && !distinctive(words[i+1], 1) {
			continue
		}
		joined, hyphened := words[i]+words[i+1], words[i]+"-"+words[i+1]
		if hit, ok := bestMatch(m.where(func(ic *indexedIcon) bool {
			return ic.name == hyphened || ic.id == hyphened || ic.name == joined || ic.id == joined || ic.normalized == joined
		})); ok {
			return hit, true
		}
	}
	// 7. One word (or a compound word's front part) as a whole word of an icon's id or name.
	for _, w := range append(append([]string(nil), words...), fronts...) {
		if !distinctive(w, 4) {
			continue
		}
		if hit, ok := bestMatch(m.containing([]string{w})); ok {
			return hit, true
		}
	}
	return MatchIcon{}, false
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

// bestMatch is the first icon with a picture, else the first one (as the old matcher chose, in library order).
func bestMatch(candidates []MatchIcon) (MatchIcon, bool) {
	for _, c := range candidates {
		if c.HasPicture {
			return c, true
		}
	}
	if len(candidates) == 0 || candidates[0].Ref == "" {
		return MatchIcon{}, false
	}
	return candidates[0], true
}

// brandAliases maps sub-brands and other names to the icon of the brand they belong to (step 1).
var brandAliases = map[string]string{
	// TP-Link family
	"deco":   "tp-link",
	"tapo":   "tp-link",
	"kasa":   "tp-link",
	"omada":  "tp-link",
	"archer": "tp-link",
	"tplink": "tp-link",

	// qBittorrent's own nickname ("qBit Manage")
	"qbit": "qbittorrent",

	// Ubiquiti family
	"ubnt":       "ubiquiti",
	"edgemax":    "ubiquiti",
	"edgerouter": "ubiquiti",
	"amplifi":    "ubiquiti",

	// Netgear family
	"orbi":      "netgear",
	"nighthawk": "netgear",

	// Google family
	"nest":       "google-home",
	"chromecast": "google-chrome",

	// Amazon family
	"echo":   "alexa",
	"ring":   "amazon",
	"kindle": "amazon",
	"firetv": "amazon",

	// Home Assistant
	"hass":          "home-assistant",
	"hassio":        "home-assistant",
	"homeassistant": "home-assistant",

	// Smart displays/clocks (Ulanzi runs AWTRIX/ESPHome)
	"ulanzi": "esphome",
	"awtrix": "esphome",

	// Pi-hole / AdGuard
	"pihole":  "pi-hole",
	"adguard": "adguard-home",

	// NAS brands
	"dsm":       "synology",
	"freenas":   "truenas-core",
	"truenas":   "truenas-scale",
	"xpenology": "synology",

	// Virtualization
	"pve":     "proxmox",
	"esxi":    "vmware-esxi",
	"vcenter": "vmware",
	"vsphere": "vmware",

	// Container orchestration
	"k8s":      "kubernetes",
	"kubectl":  "kubernetes",
	"microk8s": "kubernetes",
	"swarm":    "docker",

	// Networking/Firewall
	"fortigate": "fortinet",

	// VPN
	"wg": "wireguard",

	// Password managers
	"keepass": "keepassxc",

	// Reverse proxy
	"npm": "nginx-proxy-manager",

	// Monitoring
	"influx": "influxdb",

	// Cloudflare
	"cloudflared": "cloudflare",

	// Databases
	"postgres": "postgresql",
	"mongo":    "mongodb",
}
