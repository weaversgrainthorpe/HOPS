package discovery

import (
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c d2 (owner 2026-12-13): a browser's favourites file is read for its favourites' addresses only (HREF,
// URL=), never for words in their titles, notes or code. A favourite that isn't a website (a bookmarklet, one of
// the browser's own pages) is listed once, never read inside.

const bookmarkletExport = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<!-- This is an automatically generated file.
     It will be read and overwritten.
     DO NOT EDIT! -->
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><H3 ADD_DATE="1700000000">Servers on files.example.net</H3>
    <DL><p>
        <DT><A HREF="https://www.example.co.uk/" ADD_DATE="1700000001" ICON="data:image/png;base64,iVBORw0KGgo=">Amazon.co.uk</A>
        <DT><A HREF="http://dash.example.lan:8080/" ADD_DATE="1700000002">heimdall.example.lan:8080</A>
        <DD>Notes about nas.example.lan and 192.0.2.44
        <DT><A HREF="javascript:(function(){var l=location;l.href='https://share.example.com/add?u='+encodeURIComponent(location.href)+'&amp;o='+location.origin;window.open('http://pop.example.org:81/x')})();" ADD_DATE="1700000003">Send to Share</A>
        <DT><A HREF="javascript:void(document.title)" ADD_DATE="1700000004">A bookmarklet whose title is far longer than anyone would want to read in a list of addresses</A>
        <DT><A HREF="place:sort=8&amp;maxResults=10" ADD_DATE="1700000005">Most Visited</A>
        <DT><A HREF="about:config">Settings page</A>
        <DT><A HREF="chrome://flags/">Flags</A>
        <DT><A HREF="file:///home/me/notes.txt">Notes file</A>
        <DT><A HREF="mailto:me@example.com">Write to me</A>
        <DT><A HREF="http://nas:5000/">NAS by its short name</A>
    </DL><p>
</DL><p>
`

func TestExtractBookmarksExportReadsOnlyItsLinks(t *testing.T) {
	ex := ExtractAddresses(bookmarkletExport)
	want := []string{"https|www.example.co.uk|0|", "http|dash.example.lan|8080|", "http|nas|5000|"}
	if got := hostPorts(ex); !slices.Equal(got, want) {
		t.Errorf("addresses %v, want only the favourites' own %v", got, want)
	}
	for _, a := range ex.Addresses {
		for _, never := range []string{"location", "l.href", "amazon", "share.example.com", "pop.example.org", "files.example.net", "heimdall", "192.0.2.44"} {
			if containsFold(a.Host, never) {
				t.Errorf("read %q from a title, a note or a bookmarklet's code", a.Host)
			}
		}
	}
	if len(ex.Paths) != 0 {
		t.Errorf("path words %v read from a favourites file", ex.Paths)
	}
	wantFavs := []Favourite{
		{Name: `"Send to Share"`, Why: scanfacts.FileFavouriteScript},
		{Name: "a favourite", Why: scanfacts.FileFavouriteScript},
		{Name: `"Most Visited"`, Why: scanfacts.FileFavouriteList},
		{Name: `"Settings page"`, Why: scanfacts.FileFavouriteBrowser},
		{Name: `"Flags"`, Why: scanfacts.FileFavouriteBrowser},
		{Name: `"Notes file"`, Why: scanfacts.FileFavouriteFile},
		{Name: `"Write to me"`, Why: scanfacts.FileFavouriteOther, Scheme: "mailto:"},
	}
	if !slices.Equal(ex.Favourites, wantFavs) {
		t.Errorf("favourites listed\n %+v\nwant\n %+v", ex.Favourites, wantFavs)
	}
	if n := FileAddressCount(ex); n != len(want)+len(wantFavs) {
		t.Errorf("the file counts %d, want %d (each favourite once)", n, len(want)+len(wantFavs))
	}
}

// The doctype isn't needed: the <DT><A bookmark lines every browser writes are enough.
func TestExtractBookmarksWithoutTheirDoctype(t *testing.T) {
	ex := ExtractAddresses(`<DL><p>
<DT><A HREF="https://wiki.example.lan/">Wiki on old.example.lan</A>
<DT><A HREF="javascript:alert(location.href)">Where am I</A>
</DL>`)
	if got := hostPorts(ex); !slices.Equal(got, []string{"https|wiki.example.lan|0|"}) {
		t.Errorf("addresses %v", got)
	}
	if len(ex.Favourites) != 1 || ex.Favourites[0].Why != scanfacts.FileFavouriteScript {
		t.Errorf("favourites %+v", ex.Favourites)
	}
}

func TestExtractInternetShortcutReadsOnlyItsURL(t *testing.T) {
	ex := ExtractAddresses("[{000214A0-0000-0000-C000-000000000046}]\r\nProp3=19,11\r\n[InternetShortcut]\r\nIDList=\r\n" +
		"URL=https://drive.example.com/files?id=7\r\nIconFile=https://drive.example.com/favicon.ico\r\nIconIndex=1\r\n" +
		"HotKey=0\r\nWorkingDirectory=C:\\Users\\me\\tools.example.org\r\n")
	if got := hostPorts(ex); !slices.Equal(got, []string{"https|drive.example.com|0|/files"}) {
		t.Errorf("addresses %v, want only its URL=", got)
	}
	ex = ExtractAddresses("[InternetShortcut]\nURL=javascript:location.href='https://x.example.com'\n")
	if len(ex.Addresses) != 0 || len(ex.Favourites) != 1 || ex.Favourites[0] != (Favourite{Name: "a favourite", Why: scanfacts.FileFavouriteScript}) {
		t.Errorf("a bookmarklet favourite: addresses %v, favourites %+v", hostPorts(ex), ex.Favourites)
	}
}

// Guard: the kinds of file that need it still have their loose names read (a plain list, a Caddyfile).
func TestExtractLooseNamesStillReadInPlainFiles(t *testing.T) {
	ex := ExtractAddresses("nas.example.lan:5000\n192.0.2.7\nhttp://grafana.example.lan/d/x\n")
	if got := hostPorts(ex); !slices.Equal(got, []string{"http|grafana.example.lan|0|/d/x", "|nas.example.lan|5000|", "|192.0.2.7|0|"}) {
		t.Errorf("plain list: %v", got)
	}
	ex = ExtractAddresses("wiki.example.lan {\n\treverse_proxy 192.0.2.5:3000\n}\n")
	if got := hostPorts(ex); !slices.Contains(got, "|wiki.example.lan|0|") || !slices.Contains(got, "|192.0.2.5|3000|") {
		t.Errorf("Caddyfile: %v", got)
	}
	if len(ex.Favourites) != 0 {
		t.Errorf("favourites in a Caddyfile: %+v", ex.Favourites)
	}
	// An HTML page that isn't a favourites file (no <DT><A lines) is still read as text.
	ex = ExtractAddresses(`<html><body><a href="http://nas.example.lan/">NAS</a> and printer.example.lan</body></html>`)
	if got := hostPorts(ex); !slices.Contains(got, "|printer.example.lan|0|") {
		t.Errorf("an HTML page: %v", got)
	}
}

// The favourites share the 10,000 a file is read for: past it, each is counted and listed as not read.
func TestExtractFavouritesShareTheReadLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n")
	for range maxFileAddresses + 5 {
		b.WriteString(`<DT><A HREF="javascript:void(0)">Same</A>` + "\n")
	}
	ex := ExtractAddresses(b.String())
	if len(ex.Favourites) != maxFileAddresses || ex.NotRead != 5 {
		t.Errorf("favourites %d, not read %d", len(ex.Favourites), ex.NotRead)
	}
	if hosts := ex.NotReadHosts[scanfacts.FileNotReadTooMany]; len(hosts) != 1 || hosts[0] != `"Same"` {
		t.Errorf("not read listed %v", hosts)
	}
	if FileAddressCount(ex) != maxFileAddresses+5 {
		t.Errorf("count %d", FileAddressCount(ex))
	}
}

// A favourites file's favourites are each listed under Not checked, with why, and the counts add up.
func TestFileCheckListsFavouritesThatArentWebsites(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{})
	favs := []Favourite{{Name: `"Send to Share"`, Why: scanfacts.FileFavouriteScript},
		{Name: `"Write to me"`, Why: scanfacts.FileFavouriteOther, Scheme: "mailto:"}}
	o, _ := newLimitsOrchestrator(t)
	_, _, d, rows := submitPlanAndWait(t, o, &FilePlan{Favourites: favs})
	if d.state != StateComplete || len(rows) != 0 || d.scan.File.Found != 2 {
		t.Fatalf("check %s, found %d, rows %+v", d.state, d.scan.File.Found, rows)
	}
	want := []scanfacts.FileEntry{
		{Group: FileGroupNotChecked, Address: `"Send to Share"`, Reason: scanfacts.FileFavouriteScript},
		{Group: FileGroupNotChecked, Address: `"Write to me"`, Reason: scanfacts.FileFavouriteOther, Target: "mailto:"},
	}
	if !slices.Equal(d.entries, want) {
		t.Errorf("entries %+v\nwant    %+v", d.entries, want)
	}
	addsUp(t, notesOf(t, o).Summary)
}
