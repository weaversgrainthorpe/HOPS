package configdoc

import (
	"fmt"
	"strings"
	"testing"
)

// Task 166: an imported address loses a user:password@ and the query parameters that carry a key,
// token or password; everything else is kept exactly as written.
func TestStripURLSecrets(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		removed  bool
	}{
		{"https://admin:hunter2@sonarr.example.com/?apikey=SECRETKEY1&x=1", "https://sonarr.example.com/?x=1", true},
		{"http://u:p4SECRET@192.0.2.5:7878/?token=DASHYTOK", "http://192.0.2.5:7878/", true},
		{"smb://user:pw3SECRET@nas.example.com/share", "smb://nas.example.com/share", true},
		{"https://example.com/a?API_KEY=k1&b=2&Api-Key=k2&access_token=t&auth=a&password=p&pass=p&secret=s&sig=x&signature=y&key=z", "https://example.com/a?b=2", true},
		{"https://example.com/a?%61pikey=k&keep=1", "https://example.com/a?keep=1", true},
		{"https://example.com/#access_token=tok&state=1", "https://example.com/#state=1", true},
		{"https://example.com/app#/page?token=tok", "https://example.com/app#/page", true},
		{"https://example.com/logo.png?token=tok", "https://example.com/logo.png", true},
		// A17-2: an address without "http://", as a tile's may be, loses its login too.
		{"//admin:hunter2SECRET@nas.example.com/a@b", "//nas.example.com/a@b", true},
		{"my.admin:hunter2SECRET@nas.example.com:8443/files?x=1", "nas.example.com:8443/files?x=1", true},
		{" my.admin:p@ssSECRET@nas.example.com", " nas.example.com", true},
		{"my.admin:hunter2SECRET@nas.example.com/go/https://other.example.com", "nas.example.com/go/https://other.example.com", true},
		{"//nas.example.com:8443/a:b@c", "//nas.example.com:8443/a:b@c", false},
		{"admin@nas.example.com:22", "admin@nas.example.com:22", false},
		{"/users/a:b@c", "/users/a:b@c", false},
		{"Mailto:my.name:x@example.com", "Mailto:my.name:x@example.com", false},
		// Nothing secret: returned exactly as written.
		{"ssh://admin@192.0.2.9", "ssh://admin@192.0.2.9", false},
		{"https://example.com/a?keyboard=1&monkey=2&page=3#section", "https://example.com/a?keyboard=1&monkey=2&page=3#section", false},
		// The names the review found (I1): THE rule, logbuf.IsSensitiveParam.
		{"https://plex.example.com/web?X-Plex-Token=SECRET&page=1", "https://plex.example.com/web?page=1", true},
		{"https://example.com/a?api_token=1&auth_token=2&private_token=3&apitoken=4&passwd=5&jwt=6&access_key=7&credential=8&refresh_token=9&license_key=10&accessKey=11&view=list", "https://example.com/a?view=list", true},
		{"mailto:someone@example.com?subject=Hi", "mailto:someone@example.com?subject=Hi", false},
		// So have a phone and a chat address: the name before the @ is who is called.
		{"sip:bob@example.com", "sip:bob@example.com", false},
		{"SIPS:bob@example.com", "SIPS:bob@example.com", false},
		{"sip:bob@example.com:5060", "sip:bob@example.com:5060", false},
		// Unless a password stands there with it (R19-2).
		{"sip:bob:hunter2SECRET@example.com", "sip:example.com", true},
		{"SIPS:bob:hunter2SECRET@example.com:5061", "SIPS:example.com:5061", true},
		{"xmpp:me@chat.example.com", "xmpp:me@chat.example.com", false},
		{"https://example.com/p%20q?x=%2F", "https://example.com/p%20q?x=%2F", false},
		{"", "", false},
		{"/icons/a.png", "/icons/a.png", false},
	} {
		got, removed := StripURLSecrets(tc.in)
		if got != tc.want || removed != tc.removed {
			t.Errorf("StripURLSecrets(%q) = %q, %v; want %q, %v", tc.in, got, removed, tc.want, tc.removed)
		}
	}
}

// Task 166 re-review (R2): what was removed is named (the login part, each parameter's name), never a
// value, so one taken out by mistake can be put back by hand.
func TestStripURLSecretsNamed(t *testing.T) {
	for in, want := range map[string][]string{
		"https://admin:SECRET@plex.example.com/web?X-Plex-Token=SECRET&sortKey=SECRET2&page=1#/p?jwt=SECRET": {LoginPart, "X-Plex-Token", "sortKey", "jwt"},
		"https://example.com/?%61pikey=SECRET&apikey=SECRET":                                                 {"apikey"},
		"https://example.com/?page=1":                                                                        nil,
		// S2: a key glued onto its name (no "=") is never quoted through the name.
		"https://example.com/?apikeyAB12CD34EF56&page=1":              {UnnamedKey},
		"https://example.com/?token_9f8e7d6c5b4a&X-Plex-Token=SECRET": {UnnamedKey, "X-Plex-Token"},
	} {
		got, names := StripURLSecretsNamed(in)
		if fmt.Sprint(names) != fmt.Sprint(want) {
			t.Errorf("StripURLSecretsNamed(%q) names %v, want %v", in, names, want)
		}
		if strings.Contains(got+fmt.Sprint(names), "SECRET") || strings.Contains(fmt.Sprint(names), "AB12") || strings.Contains(fmt.Sprint(names), "9f8e") {
			t.Errorf("a value is left: %q %v", got, names)
		}
	}
}
