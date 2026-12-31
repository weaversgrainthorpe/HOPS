package discovery

// Favourites files (phase 3.7c d2, owner 2026-12-13): a browser's bookmarks export (the Netscape bookmark HTML
// every browser writes) and a Windows favourite (.url) are read for their favourites' addresses only (each <A
// HREF="…">, each URL=), never for the words in their titles, folder names, notes or code: a bookmarklet's
// "location.href" or a title such as "Amazon.co.uk" is not a site. The text is walked once, in place (no second
// copy, no page model), so a big export reads as lean as any other file. A favourite whose address isn't a website
// (a bookmarklet, one of the browser's own pages) is listed once, by its title, and never read inside.

import (
	stdhtml "html"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Favourite is one favourite of a favourites file that isn't a website: a bookmarklet, one of the browser's own
// pages or lists, a file, another kind of address, or one with no address HOPS can read. Name is how it is listed:
// favouriteName's; Why its reason (scanfacts' FileFavourite…); Scheme,
// for FileFavouriteOther only, how its address starts ("mailto:"). An address in any other file that HOPS can't
// read is listed the same way (Extracted.Favourites).
type Favourite struct {
	Name, Why, Scheme string
	// More: how many further addresses this line stands for (addrSet.leftOut); 0 for every other line.
	More int
}

// maxFavouriteTitle: the longest title (in characters) a favourite is listed by; a longer one is "a favourite".
const maxFavouriteTitle = 60

// unnamedFavourite is how a favourite with no title, or a long one, is listed.
const unnamedFavourite = "a favourite"

// isBookmarksExport: text is a browser's bookmarks export: its doctype near the start, or the <DT><A lines of
// one (every browser writes them, in capitals; some tools in small letters).
func isBookmarksExport(text string) bool {
	return indexFold(text[:min(len(text), 1024)], "<!DOCTYPE NETSCAPE-Bookmark-file") >= 0 ||
		strings.Contains(text, "<DT><A ") || strings.Contains(text, "<dt><a ")
}

// isInternetShortcut: text is a Windows favourite (.url): it has an [InternetShortcut] section (Windows writes it
// so, at the start of a line).
func isInternetShortcut(text string) bool {
	for i := 0; ; {
		k := strings.Index(text[i:], "[InternetShortcut]")
		if k < 0 {
			return false
		}
		at := i + k
		if at == 0 || text[at-1] == '\n' || text[at-1] == '\r' || strings.HasSuffix(text[:at], "\ufeff") {
			return true
		}
		i = at + 1
	}
}

// favouriteReader collects a favourites file's web addresses (in addrSet, with its limit) and its other
// favourites, which share that limit.
type favouriteReader struct {
	set  addrSet
	favs []Favourite
	cut  int // favourites cut so far (each one counted)
}

// link reads one favourite: its address as written (href) and its title as written ("" for none).
func (r *favouriteReader) link(href, title string) {
	href = strings.TrimSpace(href)
	scheme, ok := schemeOf(href)
	switch {
	case href == "":
		r.other(title, scanfacts.FileFavouriteEmpty, "")
	case !ok:
		r.other(title, scanfacts.FileFavouriteUnreadable, "")
	case scheme == "http" || scheme == "https":
		a, ok := parseFileURL(withoutQuery(href))
		if !ok {
			r.other(title, scanfacts.FileFavouriteUnreadable, "")
			return
		}
		r.set.add(a)
	case scheme == "javascript":
		r.other(title, scanfacts.FileFavouriteScript, "")
	case scheme == "place":
		r.other(title, scanfacts.FileFavouriteList, "")
	case browserSchemes[scheme] || strings.HasSuffix(scheme, "-extension"):
		r.other(title, scanfacts.FileFavouriteBrowser, "")
	case scheme == "file":
		r.other(title, scanfacts.FileFavouriteFile, "")
	case strings.Contains(href, "@") && !strings.Contains(href, "://") && scheme != "mailto":
		r.other(title, scanfacts.FileFavouriteUnreadable, "") // "name:password@nas.lan": its start is no kind of address
	default:
		r.other(title, scanfacts.FileFavouriteOther, scheme+":")
	}
}

// withoutQuery is a favourite's address up to its first "?" or "#", when an "@" past that is part of its page
// ("https://mail.example.com/?authuser=me@example.com"): a browser writes every address with a "/" before them, and no
// ":" stands before the "@", so none of it is a user name and password (signInEnds). Any other address is href itself.
func withoutQuery(href string) string {
	k, at := strings.IndexAny(href, "?#"), strings.LastIndexByte(href, '@')
	if k < 0 || at < k {
		return href
	}
	_, toAt, _ := strings.Cut(href[:at], "://")
	if _, page := authorityOf(href[:k]); page == "" || strings.Contains(toAt, ":") {
		return href
	}
	return href[:k]
}

// browserSchemes are the beginnings of a browser's own pages.
var browserSchemes = map[string]bool{
	"about": true, "chrome": true, "edge": true, "opera": true, "brave": true, "vivaldi": true, "resource": true,
	"view-source": true, "chrome-search": true, "moz": true,
}

// other lists a favourite that isn't a website, within the file's limit (past it, it is counted and listed as not
// read, by its name).
func (r *favouriteReader) other(title, why, scheme string) {
	name := favouriteName(title)
	if r.set.full() {
		r.cut++
		// Each cut favourite is its own: its place makes it so, so each is counted (as far as the overflow memory
		// lasts, as for addresses).
		r.set.cut(FileAddress{Scheme: "favourite", Host: name, Port: r.cut}, scanfacts.FileNotReadTooMany)
		return
	}
	r.set.others++
	r.favs = append(r.favs, Favourite{Name: name, Why: why, Scheme: scheme})
}

// extracted is what the reader found.
func (r *favouriteReader) extracted() Extracted {
	list := r.set.list
	return Extracted{Addresses: list, Copies: r.set.copiesIn(list), NotRead: r.set.notRead, NotReadHosts: r.set.cutHosts,
		Favourites: r.favs}
}

// favouriteName is how a favourite with title is listed: the title in double quotes, its spaces tidied, when it
// is short; else "a favourite". So is a title with an "@" in it: a page with no title is named by its address, which may
// hold a user name and password. Always a string of its own, never a piece of the file's text.
func favouriteName(title string) string {
	if title == "" || len(title) > 8*maxFavouriteTitle {
		return unnamedFavourite
	}
	t := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, stdhtml.UnescapeString(title))), " ")
	if t == "" || utf8.RuneCountInString(t) > maxFavouriteTitle || strings.Contains(t, "@") {
		return unnamedFavourite
	}
	return `"` + t + `"`
}

// schemeOf is how href starts, before its ":" (lower case), if it starts with one (letters first, then letters,
// digits, "+", "-" or ".", at most 32).
func schemeOf(href string) (string, bool) {
	k := strings.IndexByte(href[:min(len(href), 33)], ':')
	if k <= 0 {
		return "", false
	}
	for i := 0; i < k; i++ {
		c := lower(href[i])
		if !('a' <= c && c <= 'z' || i > 0 && ('0' <= c && c <= '9' || c == '+' || c == '-' || c == '.')) {
			return "", false
		}
	}
	return strings.ToLower(href[:k]), true
}

// bookmarkAddresses reads a browser's bookmarks export: each <A …> tag's HREF, with the tag's text as the
// favourite's title. Nothing else in the file is read. A tag that can't be read to its end (no ">", or a quote
// that never closes) means nothing after it can be: it is listed as a favourite HOPS couldn't read, and reading
// stops there.
func bookmarkAddresses(text string) Extracted {
	var r favouriteReader
	for i := 0; i < len(text); {
		k := strings.IndexByte(text[i:], '<')
		if k < 0 {
			break
		}
		at := i + k
		if at+2 >= len(text) || lower(text[at+1]) != 'a' || !isTagSpace(text[at+2]) {
			i = at + 1
			continue
		}
		href, hasHref, end := tagAttr(text, at+2, "href")
		if end < 0 {
			r.other("", scanfacts.FileFavouriteUnreadable, "")
			break
		}
		// Its title: the text up to the next tag (its </A>).
		from := end + 1
		to := strings.IndexByte(text[from:], '<')
		if to < 0 {
			to = len(text) - from
		}
		if hasHref {
			r.link(stdhtml.UnescapeString(href), text[from:from+to])
		}
		i = from + to
	}
	return r.extracted()
}

// isTagSpace: c may stand between a tag's parts.
func isTagSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// tagAttr reads the attributes of the tag whose name ends just before text[i], to its ">": the first one named
// want (any case), whether it was there, and where the ">" is (-1: the tag never ends, or a quote never closes).
func tagAttr(text string, i int, want string) (val string, has bool, end int) {
	for {
		for i < len(text) && isTagSpace(text[i]) {
			i++
		}
		if i >= len(text) {
			return "", false, -1
		}
		switch text[i] {
		case '>':
			return val, has, i
		case '/':
			i++
			continue
		}
		j := i
		for j < len(text) && !isTagSpace(text[j]) && text[j] != '=' && text[j] != '>' && text[j] != '/' {
			j++
		}
		name := text[i:j]
		i = j
		for i < len(text) && isTagSpace(text[i]) {
			i++
		}
		v := ""
		if i < len(text) && text[i] == '=' {
			i++
			for i < len(text) && isTagSpace(text[i]) {
				i++
			}
			if i < len(text) && (text[i] == '"' || text[i] == '\'') {
				q := text[i]
				k := strings.IndexByte(text[i+1:], q)
				if k < 0 {
					return "", false, -1
				}
				v = text[i+1 : i+1+k]
				i += k + 2
			} else {
				j := i
				for j < len(text) && !isTagSpace(text[j]) && text[j] != '>' {
					j++
				}
				v = text[i:j]
				i = j
			}
		}
		if !has && strings.EqualFold(name, want) {
			val, has = v, true
		}
	}
}

// shortcutAddresses reads a Windows favourite (.url): the URL= of each [InternetShortcut] section, nothing else
// (not its IconFile=, nor any other line). A .url has no title, so a favourite that isn't a website is
// "a favourite".
func shortcutAddresses(text string) Extracted {
	var r favouriteReader
	in := false
	for line := range strings.Lines(text) {
		l := strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if strings.HasPrefix(l, "[") {
			in = strings.EqualFold(l, "[InternetShortcut]")
			continue
		}
		if k, v, ok := strings.Cut(l, "="); in && ok && strings.EqualFold(strings.TrimSpace(k), "URL") {
			r.link(v, "")
		}
	}
	return r.extracted()
}

// indexFold is the first index of sub in s, ignoring ASCII case, or -1. It makes no copy of s (a file may be 200 MB).
func indexFold(s, sub string) int {
	n := len(sub)
	if n == 0 {
		return 0
	}
	first := lower(sub[0])
	for i := 0; i+n <= len(s); i++ {
		if lower(s[i]) != first {
			continue
		}
		j := 1
		for j < n && lower(s[i+j]) == lower(sub[j]) {
			j++
		}
		if j == n {
			return i
		}
	}
	return -1
}
