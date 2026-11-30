package discovery

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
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
