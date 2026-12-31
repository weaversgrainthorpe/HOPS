package discovery

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Why an address wasn't read, in the words of its own reason (Task 9.09, R08-6): one left out because a user name or
// password may stand beside it is written right, so it is never said to be written wrong; and all of those left out are
// counted (R09-4).
func TestUnreadWordsSayTheRealReason(t *testing.T) {
	const one = "HOPS left out 1 address here, because a user name or password may stand beside it. If one of your sites is " +
		"missing from the results, add its tile yourself while editing a dashboard."
	const three = "HOPS left out 3 addresses here, because a user name or password may stand beside them. If one of your sites is " +
		"missing from the results, add its tile yourself while editing a dashboard."
	const wrong = "HOPS couldn't read this address. If it's one of your sites, check it's written right in your file, or add its " +
		"tile yourself while editing a dashboard."
	for _, c := range []struct{ text, name, words string }{
		{"http://nas:8123 me@example.com\n", "an address", one},
		{"NAS http://192.0.2.5 admin tv.example.com\n", "an address", one},
		{"password: tv.example.com\n", "an address", one},
		{"name,url,username,password\nTV,tv.example.com,a,b\n", "an address", one},
		{"password: tv.example.com, nas.example.com:81 and [fd00::5]\n", "an address", three},
		{"password: tv.example.com\nnas.example.com,http://192.0.2.7,a@tv.lan\n", "an address", three},
		{"# Site,User,Password\ntv.example.com,a,b\nnas.example.com,a,b\n192.0.2.7,a,b\n", "an address", three},
		{"http://nas.lan:99999/\n", "nas.lan:99999", wrong},
		{"10.0.0.0/8\n", "10.0.0.0/8", "The /8 at its end makes this a range"},
		// A bookmark has no line to move: it keeps the favourites' words, its title left out when it has an "@".
		{"<DT><A HREF=\"http://me:x/y@nas.lan/\">me@nas.lan</A>\n", "a favourite", "HOPS couldn't read this favourite's address."},
		{"<DT><A HREF=\"http://me:x/y@nas.lan/\">NAS</A>\n", `"NAS"`, "HOPS couldn't read this favourite's address."},
	} {
		ex := ExtractAddresses(c.text)
		if len(ex.Favourites) != 1 {
			t.Errorf("%q: listed %+v", c.text, ex.Favourites)
			continue
		}
		f := ex.Favourites[0]
		words := UnreadWords(f.Name)
		if f.Name == UnnamedAddress {
			words = LeftOutWords(1 + f.More)
		}
		if f.Name != c.name || !strings.HasPrefix(words, c.words) {
			t.Errorf("%q: listed %+v: %s; want %s: %s", c.text, f, words, c.name, c.words)
		}
	}
}

// Every address left out is one of the file's addresses: counted when the file is read, and one address not checked when
// it is checked (Task 9.09, R09-4). An address that is read is never one of them, and a file's limit holds for them too.
func TestEveryAddressLeftOutIsCounted(t *testing.T) {
	const text = "password: tv.example.com, nas.example.com and http://192.0.2.5/\n# Site,User,Password\nwiki.example.com,a,b\n"
	ex := ExtractAddresses(text)
	if FileAddressCount(ex) != 4 || len(ex.Addresses) != 1 || len(ex.Favourites) != 1 {
		t.Fatalf("%d addresses: %+v, %+v", FileAddressCount(ex), ex.Addresses, ex.Favourites)
	}
	plan := PlanFromExtracted(ex)
	plan.Upload.Found = FileAddressCount(ex)
	f := newLeakFinder(t)
	_, _, d, _ := submitPlanAndWait(t, f.o, plan)
	n := 0
	for _, e := range d.entries {
		if e.Address == UnnamedAddress && e.Reason == scanfacts.FileFavouriteUnreadable && e.Group == FileGroupNotChecked {
			n++
		}
	}
	if n != 3 || len(d.entries) != 4 || hasWarning(d.warnings, scanfacts.WarnFileCountLost) {
		t.Errorf("%d left out: %+v, warnings %+v", n, d.entries, d.warnings)
	}

	ex = ExtractAddresses("password: " + strings.Repeat("tv.example.com ", maxFileAddresses+7) + "\n")
	if len(ex.Favourites) != 1 || 1+ex.Favourites[0].More != maxFileAddresses || ex.NotRead != 7 || FileAddressCount(ex) != maxFileAddresses+7 {
		t.Errorf("past the limit: %+v, not read %d, count %d", ex.Favourites, ex.NotRead, FileAddressCount(ex))
	}
}
