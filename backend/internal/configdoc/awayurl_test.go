package configdoc

import "testing"

func TestValidTileURL(t *testing.T) {
	cases := map[string]bool{
		"https://a.b": true, "HTTP://a.b": true, "ssh://h": true, "mailto:x@y.z": true,
		"/relative": true, "//cdn.example": true, "host.lan:8080": true,
		"javascript:x": false, "data:x": false, "file:///x": false, "chrome://settings": false, "": false,
	}
	for u, want := range cases {
		if got := ValidTileURL(u); got != want {
			t.Errorf("ValidTileURL(%q) = %v, want %v", u, got, want)
		}
	}
}
