package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// From address sends no credentials (a user:pass@ address, a cookie) and asks
// for a picture.
func TestFetchImage_SendsNoCredentialsAsksForAPicture(t *testing.T) {
	var gotAuth, gotCookie, gotAccept string
	png := []byte("\x89PNG\r\n\x1a\nrest")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotCookie, gotAccept = r.Header.Get("Authorization"), r.Header.Get("Cookie"), r.Header.Get("Accept")
		_, _ = w.Write(png)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/logo.png")
	u.User = url.UserPassword("admin", "secret")
	pu, err := ParseLookupURL(u.String())
	if err != nil {
		t.Fatal(err)
	}
	img, err := FetchImage(context.Background(), pu, 1<<20, nil)
	if err != nil || img.ContentType != "image/png" {
		t.Fatalf("fetch: %v %v", img, err)
	}
	if gotAuth != "" || gotCookie != "" {
		t.Errorf("sent Authorization %q Cookie %q, want none", gotAuth, gotCookie)
	}
	if gotAccept != acceptPicture {
		t.Errorf("Accept %q, want %q", gotAccept, acceptPicture)
	}
}

// Task 9.11, A11-07: an SVG is told by the one rule an upload uses too (IsSVG): one that starts with a comment, a DOCTYPE
// or a byte-order mark is a picture; other XML isn't, whatever the site calls it.
func TestFetchImage_AnSVGIsToldAsAnUploadIs(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg"></svg>`
	for body, want := range map[string]bool{
		svg:                             true,
		"<!-- Made by hand -->\n" + svg: true,
		"<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.1//EN\" \"x\">\n" + svg: true,
		"\ufeff" + svg: true,
		"\ufeff<?xml version=\"1.0\"?>\n<!-- a --><!-- b -->\n" + svg: true,
		"<?xml version=\"1.0\"?><rss><item>&lt;svg</item></rss>":      false,
		"<?xml version=\"1.0\"?><list><svg></svg></list>":             false,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(body))
		}))
		u, err := ParseLookupURL(srv.URL + "/logo.svg")
		if err != nil {
			t.Fatal(err)
		}
		img, err := FetchImage(context.Background(), u, 1<<20, nil)
		srv.Close()
		if got := err == nil && img.ContentType == "image/svg+xml"; got != want {
			t.Errorf("%q: %v, %v", body, got, err)
		}
	}
}
