package discovery

import (
	"fmt"
	"strings"
	"testing"
)

// Some programs write JSON with "\/" for "/" (PHP does): the address in it is read as the address it is
// (Task 9.09, R08-4), in a whole file, a piece of one and a broken one alike.
func TestAnAddressWithEscapedSlashesIsRead(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"url":"http:\/\/nas.lan:5000\/"}`, "http|nas.lan|5000|"},
		{`{"name":"TV","url":"https:\/\/tv.lan:8443\/ui\/web","icon":"\/img\/tv.png"}`, "https|tv.lan|8443|/ui/web"},
		{`[{"u":"HTTP:\/\/192.0.2.5\/a"},{"u":"http:\/\/pi\/admin\/?key=1"},{"u":"http://plain.lan/b"}]`, "http|192.0.2.5|0|/a http|pi|0|/admin/ http|plain.lan|0|/b"},
		{`"url": "http:\/\/nas.lan:5000\/",` + "\n", "http|nas.lan|5000|"},
		{`{"url":"http:\/\/nas.lan:5000\/","name":`, "http|nas.lan|5000|"},
		{`{"url":"http:\/\/nas.lan:99999\/x"}`, "nas.lan:99999"},
	} {
		ex := ExtractAddresses(c.text)
		all := hostPorts(ex)
		for _, f := range ex.Favourites {
			all = append(all, f.Name)
		}
		if got := fmt.Sprint(all); got != "["+c.want+"]" || len(ex.Paths) != 0 {
			t.Errorf("%s: got %s, paths %q; want %s", c.text, got, ex.Paths, c.want)
		}
	}
	// And the path a setting names.
	if ex := ExtractAddresses(`{"host":"nas.lan","base_url":"\/grafana"}`); fmt.Sprint(hostPorts(ex), ex.Paths) != "[|nas.lan|0|] [/grafana]" {
		t.Errorf("a path: got %s, paths %q", hostPorts(ex), ex.Paths)
	}
}

// And its user name and password by the one rule: written so, nothing before an "@" is listed, checked or kept either.
func TestNothingBeforeAnAtSignIsListedWithEscapedSlashes(t *testing.T) {
	escaped := func(s string) string { return strings.ReplaceAll(s, "/", `\/`) }
	for _, address := range secretAddresses {
		address = escaped(address)
		for _, text := range []string{address + "\n", `{"url":"` + address + `","name":"NAS"}`,
			`{"url":"` + strings.ReplaceAll(address, `"`, `\"`) + `","name":"NAS"}`} {
			if s := readFrom(text); hasSecret(s) {
				t.Errorf("%s: %s", text, s)
			}
		}
		if ex := ExtractAddresses(address + "\n"); strings.HasPrefix(address, "http") && len(ex.Addresses)+len(ex.Favourites) == 0 {
			t.Errorf("%s: dropped with nothing said", address)
		}
	}
	for _, text := range secretFiles {
		if s := readFrom(escaped(text)); hasSecret(s) {
			text = escaped(text)
			t.Errorf("%q: %s", text[max(0, len(text)-300):], s)
		}
	}
	// The other values of such a file are never an address's path, nor tried as one.
	text := `{"url":"http:\/\/nas.lan\/","username":"usr","password":"\/pwd4711"}`
	if ex := ExtractAddresses(text); hasSecret(readFrom(text)) || len(ex.Paths) != 0 || fmt.Sprint(hostPorts(ex)) != "[http|nas.lan|0|]" {
		t.Errorf("%s: %s", text, readFrom(text))
	}
}
