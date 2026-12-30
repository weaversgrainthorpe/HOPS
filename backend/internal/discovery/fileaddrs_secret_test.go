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
}

func hasSecret(s string) bool {
	return strings.Contains(s, "usr") || strings.Contains(s, "pwd") || strings.Contains(s, "4711")
}

func TestNothingBeforeAnAtSignIsEverListed(t *testing.T) {
	for _, address := range secretAddresses {
		texts := []string{address + "\n", "Home: " + address + " # the NAS\n", `{"url":"` + address + `","name":"NAS"}`}
		// A browser's favourite always starts with its scheme, and its quotes are written as codes.
		if strings.Contains(address, "://") {
			coded := strings.ReplaceAll(address, `"`, "&quot;")
			texts = append(texts, "<DT><A HREF=\""+coded+"\">NAS</A>\n", "[InternetShortcut]\nURL="+address+"\n")
		}
		for _, text := range texts {
			if s := fmt.Sprintf("%+v", ExtractAddresses(text)); hasSecret(s) {
				t.Errorf("%q: %s", text, s)
			}
		}
		// And it is said, unless what follows the "@" is read.
		if ex := ExtractAddresses(address + "\n"); strings.HasPrefix(address, "http") && len(ex.Addresses)+len(ex.Favourites) == 0 {
			t.Errorf("%q: dropped with nothing said", address)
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
	_, _, d, _ := submitPlanAndWait(t, o, PlanFromExtracted(ExtractAddresses(strings.Join(secretAddresses, "\n"))))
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

// An ordinary address with an "@" near it is still read: an email address beside it or in its path, a page of a user.
func TestAnAddressBesideAnEmailAddressIsStillRead(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"http://nas:8123 me@example.com\n", "http|nas|8123|"},
		{`{"url":"http://nas:8123","mail":"me@example.com"}`, "http|nas|8123|"},
		{"<url>http://nas:8123</url><mail>me@example.com</mail>\n", "http|nas|8123|"},
		{"http://nas.lan:8080/login?user=me@example.com\n", "http|nas.lan|8080|/login"},
		{"http://nas/@me http://192.0.2.5:80/@me\n", "http|nas|0|/@me http|192.0.2.5|80|/@me"},
		{"http://nas.lan/ http://me:x@tv.lan/\n", "http|nas.lan|0| http|tv.lan|0|"},
	} {
		if got := fmt.Sprint(hostPorts(ExtractAddresses(c.text))); got != "["+c.want+"]" {
			t.Errorf("%q: got %s, want %s", c.text, got, c.want)
		}
	}
}
