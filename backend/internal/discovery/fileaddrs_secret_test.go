package discovery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// A user name and password in an address, with any sign in them, however the address is cut at that sign: nothing that
// stands before the "@" is ever listed, checked, stored or logged (Task 9.10, R11-1). Every user name and password
// here is made of the words "usr", "pwd" and the number 4711.
var secretAddresses = []string{
	"http://usr:pwd|pwd@nas.lan/", "http://usr:pwd pwd@nas.lan/", "http://usr:pwd#pwd@nas.lan/",
	"http://usr:pwd?pwd@nas.lan/", "http://usr:pwd/pwd@nas.lan/", "http://usr:pwd\"pwd@nas.lan/",
	"http://usr:pwd'pwd@nas.lan/", "http://usr:pwd{pwd@nas.lan/", "http://usr:pwd(pwd)@nas.lan/",
	"http://usr:pwd^pwd@nas.lan/", "http://usr:pwd`pwd@nas.lan/", "http://usr:pwd\\pwd@nas.lan/",
	"http://usr:pwd<pwd>@nas.lan/", "http://usr:pwd,pwd@nas.lan/", "http://usr:pwd|pwd@192.0.2.5:8080",
	// The user name alone, and one with a sign in it.
	"http://usr@nas.lan/", "http://usr|usr@nas.lan/", "http://usr|usr:pwd@nas.lan/", "http://usr usr:pwd@nas.lan/",
	"http://usr.usr:pwd@nas.lan/", "http://{usr.usr}:pwd@nas.lan/",
	// A password that starts with a number: up to its sign it looks like a port.
	"http://usr:4711<4@nas.lan/", "http://usr:4711|pwd@nas.lan", "http://usr:4711 pwd@nas.lan/",
	"http://usr:4711/pwd@nas.lan/", "http://usr:4711/pwd@nas.lan", "http://usr:4711?pwd@nas.lan/",
	"http://usr:4711#pwd@nas.lan/", "http://usr:4711/pwd|pwd@nas.lan/", "http://usr:4711\"pwd@nas.lan:8080",
	// An "@" in either.
	"http://usr@usr.lan:4711/pwd@nas.lan/", "http://usr:pwd@pwd/pwd@nas.lan/", "http://usr:pwd|pwd@pwd@nas.lan/",
	// A piece of it that looks like a name of its own.
	"http://usr:pwd|pwd.lan|pwd@nas.lan/", "http://usr:pwd pwd.lan pwd@nas.lan/",
	// With no http://.
	"usr.usr:pwd@nas.lan", "ftp://usr.usr:pwd|pwd@nas.lan/",
	// A start that looks just like a site of its own, up to a space, quote or bracket (Task 9.08, R10-1).
	"http://usr:4711 pwd@nas.lan", "http://usr:4711'pwd@nas.lan", "http://usr:4711{pwd}@nas.lan",
	"http://usr:4711(pwd pwd)@nas.lan", "http://usr:4711<pwd pwd@nas.lan", "http://usr:4711?pwd pwd@nas.lan",
	"http://usr:4711#pwd pwd@nas.lan", "http://usr:4711/pwd pwd@nas.lan", "http://usr:471199 pwd@nas.lan",
	"http://usr:4711 http://pwd@nas.lan", "http://usr:4711 pwd@[fd00::5]", "http://usr usr@nas.lan",
	"http://usr?usr:pwd pwd@nas.lan", "http://usr/usr:pwd@nas.lan", "http://usr/usr:pwd pwd@nas.lan",
	"http://usr\\usr:4711 pwd@nas.lan", "http://usr@example.com:4711 pwd@nas.lan",
	"http://usr@example.com:4711/pwd pwd@nas.lan", "http://usr.lan:4711 pwd@nas.lan/", "http://usr.lan:4711/pwd@nas.lan",
	"http://usr.local/pwd:pwd@nas.lan", "http://192.168.1.5:4711/pwd@nas.lan", "http://[fd00::5]:4711/pwd@nas.lan",
	"http://[usr:pwd] pwd@nas.lan", "http://usr:[4711]:88 pwd@nas.lan", "http://usr:pwd%40pwd@nas.lan",
	"http://usr:pwd@pwd@nas.lan", "http://usr:pwd '/pwd@nas.lan/",
	"usr.usr:4711 pwd@nas.lan", "usr.usr:4711|pwd@nas.lan", "usr.usr:pwd pwd@nas.lan", "usr:pwd|pwd.pwd|pwd@nas.lan",
	"usr:pwd pwd.pwd pwd@nas.lan", "rtsp://usr:pwd|pwd.pwd|pwd@192.168.1.9:554/live",
	"usr:pwd (/pwd4711@nas.lan", "usr:pwd /pwd@nas.lan",
}

// The same in the kinds of file a sign-in may stand in.
var secretFiles = []string{
	"<http://usr:4711 pwd@nas.lan>\n", "[NAS](http://usr:4711 pwd@nas.lan)\n", "url: http://usr:4711 pwd@nas.lan # NAS\n",
	"url: 'http://usr:4711''pwd@nas.lan'\n", `{"url":"http://usr:4711 pwd@nas.lan"}`, `{"url":"http://usr:4711\\pwd pwd@nas.lan"}`,
	`{"url":"http://usr:4711\"pwd@nas.lan","name":"NAS"}`, `{"url":"http://usr\\usr:4711 pwd@nas.lan"}`,
	"\"NAS\",\"http://usr:4711 pwd@nas.lan\",\"home\"\n", "\"NAS\",\"http://usr:4711\"\"pwd@nas.lan\",\"home\"\n",
	"NAS\thttp://usr:4711\tpwd@nas.lan\n",
	"server {\n server_name tv.example.com;\n location / {\n  proxy_pass http://usr.usr:4711 pwd@nas.lan;\n }\n}\n",
	"server {\n server_name tv.example.com;\n location / {\n  proxy_pass http://usr.usr:4711/pwd@nas.lan;\n }\n}\n",
	"tv.example.com {\n\treverse_proxy usr.usr:4711 pwd@nas.lan\n}\n",
	"http:\n  routers:\n    tv:\n      rule: \"Host(`tv.example.com`)\"\n      service: tv\n  services:\n    tv:\n      loadBalancer:\n" +
		"        servers:\n          - url: \"http://usr.usr:4711 pwd@nas.lan\"\n",
	"<VirtualHost *:80>\nServerName tv.example.com\nProxyPass / http://usr.usr:4711 pwd@nas.lan/\n</VirtualHost>\n",
	"# Pi-hole\n[dns]\n  hosts = [ \"192.0.2.5 usr.usr:4711 pwd@nas.lan\" ]\n",
	// A line (and in JSON a text) too long to be read in one piece.
	strings.Repeat("x ", fileScanChunk/2-12) + "http://usr:4711 pwd http://usr:4711 pwd@nas.lan\n",
	strings.Repeat("x ", fileScanChunk/2-12) + "usr.usr:4711 pwd pwd pwd pwd " + strings.Repeat("pwd ", fileScanChunk) + "@nas.lan\n",
	`{"name":"` + strings.Repeat("x ", fileScanChunk/2-20) + `","url":"http://usr:4711 pwd pwd pwd@nas.lan"}`,
	`{"name":"` + strings.Repeat("x ", fileScanChunk/2-20) + `","url":"http://usr:4711 pwd` + strings.Repeat("pwd", 50) + `\"pwd@nas.lan"}`,
}

// readFrom is all that is kept of text: what is checked, tried and listed. A proxy's pairs are only looked up by these
// addresses (splitBehind); what a check shows of them is in TestNothingBeforeAnAtSignIsStoredOrLogged.
func readFrom(text string) string {
	ex := ExtractAddresses(text)
	ex.Proxies = nil
	return fmt.Sprintf("%+v", ex)
}

func hasSecret(s string) bool {
	return strings.Contains(s, "usr") || strings.Contains(s, "pwd") || strings.Contains(s, "4711")
}

// secretTexts is each of secretAddresses alone, among other words, and in a JSON file, a bookmark and a .url.
func secretTexts() []string {
	var texts []string
	for _, address := range secretAddresses {
		texts = append(texts, address+"\n", "Home: "+address+" # the NAS\n", `{"url":"`+address+`","name":"NAS"}`)
		// A browser's favourite always starts with its scheme, and its quotes are written as codes.
		if strings.Contains(address, "://") {
			coded := strings.ReplaceAll(address, `"`, "&quot;")
			texts = append(texts, "<DT><A HREF=\""+coded+"\">NAS</A>\n", "[InternetShortcut]\nURL="+address+"\n")
		}
	}
	return texts
}

func TestNothingBeforeAnAtSignIsEverListed(t *testing.T) {
	for _, text := range secretTexts() {
		if s := readFrom(text); hasSecret(s) {
			t.Errorf("%q: %s", text, s)
		}
	}
	for _, address := range secretAddresses {
		// And it is said, unless what follows the "@" is read.
		if ex := ExtractAddresses(address + "\n"); strings.HasPrefix(address, "http") && len(ex.Addresses)+len(ex.Favourites) == 0 {
			t.Errorf("%q: dropped with nothing said", address)
		}
	}
	for _, text := range secretFiles {
		s := readFrom(text)
		short := text[max(0, len(text)-300):]
		if hasSecret(s) {
			t.Errorf("%q: %s", short, s)
		}
		if !strings.Contains(s, unnamedAddress) && !strings.Contains(s, "Host:nas.lan") {
			t.Errorf("%q: dropped with nothing said: %s", short, s)
		}
	}
}

// A password list saved as CSV (a browser's export: name,url,username,password,note) has no "@" to tell a password by:
// an address ends at the "," or ";" after it, so nothing of the next columns is sent to the site, shown or kept
// (Task 9.08, R10-2).
func TestAPasswordListGivesOnlyItsAddresses(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"name,url,username,password,note\nNAS,http://nas.lan/,usr,pwd4711,\n", "http|nas.lan|0|"},
		{"NAS,http://nas.lan,usr,pwd4711,\nTV,https://tv.lan:8443/ui,usr,\"pwd,4711\",\n", "http|nas.lan|0| https|tv.lan|8443|/ui"},
		{"NAS;http://nas.lan/;usr;pwd4711\nTV;http://tv.lan;usr;pwd4711;\n", "http|nas.lan|0| http|tv.lan|0|"},
		{"\"NAS\",\"http://nas.lan/\",\"usr\",\"pwd4711\",\"\"\n", "http|nas.lan|0|"},
		{"\"NAS\";\"http://nas.lan/\";\"usr\";\"pwd4711\"\n", "http|nas.lan|0|"},
		{"http://nas.lan/,usr@example.com,pwd4711\nusr@example.com,pwd4711,http://nas.lan/\n", "http|nas.lan|0|"},
		// Two addresses in one cell, and an address that holds a comma itself: read up to it. Its page is then
		// checked, and said, by the address HOPS opened.
		{"http://nas.lan,http://tv.lan;http://pi.lan\n", "http|nas.lan|0| http|tv.lan|0| http|pi.lan|0|"},
		{"http://nas.lan/map/52.1,4.9 http://nas.lan/list?ids=1,2\n", "http|nas.lan|0|/map/52.1 http|nas.lan|0|/list"},
	} {
		ex := ExtractAddresses(c.text)
		if got := fmt.Sprint(hostPorts(ex)); got != "["+c.want+"]" {
			t.Errorf("%q: got %s, want %s", c.text, got, c.want)
		}
		if s := readFrom(c.text); hasSecret(s) {
			t.Errorf("%q: %s", c.text, s)
		}
	}
	// A user name or a password that looks like a site's name: under a heading with a password in it, only the addresses
	// written with http:// are read, and anything else that looks like one is said as "an address".
	for _, heading := range []string{"name,url,username,password,note", "\ufeffTitle;URL;Username;Password",
		"\"url\",\"username\",\"password\",\"httpRealm\"", "folder,name,login_uri,login_username,login_password"} {
		text := heading + "\nNAS,http://nas.lan:5000/,usr.usr,pwd.pwd,\nTV;http://tv.lan/;usr;192.168.47.11/24\n\"PI\",\"[fd00::4711]\",\"\"\n"
		ex := ExtractAddresses(text)
		if s := readFrom(text); hasSecret(s) || strings.Contains(s, "47.11") {
			t.Errorf("%q: %s", text, s)
		}
		if got := fmt.Sprint(hostPorts(ex), len(ex.Favourites)); got != "[http|nas.lan|5000| http|tv.lan|0|] 1" || ex.Favourites[0].Name != unnamedAddress {
			t.Errorf("%q: got %s, %+v", text, got, ex.Favourites)
		}
	}
	// Any other list, and one that only speaks of a password, is read as before.
	if got := fmt.Sprint(hostPorts(ExtractAddresses("name,address\nNAS,nas.lan\n"))); got != "[|nas.lan|0|]" {
		t.Errorf("a list with no password: %s", got)
	}
	if got := fmt.Sprint(hostPorts(ExtractAddresses("The password is in the safe, by the door\nnas.lan\n"))); got != "[|nas.lan|0|]" {
		t.Errorf("a note about a password: %s", got)
	}
	// A bookmark's address stands alone: it is read whole.
	if got := fmt.Sprint(hostPorts(ExtractAddresses("<DT><A HREF=\"http://nas.lan/map/52.1,4.9\">Map</A>\n"))); got != "[http|nas.lan|0|/map/52.1,4.9]" {
		t.Errorf("bookmark: %s", got)
	}
}

// A path is tried on the file's sites whose main page gives nothing: never a password that starts with "/", with an "@"
// on its line or not (Task 9.08, R10-3). Only what a setting names as a path is one.
func TestAPasswordIsNeverTriedAsAPath(t *testing.T) {
	for _, text := range []string{
		"http://usr:pwd '/pwd@nas.lan/\n", "usr:pwd (/pwd4711@nas.lan\n", "usr:pwd /pwd@nas.lan\n",
		"http://nas.lan/ usr:pwd /pwd\n", "http://nas.lan usr /pwd4711\n", "http://nas.lan/ (usr, /pwd4711)\n",
		"NAS,http://nas.lan/,usr,pwd /pwd4711,\n", "\"NAS\",\"http://nas.lan/\",\"usr\",\"/pwd4711\"\n",
		"name,url,username,password\nNAS,http://nas.lan/,usr,\"/pwd,4711\"\n",
		"http://nas.lan/\nusr\n/pwd4711\n", "url: http://nas.lan/\nusername: usr\npassword: /pwd4711\n",
		`{"url":"http://nas.lan/","username":"usr","password":"/pwd4711"}`,
	} {
		if ex := ExtractAddresses(text); len(ex.Paths) != 0 {
			t.Errorf("%q: %q would be tried on the file's sites", text, ex.Paths)
		}
	}
	for _, c := range []struct{ text, want string }{
		{"location /a/ {\nlocation = /b {\nlocation ^~ /c/ {\nlocation ~* /d {\n", "[/a /b /c /d]"},
		{"handle_path /a* {\nhandle /b/* {\nroute /c {\n@tv path /d* /e/*\nredir /f /f/\nreverse_proxy /g/* 192.0.2.5:80\n", "[/a /b /c /d /e /f /g]"},
		{"ProxyPass /a http://192.0.2.5/a\nProxyPass \"/b/\" \"http://192.0.2.5/b/\"\n<Location /c>\n<Location \"/d/\">\n", "[/a /b /c /d]"},
		{"acl is_a path_beg /a /b\nstats uri /c\n", "[/a /b /c]"},
		{`{"path": "/a"}, {"path":"/b/"}, {"base_url":"/c"}`, "[/a /b /c]"},
	} {
		if got := fmt.Sprint(ExtractAddresses(c.text).Paths); got != c.want {
			t.Errorf("%q: path words %s, want %s", c.text, got, c.want)
		}
	}
}

// A bookmark HOPS doesn't check is listed by its title, which a browser makes the address itself when the page has none:
// a title with an "@" in it is never shown, nor is the start of an address that may be a user name (Task 9.08, R10-4).
func TestAFavouriteIsNeverListedByItsSignIn(t *testing.T) {
	bookmark := func(href, title string) string {
		return "<DT><A HREF=\"" + strings.ReplaceAll(href, `"`, "&quot;") + "\">" + title + "</A>\n"
	}
	for _, c := range []struct{ text, name, why, scheme string }{
		{bookmark("ftp://usr:pwd@nas.lan/", "ftp://usr:pwd@nas.lan/"), unnamedFavourite, scanfacts.FileFavouriteOther, "ftp:"},
		{bookmark("http://usr:pwd|pwd@nas.lan/", "http://usr:pwd|pwd@nas.lan/"), unnamedFavourite, scanfacts.FileFavouriteUnreadable, ""},
		{bookmark("http://usr:4711/pwd@nas.lan/", "usr:4711/pwd&#64;nas.lan"), unnamedFavourite, scanfacts.FileFavouriteUnreadable, ""},
		{bookmark("usr:pwd@nas.lan", "usr:pwd@nas.lan"), unnamedFavourite, scanfacts.FileFavouriteUnreadable, ""},
		{bookmark("usr:pwd@nas.lan", "NAS"), `"NAS"`, scanfacts.FileFavouriteUnreadable, ""},
		{bookmark("usr:pwd@nas.lan", ""), unnamedFavourite, scanfacts.FileFavouriteUnreadable, ""},
		{"[InternetShortcut]\nURL=usr:pwd@nas.lan\n", unnamedFavourite, scanfacts.FileFavouriteUnreadable, ""},
		// Its kind is said when it isn't one: an email address.
		{bookmark("mailto:me@example.com", "Mail me"), `"Mail me"`, scanfacts.FileFavouriteOther, "mailto:"},
	} {
		ex := ExtractAddresses(c.text)
		if s := readFrom(c.text); hasSecret(s) {
			t.Errorf("%q: %s", c.text, s)
		}
		if want := (Favourite{Name: c.name, Why: c.why, Scheme: c.scheme}); len(ex.Favourites) != 1 || ex.Favourites[0] != want {
			t.Errorf("%q: listed %+v, want %+v", c.text, ex.Favourites, want)
		}
	}
}

// The stored scan and the log of a check of such a file have none of it either.
func TestNothingBeforeAnAtSignIsStoredOrLogged(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{})
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	o, _ := newLimitsOrchestrator(t)
	_, _, d, _ := submitPlanAndWait(t, o, PlanFromExtracted(ExtractAddresses(strings.Join(secretAddresses, "\n")+"\n"+strings.Join(secretFiles, ""))))
	stored, err := json.Marshal(notesOf(t, o))
	if err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprintf("%+v %s", d.entries, stored); hasSecret(s) {
		t.Errorf("stored: %s", s)
	}
	if hasSecret(log.String()) {
		t.Errorf("logged: %s", log.String())
	}
	if e, ok := reasonIn(t, o, FileGroupNotChecked, "an address"); !ok || e.Reason != scanfacts.FileFavouriteUnreadable {
		t.Errorf("not listed: %+v", d.entries)
	}
}

// An address with an "@" further on its line may be the start of a sign-in, so it is listed, not read (Task 9.08, R10-1):
// an email address beside it costs it its check. One after the "@", one in a text of its own (JSON), and a user's page
// are read.
func TestAnAddressBesideAnEmailAddressIsStillRead(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"http://nas:8123 me@example.com\n", "an address"},
		{"me@example.com http://nas:8123\n", "http|nas|8123|"},
		{"http://nas:8123\nme@example.com\n", "http|nas|8123|"},
		{`{"url":"http://nas:8123","mail":"me@example.com"}`, "http|nas|8123|"},
		{"<url>http://nas:8123</url><mail>me@example.com</mail>\n", "an address"},
		{"http://nas.lan:8080/login?user=me@example.com\n", "an address"},
		{"http://nas/@me\nhttps://www.example.com/@me/live\n", "http|nas|0|/@me https|www.example.com|0|/@me/live"},
		{"http://192.0.2.5:80/@me\n", "an address"},
		{"http://nas.lan/ http://me:x@tv.lan/\n", "http|tv.lan|0| an address"},
	} {
		ex := ExtractAddresses(c.text)
		all := hostPorts(ex)
		for _, f := range ex.Favourites {
			all = append(all, f.Name)
		}
		if got := fmt.Sprint(all); got != "["+c.want+"]" {
			t.Errorf("%q: got %s, want %s", c.text, got, c.want)
		}
	}
}
