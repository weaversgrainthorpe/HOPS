package configdoc

import "testing"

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
		// Nothing secret: returned exactly as written.
		{"ssh://admin@192.0.2.9", "ssh://admin@192.0.2.9", false},
		{"https://example.com/a?keyboard=1&monkey=2&page=3#section", "https://example.com/a?keyboard=1&monkey=2&page=3#section", false},
		// The names the review found (I1): THE rule, logbuf.IsSensitiveParam.
		{"https://plex.example.com/web?X-Plex-Token=SECRET&page=1", "https://plex.example.com/web?page=1", true},
		{"https://example.com/a?api_token=1&auth_token=2&private_token=3&apitoken=4&passwd=5&jwt=6&access_key=7&credential=8&refresh_token=9&license_key=10&accessKey=11&view=list", "https://example.com/a?view=list", true},
		{"mailto:someone@example.com?subject=Hi", "mailto:someone@example.com?subject=Hi", false},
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
