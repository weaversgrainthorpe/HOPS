package discovery

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// The one-time copy's fetch: the bytes as they arrive, asked for as a picture; an error status is handed back
// with nothing written; a writer that refuses (too big) stops it with its own error.
func TestStreamPicture(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nrest")
	var accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept = r.Header.Get("Accept")
		if r.URL.Path == "/gone.png" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(png)
	}))
	defer srv.Close()
	var b bytes.Buffer
	status, err := StreamPicture(context.Background(), srv.URL+"/logo.png", &b, nil)
	if err != nil || status != 200 || !bytes.Equal(b.Bytes(), png) || accept != acceptPicture {
		t.Fatalf("%d %v %q %q", status, err, b.Bytes(), accept)
	}
	b.Reset()
	if status, err := StreamPicture(context.Background(), srv.URL+"/gone.png", &b, nil); err != nil || status != 404 || b.Len() != 0 {
		t.Fatalf("%d %v %d", status, err, b.Len())
	}
	tooBig := errors.New("too big")
	if _, err := StreamPicture(context.Background(), srv.URL+"/logo.png", refuse{tooBig}, nil); !errors.Is(err, tooBig) {
		t.Fatalf("got %v", err)
	}
	if _, err := StreamPicture(context.Background(), "ftp://files.example.com/x.png", &b, nil); !errors.Is(err, ErrLookupAddress) {
		t.Fatalf("got %v", err)
	}
}

type refuse struct{ err error }

func (r refuse) Write([]byte) (int, error) { return 0, r.err }

// A host NAME that resolves to an address HOPS never connects to (netguard: link-local, cloud metadata) is refused
// at the dial, and the error keeps that kind (netguard.ErrBlocked), so the one-time copy can list it as refused, not
// as "couldn't reach" (phase 3.9 b12u). The stub resolver answers; nothing is dialled.
func TestStreamPictureKeepsARefusedHostNamesKind(t *testing.T) {
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
	}
	var b bytes.Buffer
	_, err := StreamPicture(context.Background(), "http://pictures.example.invalid/x.png", &b, lookup)
	if !errors.Is(err, netguard.ErrBlocked) {
		t.Fatalf("want a netguard refusal, got %v", err)
	}
	if want := lookupErrorText(err); err.Error() != want {
		t.Errorf("the error's words changed: %q, want %q", err.Error(), want)
	}
	if b.Len() != 0 {
		t.Errorf("%d bytes written", b.Len())
	}
}
