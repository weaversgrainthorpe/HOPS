package discovery

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// appSite serves a page whose content names body's app, on 127.0.0.1.
func appSite(t *testing.T, body string) int {
	t.Helper()
	return loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
}

const (
	jellyfinPage = "<html><head><title>Jellyfin</title></head><body>jellyfin-web</body></html>"
	sonarrPage   = "<html><head><title>Sonarr</title></head><body>Sonarr</body></html>"
)

// rowOf is the row whose host is host (nil: none).
func rowOf(rows []*Result, host string, port int) *Result {
	for _, r := range rows {
		if r.Host == host && r.Port == port {
			return r
		}
	}
	return nil
}

func strList(v interface{}) []string {
	l, _ := v.([]interface{})
	var out []string
	for _, x := range l {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// Task 160: a notes file with a name and an address that answer as the same
// app: one row, by name, with the address folded in (the same-site group).
func TestFilePageMatchFoldsOneToOne(t *testing.T) {
	port := appSite(t, jellyfinPage)
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: port},
		{Scheme: "http", Host: "127.0.0.1", Port: port},
	}, nil)
	if len(rows) != 1 || rows[0].Host != "media.home.example" {
		t.Fatalf("rows = %+v", rows)
	}
	want := fmt.Sprintf("127.0.0.1:%d", port)
	if got := strList(rows[0].RawFingerprint["sameSite"]); len(got) != 1 || got[0] != want {
		t.Errorf("sameSite = %v, want [%s]", got, want)
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.Rows != 1 || s.SameSite != 1 || s.Found != 2 || s.NoLink {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if why, ok := reasonIn(t, store, sc.ID, FileGroupSameSite, "http://"+want); !ok || why != "media.home.example" {
		t.Errorf("same-site group: %q %v (%+v)", why, ok, n.Groups[FileGroupSameSite])
	}
}

// Task 160: two addresses of the same app and one name: never folded, and
// each address row says which name it may be the same site as.
func TestFilePageMatchAmbiguousNotFolded(t *testing.T) {
	p1, p2 := appSite(t, jellyfinPage), appSite(t, jellyfinPage)
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: p1},
		{Scheme: "http", Host: "127.0.0.1", Port: p1},
		{Scheme: "http", Host: "127.0.0.1", Port: p2},
	}, nil)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	nameLink := fmt.Sprintf("http://media.home.example:%d/", p1)
	for _, p := range []int{p1, p2} {
		r := rowOf(rows, "127.0.0.1", p)
		if r == nil {
			t.Fatalf("no row for port %d", p)
		}
		if got := strList(r.RawFingerprint["maybeSame"]); len(got) != 1 || got[0] != nameLink {
			t.Errorf("port %d: maybeSame = %v", p, got)
		}
	}
	if r := rowOf(rows, "media.home.example", p1); r == nil || r.RawFingerprint["sameSite"] != nil || r.RawFingerprint["maybeSame"] != nil {
		t.Errorf("name row = %+v", r)
	}
	n := notesOf(t, store, sc.ID)
	// Every row is linked or says it may be: nothing left unsaid, so no note.
	if s := n.Summary; s.Rows != 3 || s.SameSite != 0 || s.NoLink || s.Unlinked != 0 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
}

// Task 160: one address and two names of the same app: never folded.
func TestFilePageMatchTwoNamesNotFolded(t *testing.T) {
	port := appSite(t, jellyfinPage)
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}, "films.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: port},
		{Scheme: "http", Host: "films.home.example", Port: port},
		{Scheme: "http", Host: "127.0.0.1", Port: port},
	}, nil)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	got := strList(rowOf(rows, "127.0.0.1", port).RawFingerprint["maybeSame"])
	if len(got) != 2 || !strings.Contains(got[0], "films.home.example") || !strings.Contains(got[1], "media.home.example") {
		t.Errorf("maybeSame = %v", got)
	}
	addsUp(t, notesOf(t, store, sc.ID).Summary)
}

// Task 160: a proxy pair read from the file wins over the page match: the
// paired name takes its own address, and another address of the same app is
// not folded into it (nor noted, nor said as "couldn't tell").
func TestFilePageMatchProxyPairWins(t *testing.T) {
	p1, p2 := appSite(t, jellyfinPage), appSite(t, jellyfinPage)
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}})
	name := FileAddress{Scheme: "http", Host: "media.home.example", Port: p1}
	upstream := FileAddress{Host: "127.0.0.1", Port: p1}
	other := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p2}
	o, store, _ := newLimitsOrchestrator(t)
	_, _, sc, rows := submitPlanAndWait(t, o, store, &FilePlan{
		Addresses: []FileAddress{name, upstream, other},
		Proxies:   []ProxyPair{{Name: name.Host, Upstream: upstream}},
	})
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	nr := rowOf(rows, "media.home.example", p1)
	if nr == nil || len(strList(nr.RawFingerprint["behind"])) != 1 || nr.RawFingerprint["sameSite"] != nil {
		t.Errorf("name row = %+v", nr)
	}
	if or := rowOf(rows, "127.0.0.1", p2); or == nil || or.RawFingerprint["maybeSame"] != nil {
		t.Errorf("other address row = %+v", or)
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.BehindProxy != 1 || s.SameSite != 0 || s.Rows != 2 || s.NoLink {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
}

// Task 160: different apps never link, and a name and an address with no
// link at all are said (NoLink); a file of names alone says nothing.
func TestFilePageMatchDifferentAppsSaid(t *testing.T) {
	media, tv := appSite(t, jellyfinPage), appSite(t, sonarrPage)
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}, "tv.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: media},
		{Scheme: "http", Host: "127.0.0.1", Port: tv},
	}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		if r.RawFingerprint["sameSite"] != nil || r.RawFingerprint["maybeSame"] != nil {
			t.Errorf("linked across apps: %+v", r)
		}
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; !s.NoLink || s.SameSite != 0 || s.Rows != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)

	// Names only: nothing to link, nothing said.
	_, store2, sc2, _ := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: media},
		{Scheme: "http", Host: "tv.home.example", Port: tv},
	}, nil)
	if s := notesOf(t, store2, sc2.ID).Summary; s.NoLink {
		t.Errorf("names only said no link: %+v", s)
	}
}

// Task 160: an address whose app HOPS doesn't know is never linked by page
// (nothing to compare), and the check says it couldn't tell.
func TestFilePageMatchUnknownAppNotLinked(t *testing.T) {
	port := appSite(t, "<title>Home Wiki</title>")
	withFakeFileDNS(t, map[string][]string{"wiki.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "wiki.home.example", Port: port},
		{Scheme: "http", Host: "127.0.0.1", Port: port},
	}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if s := notesOf(t, store, sc.ID).Summary; !s.NoLink {
		t.Errorf("summary = %+v", s)
	}
}

// Task 160: the same rule as Your domain, in one place.
func TestSameAppPageIsContentOnly(t *testing.T) {
	var jf httpFingerprintDetector
	for _, d := range coreDetectors() {
		if hp, ok := d.(httpFingerprintDetector); ok && hp.id == "core/jellyfin" {
			jf = hp
		}
	}
	if jf.id == "" {
		t.Skip("no jellyfin detector")
	}
	if !sameAppPage(jf, &HTTPSnapshot{Body: []byte(jellyfinPage)}) {
		t.Error("jellyfin page not recognised")
	}
	if sameAppPage(jf, &HTTPSnapshot{Body: []byte(sonarrPage)}) || sameAppPage(jf, nil) {
		t.Error("another page recognised as jellyfin")
	}
}

// Task 160 (controller's addition): some names and addresses linked, others
// left with no link and nothing said: the notes say how many, never silent.
func TestFilePageMatchPartlyLinkedSaid(t *testing.T) {
	media, tv, wiki := appSite(t, jellyfinPage), appSite(t, sonarrPage), appSite(t, "<title>Home Wiki</title>")
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}, "tv.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: media},
		{Scheme: "http", Host: "127.0.0.1", Port: media}, // folded into media
		{Scheme: "http", Host: "tv.home.example", Port: tv},
		{Scheme: "http", Host: "127.0.0.1", Port: wiki}, // no app known: can't be linked
	}, nil)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.SameSite != 1 || s.NoLink || s.Unlinked != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if got := unlinkedText(2); got != "HOPS couldn't tell which name goes to which address for 2 of the sites in this file, so some may be listed twice: once by name and once by address." {
		t.Errorf("text = %q", got)
	}
}

// Task 160: all linked (folded): neither note.
func TestFilePageMatchAllLinkedNoNote(t *testing.T) {
	port := appSite(t, jellyfinPage)
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}})
	_, store, sc, _ := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: port},
		{Scheme: "http", Host: "127.0.0.1", Port: port},
	}, nil)
	if s := notesOf(t, store, sc.ID).Summary; s.NoLink || s.Unlinked != 0 {
		t.Errorf("summary = %+v", s)
	}
}

// pvePage is a Proxmox node's page with its title and declared icon.
func pvePage(title, icon string) string {
	return `<html><head><title>` + title + `</title><link rel="icon" href="` + icon + `"></head><body>Proxmox Virtual Environment</body></html>`
}

// Task 160 ruling: two Proxmox nodes (the same app, different titles) and
// one name: never folded, the address says it may be the same site.
func TestFilePageMatchSameAppOtherTitleNotFolded(t *testing.T) {
	node1 := appSite(t, pvePage("pve1 - Proxmox Virtual Environment", "/pve2/images/logo-128.png"))
	node2 := appSite(t, pvePage("pve2 - Proxmox Virtual Environment", "/pve2/images/logo-128.png"))
	withFakeFileDNS(t, map[string][]string{"pve.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "pve.home.example", Port: node1},
		{Scheme: "http", Host: "127.0.0.1", Port: node2},
	}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if got := strList(rowOf(rows, "127.0.0.1", node2).RawFingerprint["maybeSame"]); len(got) != 1 || !strings.Contains(got[0], "pve.home.example") {
		t.Errorf("maybeSame = %v", got)
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.SameSite != 0 || s.Rows != 2 || s.NoLink || s.Unlinked != 0 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
}

// Task 160 ruling: the same title (any case, trimmed) and the same icon,
// one-to-one: folded. The same title but another icon: not folded.
func TestFilePageMatchTitleAndIcon(t *testing.T) {
	page := appSite(t, pvePage("pve1 - Proxmox Virtual Environment", "/pve2/images/logo-128.png"))
	same := appSite(t, pvePage("  PVE1 - Proxmox Virtual Environment ", "/pve2/images/logo-128.png"))
	withFakeFileDNS(t, map[string][]string{"pve.home.example": {"127.0.0.1"}})
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "pve.home.example", Port: page},
		{Scheme: "http", Host: "127.0.0.1", Port: same},
	}, nil)
	if len(rows) != 1 || len(strList(rows[0].RawFingerprint["sameSite"])) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	addsUp(t, notesOf(t, store, sc.ID).Summary)

	other := appSite(t, pvePage("pve1 - Proxmox Virtual Environment", "/other/icon.png"))
	_, _, _, rows = runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "pve.home.example", Port: page},
		{Scheme: "http", Host: "127.0.0.1", Port: other},
	}, nil)
	if len(rows) != 2 || rowOf(rows, "127.0.0.1", other).RawFingerprint["maybeSame"] == nil {
		t.Errorf("another icon folded: %+v", rows)
	}
}

// Task 160 ruling: the same app with no title to compare: never folded.
func TestFilePageMatchNoTitleNotFolded(t *testing.T) {
	port := appSite(t, "<html><body>jellyfin-web</body></html>")
	withFakeFileDNS(t, map[string][]string{"media.home.example": {"127.0.0.1"}})
	_, _, _, rows := runFileCheckFor(t, []FileAddress{
		{Scheme: "http", Host: "media.home.example", Port: port},
		{Scheme: "http", Host: "127.0.0.1", Port: port},
	}, nil)
	if len(rows) != 2 || rowOf(rows, "127.0.0.1", port).RawFingerprint["maybeSame"] == nil {
		t.Errorf("rows = %+v", rows)
	}
}
