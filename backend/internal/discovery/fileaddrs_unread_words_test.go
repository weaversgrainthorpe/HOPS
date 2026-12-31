package discovery

import (
	"strings"
	"testing"
)

// Why an address wasn't read, in the words of its own reason (Task 9.09, R08-6): one left out because a user name or
// password may stand on its line is written right, so it is never said to be written wrong.
func TestUnreadWordsSayTheRealReason(t *testing.T) {
	const signIn = "HOPS didn't read an address here, because a user name or password may stand on the same line. If it's one of " +
		"your sites, put its address on a line of its own and check the file again, or add its tile yourself while editing a dashboard."
	const wrong = "HOPS couldn't read this address. If it's one of your sites, check it's written right in your file, or add its " +
		"tile yourself while editing a dashboard."
	for _, c := range []struct{ text, name, words string }{
		{"http://nas:8123 me@example.com\n", "an address", signIn},
		{"NAS http://192.0.2.5 admin tv.example.com\n", "an address", signIn},
		{"password: tv.example.com\n", "an address", signIn},
		{"name,url,username,password\nTV,tv.example.com,a,b\n", "an address", signIn},
		{"http://nas.lan:99999/\n", "nas.lan:99999", wrong},
		{"10.0.0.0/8\n", "10.0.0.0/8", "The /8 at its end makes this a range"},
		// A bookmark has no line to move: it keeps the favourites' words, its title left out when it has an "@".
		{"<DT><A HREF=\"http://me:x/y@nas.lan/\">me@nas.lan</A>\n", "a favourite", "HOPS couldn't read this favourite's address."},
		{"<DT><A HREF=\"http://me:x/y@nas.lan/\">NAS</A>\n", `"NAS"`, "HOPS couldn't read this favourite's address."},
	} {
		ex := ExtractAddresses(c.text)
		if len(ex.Favourites) != 1 || ex.Favourites[0].Name != c.name || !strings.HasPrefix(UnreadWords(ex.Favourites[0].Name), c.words) {
			t.Errorf("%q: listed %+v; want %s: %s", c.text, ex.Favourites, c.name, c.words)
		}
	}
	if got := UnreadWords("an address"); got != signIn {
		t.Errorf("got %q", got)
	}
}
