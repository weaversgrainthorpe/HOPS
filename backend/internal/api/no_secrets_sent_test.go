package api

import (
	"context"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// askedServer answers every request with a page (or, for a .png, a picture) and keeps each address it was asked for,
// with " + Authorization" when that header came.
func askedServer(t *testing.T) (address string, asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	picture := solidPNG(t, color.White)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := r.RequestURI
		if _, ok := r.Header["Authorization"]; ok {
			line += " + Authorization"
		}
		mu.Lock()
		got = append(got, line)
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, ".png") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
			return
		}
		_, _ = w.Write([]byte("<title>My NAS</title>"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

// Task 8.51: the tile dialog's fill-in and Add to HOPS (which also sends the page's icon) ask for an address without
// the password or key typed into it.
func TestLookup_AsksWithoutThePasswordAndKey(t *testing.T) {
	address, asked := askedServer(t)
	withLogin := strings.Replace(address, "http://", "http://sam:secret@", 1)
	router, _ := setupTestRouter(t)
	code, resp := newClient(t, router).do("POST", "/api/lookup", map[string]any{
		"url": withLogin + "/page?apikey=abc123&page=2", "iconUrl": withLogin + "/logo.png?v=3&token=abc123"})
	if code != http.StatusOK || resp["name"] != "My NAS" || resp["iconSource"] != "page" {
		t.Fatalf("lookup: %d %v", code, resp)
	}
	if got, want := asked(), []string{"/page?page=2", "/favicon.ico", "/logo.png?v=3"}; !slices.Equal(got, want) {
		t.Errorf("the site was asked %q, want %q", got, want)
	}
}

// A picture's own address is asked for as given, a key it needs included (a signed link): From address for an icon and
// for a background, the one-time copy of an older file's picture, and Add's fetch of a page's icon.
func TestAPicturesAddressKeepsItsKey(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	const picture = "/logo.png?token=abc&size=64"
	for name, fetch := range map[string]func(address string){
		"From address, an icon": func(address string) {
			if code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"url": address}); code != http.StatusOK {
				t.Errorf("an icon: %d %v", code, resp)
			}
		},
		"From address, a background": func(address string) {
			if code, resp := c.do("POST", "/api/backgrounds/from-address", map[string]any{"url": address}); code != http.StatusOK {
				t.Errorf("a background: %d %v", code, resp)
			}
		},
		"an older file's picture": func(address string) {
			if err := FetchOutsidePicture(context.Background(), address, io.Discard); err != nil {
				t.Errorf("an older file's picture: %v", err)
			}
		},
		"Add's page icon": func(address string) {
			got := r.fetchPageIcons(context.Background(), []store.ShownResult{{PageIconURL: address}}, []int{0})
			if len(got[address].data) == 0 {
				t.Errorf("Add's page icon: %+v", got)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			address, asked := askedServer(t)
			fetch(address + picture)
			if got, want := asked(), []string{picture}; !slices.Equal(got, want) {
				t.Errorf("the site was asked %q, want %q", got, want)
			}
		})
	}
}
