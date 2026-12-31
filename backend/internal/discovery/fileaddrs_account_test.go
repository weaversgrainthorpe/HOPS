package discovery

import (
	"fmt"
	"slices"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Task 9.11, A11-01: every address written in full (http://…) in any file is checked, or listed with why. A name with
// an underscore, of one word, or with a digit in its last part is real on a home network: it is checked.
func TestExtractEveryFullAddressIsAccountedFor(t *testing.T) {
	const unread = scanfacts.FileFavouriteUnreadable
	for _, c := range []struct {
		text, want string
		unread     []Favourite
	}{
		{"http://home_assistant.lan:8123/ http://nas:5000/ http://web.vlan10/x\n",
			"http|home_assistant.lan|8123| http|nas|5000| http|web.vlan10|0|/x", nil},
		{"Home,http://home_assistant:8123/lovelace\n", "http|home_assistant|8123|/lovelace", nil},
		{"healthcheck: curl http://localhost:3000/\n", "http|localhost|3000|", nil},
		// HOPS can't read these: each is listed, once, by its host and port only.
		{"http://nas.lan:99999/x?token=1 http://nas.lan:99999/y http://bücher.lan/\nhttps://me:pw@192.168.1.300/\n", "",
			[]Favourite{{Name: "nas.lan:99999", Why: unread}, {Name: "bücher.lan", Why: unread}, {Name: "192.168.1.300", Why: unread}}},
		// Nor one with an "@" further on its line (hideSignIns): it may be the start of a user name and password.
		{"http://nas.lan:99999/x https://me:pw@192.168.1.300/\n", "",
			[]Favourite{{Name: "an address", Why: unread}, {Name: "192.168.1.300", Why: unread}}},
		{"http://me:pa?ss@nas.lan/\n", "", []Favourite{{Name: "an address", Why: unread}}},
		// Not an address: a setting or a wildcard in its place, or nothing after http://.
		{"return 301 https://$host$request_uri; http://*:80 http://... http://{host}\n", "", nil},
	} {
		ex := ExtractAddresses(c.text)
		if got, want := fmt.Sprint(hostPorts(ex)), "["+c.want+"]"; got != want {
			t.Errorf("%q: got %s, want %s", c.text, got, want)
		}
		if !slices.Equal(ex.Favourites, c.unread) {
			t.Errorf("%q: listed as not read %+v, want %+v", c.text, ex.Favourites, c.unread)
		}
		if n := FileAddressCount(ex); n != len(ex.Addresses)+len(c.unread) {
			t.Errorf("%q: the file counts %d", c.text, n)
		}
	}
	// A bookmark's address is read by the same rule.
	ex := ExtractAddresses("<DT><A HREF=\"http://home_assistant.lan:8123/\">Home</A>\n<DT><A HREF=\"http://nas.lan:99999/\">NAS</A>\n")
	if got := fmt.Sprint(hostPorts(ex)); got != "[http|home_assistant.lan|8123|]" || !slices.Equal(ex.Favourites, []Favourite{{Name: `"NAS"`, Why: unread}}) {
		t.Errorf("bookmarks: %s, %+v", got, ex.Favourites)
	}
}

// Where a proxy forwards to a container ("http://sonarr:8989") or to a block of its own settings
// ("http://grafana_up"), that is no site of its own: its names are counted (ProxyNoAddress) or paired.
func TestExtractProxyTargetsThatArentSites(t *testing.T) {
	for _, c := range []struct {
		text, want string
		noAddress  int
	}{
		{"upstream grafana_up { server 192.0.2.5:3000; }\nserver {\n server_name grafana.example.com;\n listen 80;\n location / { proxy_pass http://grafana_up; }\n}\n" +
			"server {\n server_name tv.example.com;\n location / { proxy_pass http://sonarr:8989; }\n}\n",
			"|192.0.2.5|3000| |grafana.example.com|0| |tv.example.com|0|", 1},
		{"tv.example.com {\n\treverse_proxy http://sonarr:8989\n}\n", "|tv.example.com|0|", 1},
		{"<VirtualHost *:80>\nServerName tv.example.com\nProxyPass / http://sonarr:8989/\n</VirtualHost>\n", "|tv.example.com|0|", 1},
		// Beside a named site, one forwarded to from a block with no name, and an address of the same machine written
		// elsewhere: no count says either, so both are checked (Task 9.10, R11-4).
		{"server {\n server_name tv.example.com;\n location / { proxy_pass http://plex:32400; }\n}\n" +
			"server {\n server_name _;\n location / { proxy_pass http://sonarr:8989; }\n}\n# admin page: http://plex:8080/\n",
			"http|sonarr|8989| http|plex|8080| |tv.example.com|0|", 1},
		// The same from a block whose only names aren't a site's: nginx's own default (localhost), none, one word, or a
		// pattern (Task 9.08, R10-5).
		{"server {\n server_name tv.example.com;\n location / { proxy_pass http://plex:32400; }\n}\n" +
			"server {\n server_name localhost;\n location / { proxy_pass http://sonarr:8989; }\n}\n" +
			"server {\n server_name \"\";\n location / { proxy_pass http://radarr:7878; }\n}\n" +
			"server {\n server_name media;\n location / { proxy_pass http://lidarr:8686; }\n}\n" +
			"server {\n server_name *.example.com;\n location / { proxy_pass http://bazarr:6767; }\n}\n",
			"http|sonarr|8989| http|radarr|7878| http|lidarr|8686| http|bazarr|6767| |tv.example.com|0|", 1},
		// Forwarded to under no name: nothing else says it, so it is checked.
		{"server {\n server_name _;\n location / { proxy_pass http://sonarr:8989; }\n}\n", "http|sonarr|8989|", 0},
	} {
		ex := ExtractAddresses(c.text)
		if got, want := fmt.Sprint(hostPorts(ex)), "["+c.want+"]"; got != want || ex.ProxyNoAddress != c.noAddress || len(ex.Favourites) != 0 {
			t.Errorf("%q: got %s, no address %d, not read %+v; want %s and %d", c.text, got, ex.ProxyNoAddress, ex.Favourites, want, c.noAddress)
		}
	}
}

// The check lists an address HOPS couldn't read under Not checked, and the counts add up.
func TestFileCheckListsAnAddressItCouldntRead(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{})
	o, _ := newLimitsOrchestrator(t)
	_, _, d, _ := submitPlanAndWait(t, o, PlanFromExtracted(ExtractAddresses("http://nas.lan:99999/\nhttp://home_assistant:8123/\n")))
	if e, ok := reasonIn(t, o, FileGroupNotChecked, "nas.lan:99999"); !ok || e.Reason != scanfacts.FileFavouriteUnreadable {
		t.Errorf("not listed: %+v", d.entries)
	}
	if _, ok := reasonIn(t, o, FileGroupLookup, "http://home_assistant:8123"); !ok {
		t.Errorf("the name wasn't looked up: %+v", d.entries)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// Task 9.11, A11-14: a bookmark's address is read as the browser means it: its HTML codes (&#39; for ', &amp; for &) are
// undone first, as its title's are, so a code's "#" never cuts the address.
func TestBookmarkAddressWithHTMLCodes(t *testing.T) {
	for _, c := range []struct{ href, want string }{
		{"http://nas.lan/o&#39;brien/", "http|nas.lan|0|/o'brien/"},
		{"http://nas.lan/a&amp;b?x=1&amp;y=2", "http|nas.lan|0|/a&b"},
		{"http&#58;//nas.lan:5000/", "http|nas.lan|5000|"},
	} {
		ex := ExtractAddresses("<DT><A HREF=\"" + c.href + "\">NAS</A>\n")
		if got := fmt.Sprint(hostPorts(ex)); got != "["+c.want+"]" {
			t.Errorf("%s: got %s, want %s", c.href, got, c.want)
		}
	}
}

// Task 9.11, A11-d3: an address written with no http:// and a path that starts with a digit is one site's address. Only
// "/" and a whole number 0 to 31 (or a netmask) after an IP address makes it a range, and that is listed, with why.
func TestExtractAPathThatStartsWithADigitIsNoRange(t *testing.T) {
	const unread = scanfacts.FileFavouriteUnreadable
	for _, c := range []struct {
		text, want string
		ranges     []Favourite
	}{
		{"192.168.1.20/3dprint 192.168.1.21/33 192.168.1.22/24/x 192.168.1.23/3.html\n",
			"|192.168.1.20|0| |192.168.1.21|0| |192.168.1.22|0| |192.168.1.23|0|", nil},
		{"192.168.1.20:8080/2 nas.lan/24\n", "|192.168.1.20|8080| |nas.lan|0|", nil},
		{"allow 10.0.0.0/8, 192.168.1.0/255.255.255.0; and 10.0.0.0/8. Also 192.0.2.4/31\n", "",
			[]Favourite{{Name: "10.0.0.0/8", Why: unread}, {Name: "192.168.1.0/255.255.255.0", Why: unread}, {Name: "192.0.2.4/31", Why: unread}}},
		// The whole of an address, as WireGuard writes it, is that one address (Task 9.10, R11-5).
		{"AllowedIPs = 10.0.0.2/32, 10.0.0.3/255.255.255.255\nAddress = [fd00::5]/128\n", "|fd00::5|0| |10.0.0.2|0| |10.0.0.3|0|", nil},
		{"0.0.0.0/0 224.0.0.0/4\n", "", nil}, // no machine's address, with or without the "/"
	} {
		ex := ExtractAddresses(c.text)
		if got, want := fmt.Sprint(hostPorts(ex)), "["+c.want+"]"; got != want {
			t.Errorf("%q: got %s, want %s", c.text, got, want)
		}
		if !slices.Equal(ex.Favourites, c.ranges) {
			t.Errorf("%q: listed %+v, want %+v", c.text, ex.Favourites, c.ranges)
		}
	}
}

// Task 9.10, R11-8: a home name with an underscore is an address without http:// too; any other word with one (a
// file, a setting, a service's own name) isn't.
func TestExtractABareHomeNameWithAnUnderscore(t *testing.T) {
	ex := ExtractAddresses("home_assistant.lan:8123, tv_box.home.arpa\nmy_site.conf some_key.value_x _http._tcp.local x._tcp.local a_b.example.com nas_.lan_\n")
	if got := fmt.Sprint(hostPorts(ex)); got != "[|home_assistant.lan|8123| |tv_box.home.arpa|0|]" {
		t.Errorf("got %s", got)
	}
}
