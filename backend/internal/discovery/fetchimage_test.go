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
