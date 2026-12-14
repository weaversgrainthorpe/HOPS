package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b12s: no test ever contacts anything outside this computer. Every test router's import fetch (the copy of
// an older file's pictures at other websites) is noOutsideFetch: it refuses, and fails the test that asked. A test that
// wants pictures copied in gives the router localSiteFetch over its own httptest server on 127.0.0.1.

// errorReporter is what noOutsideFetch reports to: the test (or, in the proof below, a recorder).
type errorReporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// noOutsideFetch is the test routers' import fetch: it fetches nothing, fails the test, and answers "couldn't reach".
func noOutsideFetch(t errorReporter) store.Fetch {
	return func(_ context.Context, address string, _ io.Writer) error {
		t.Helper()
		t.Errorf("an import tried to fetch %s: no test may contact anything outside this computer; give the router "+
			"localSiteFetch over the test's own server", configdoc.MaskURLSecrets(address))
		return &store.FetchFailed{Reason: "unreached", Detail: "no network in tests"}
	}
}

// localSiteFetch fetches only from the test's own server srv on 127.0.0.1, recording each address asked for in asked
// (when not nil); any other address fails the test and is never contacted.
func localSiteFetch(t *testing.T, srv *httptest.Server, asked *[]string) store.Fetch {
	t.Helper()
	if !strings.HasPrefix(srv.URL, "http://127.0.0.1:") {
		t.Fatalf("the test's server is at %s, not on 127.0.0.1", srv.URL)
	}
	return func(ctx context.Context, address string, w io.Writer) error {
		if asked != nil {
			*asked = append(*asked, address)
		}
		if !strings.HasPrefix(address, srv.URL+"/") {
			t.Errorf("an import tried to fetch %s, not from the test's own server", configdoc.MaskURLSecrets(address))
			return &store.FetchFailed{Reason: "unreached", Detail: "not the test's server"}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return &store.FetchFailed{Reason: "site-error", Detail: res.Status}
		}
		_, err = io.Copy(w, res.Body)
		return err
	}
}

// recordedErrors is an errorReporter that keeps what it was told.
type recordedErrors struct{ said []string }

func (r *recordedErrors) Helper() {}
func (r *recordedErrors) Errorf(format string, _ ...any) {
	r.said = append(r.said, format)
}

// The default refuses: it contacts nothing, reports to the test, and answers "couldn't reach"; and every test router
// (tablesInstall's, setupTestRouter's, a restarted one's) starts with it.
func TestTestRoutersNeverFetchOutside(t *testing.T) {
	rec := &recordedErrors{}
	var sink strings.Builder
	err := noOutsideFetch(rec)(context.Background(), "http://127.0.0.1:9/a.png?token=SECRET", &sink)
	var ff *store.FetchFailed
	if !errors.As(err, &ff) || ff.Reason != "unreached" {
		t.Fatalf("the default answered %v, want \"couldn't reach\"", err)
	}
	if len(rec.said) != 1 || !strings.Contains(rec.said[0], "no test may contact anything outside this computer") {
		t.Fatalf("the default didn't fail the test: %v", rec.said)
	}
	if sink.Len() != 0 {
		t.Fatalf("the default wrote %d bytes", sink.Len())
	}

	want := reflect.ValueOf(noOutsideFetch(rec)).Pointer()
	tablesR, _, _ := tablesInstall(t, "v2_basic.v31.json")
	plainR, _, db := setupTestRouterInDir(t, t.TempDir())
	restartedR, _ := restartRouterInDir(t, db, t.TempDir())
	for what, r := range map[string]*Router{"tablesInstall": tablesR, "setupTestRouter": plainR, "restartRouterInDir": restartedR} {
		if r.importFetch == nil || reflect.ValueOf(r.importFetch).Pointer() != want {
			t.Errorf("%s's router doesn't start with the refusing fetch", what)
		}
	}
}
