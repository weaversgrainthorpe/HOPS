package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b2: GET /api/config/export answers from the tables (store.ExportFile): one dashboard or all of them,
// JSON only, the pictures it couldn't carry in MissingAssetsHeader, and plain refusals for nothing to export and a
// dashboard that isn't there.

// exportGet is GET path on h, signed in, as the answer's status, body and headers.
func exportGet(t *testing.T, h http.Handler, path string) (int, []byte, http.Header) {
	t.Helper()
	session, _ := loginTestUserWithCSRF(t, h)
	req := authedRequest(http.MethodGet, path, nil, session, "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes(), w.Header()
}

func indexIDs(t *testing.T, r *Router) []string {
	t.Helper()
	index, err := store.Index(context.Background(), r.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range index {
		ids = append(ids, e.ID)
	}
	return ids
}

func exportedFile(t *testing.T, body []byte) store.Export {
	t.Helper()
	var f store.Export
	if err := json.Unmarshal(body, &f); err != nil {
		t.Fatalf("the export is not the JSON file: %v\n%s", err, body)
	}
	if f.Format != store.ExportFormat || f.Version != store.ExportVersion || !strings.HasSuffix(f.ExportedAt, "Z") {
		t.Fatalf("file markers: format %q version %d exportedAt %q", f.Format, f.Version, f.ExportedAt)
	}
	return f
}

func TestExportTablesOneDashboard(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	ids := indexIDs(t, r)
	if len(ids) == 0 {
		t.Fatal("the fixture has no dashboards")
	}
	tree, err := store.Assemble(context.Background(), r.storeDB, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	code, body, hdr := exportGet(t, h, "/api/config/export?dashboardId="+url.QueryEscape(ids[0]))
	if code != http.StatusOK {
		t.Fatalf("export one: %d %s", code, body)
	}
	if ct := hdr.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
	if cd := hdr.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="hops-`) || !strings.HasSuffix(cd, `.json"`) {
		t.Errorf("Content-Disposition %q", cd)
	}
	f := exportedFile(t, body)
	if len(f.Dashboards) != 1 || f.Dashboards[0].ID != ids[0] || f.Dashboards[0].Name != tree.Dashboard.Name {
		t.Fatalf("dashboards in the file: %+v", f.Dashboards)
	}
	if hdr.Get(MissingAssetsHeader) != "" {
		t.Errorf("missing pictures said with none missing: %q", hdr.Get(MissingAssetsHeader))
	}
}

func TestExportTablesAll(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_messy.v31.json")
	ids := indexIDs(t, r)
	if len(ids) < 2 {
		t.Fatalf("the fixture has %d dashboards; the test needs at least 2", len(ids))
	}
	code, body, hdr := exportGet(t, h, "/api/config/export?scope=dashboards")
	if code != http.StatusOK {
		t.Fatalf("export all: %d %s", code, body)
	}
	if cd := hdr.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="hops-all-dashboards-`) || !strings.HasSuffix(cd, `.json"`) {
		t.Errorf("Content-Disposition %q", cd)
	}
	f := exportedFile(t, body)
	var got []string
	for _, d := range f.Dashboards {
		got = append(got, d.ID)
	}
	if !slices.Equal(got, ids) {
		t.Fatalf("dashboards in the file %v, want %v (in their order)", got, ids)
	}
}

// Success with nothing in it is suspect: an export of no dashboards is refused, saying so and what to do.
func TestExportTablesZeroDashboardsRefused(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	index, err := store.Index(context.Background(), r.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	var all []store.IDRevision
	for _, e := range index {
		all = append(all, store.IDRevision{ID: e.ID, Revision: e.Revision})
	}
	if err := store.DeleteDashboards(context.Background(), r.storeDB, all); err != nil {
		t.Fatal(err)
	}
	code, body, hdr := exportGet(t, h, "/api/config/export?scope=dashboards")
	var eb map[string]any
	_ = json.Unmarshal(body, &eb)
	if code != http.StatusConflict || eb["error"] != exportNoDashboardsText {
		t.Fatalf("export of no dashboards: %d %s", code, body)
	}
	if hdr.Get("Content-Disposition") != "" {
		t.Errorf("a refusal sent as a download: %q", hdr.Get("Content-Disposition"))
	}
}

func TestExportTablesUnknownDashboard404(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	code, body, _ := exportGet(t, h, "/api/config/export?dashboardId=nope")
	var eb map[string]any
	_ = json.Unmarshal(body, &eb)
	want := "Couldn't export the dashboard: it isn't there; it may have been deleted. Reload the page and choose it again."
	if code != http.StatusNotFound || eb["error"] != want {
		t.Fatalf("unknown dashboard: %d %s", code, body)
	}
}

// A picture of yours whose file is gone: the file still comes, and the header names it (by its name, never a
// path), its list and why.
func TestExportTablesMissingPictureHeader(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	added, err := r.pictureStore().AddIcon(ctx, r.storeDB, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: pngBytes(t), Name: "Plex"})
	if err != nil {
		t.Fatal(err)
	}
	id := indexIDs(t, r)[0]
	tree, err := store.Assemble(ctx, r.storeDB, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dashboard.Tabs) == 0 || len(tree.Dashboard.Tabs[0].Items) == 0 {
		t.Fatal("the fixture's first dashboard has no tile on its first tab")
	}
	tree.Dashboard.Tabs[0].Items[0].Look.Icon = added.Ref
	if _, err := store.SaveDashboard(ctx, r.storeDB, tree.Dashboard, tree.Dashboard.Revision); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.config.DataDir, strings.TrimPrefix(added.Address, "/"))); err != nil {
		t.Fatal(err)
	}
	code, body, hdr := exportGet(t, h, "/api/config/export?dashboardId="+url.QueryEscape(id))
	if code != http.StatusOK {
		t.Fatalf("export: %d %s", code, body)
	}
	raw, err := url.PathUnescape(hdr.Get(MissingAssetsHeader))
	if err != nil {
		t.Fatal(err)
	}
	var all struct {
		Count int                 `json:"count"`
		Lists []string            `json:"lists"`
		Named []map[string]string `json:"named"`
	}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		t.Fatalf("header %q: %v", raw, err)
	}
	if all.Count != 1 || !slices.Equal(all.Lists, []string{"icons"}) {
		t.Errorf("header says %d missing in %v, want 1 in [icons]", all.Count, all.Lists)
	}
	missing := all.Named
	want := []map[string]string{{"list": "icons", "name": "Plex", "reason": store.MissingGone}}
	if len(missing) != 1 || missing[0]["list"] != want[0]["list"] || missing[0]["name"] != want[0]["name"] ||
		missing[0]["reason"] != want[0]["reason"] || len(missing[0]) != 3 {
		t.Fatalf("missing header = %v, want %v", missing, want)
	}
	f := exportedFile(t, body)
	if len(f.Pictures) != 0 {
		t.Errorf("the file carries pictures it said were missing: %v", f.Pictures)
	}
}

// Task 5.A7 (F5): however many pictures are missing, and however long their names, the header stays small enough
// for a reverse proxy (nginx allows 4 KB for all of an answer's headers by default; more and the download fails
// behind it). It still says how many are missing and every list they are in, and names the first 5 the warning names.
func TestExportTablesManyMissingPicturesFitAProxysHeaders(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	long := strings.Repeat("Ü", store.MaxNameLen-4) // each Ü is escaped as 6 characters
	var refs []string
	for i := range 200 {
		added, err := r.pictureStore().AddBackground(ctx, r.storeDB, store.NewPicture{AddedBy: store.AddedByUpload,
			Bytes: distinctPNG(t, i+1), Name: fmt.Sprintf("%s %03d", long, i)})
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, added.Ref)
		if err := os.Remove(filepath.Join(r.config.DataDir, strings.TrimPrefix(added.Address, "/"))); err != nil {
			t.Fatal(err)
		}
	}
	icon, err := r.pictureStore().AddIcon(ctx, r.storeDB, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: pngBytes(t), Name: "Plex"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.config.DataDir, strings.TrimPrefix(icon.Address, "/"))); err != nil {
		t.Fatal(err)
	}
	id := indexIDs(t, r)[0]
	tree, err := store.Assemble(ctx, r.storeDB, id)
	if err != nil {
		t.Fatal(err)
	}
	tree.Dashboard.Background = &store.Background{Kind: "slideshow", Images: refs}
	tree.Dashboard.Tabs[0].Items[0].Look.Icon = icon.Ref
	if _, err := store.SaveDashboard(ctx, r.storeDB, tree.Dashboard, tree.Dashboard.Revision); err != nil {
		t.Fatal(err)
	}
	code, body, hdr := exportGet(t, h, "/api/config/export?dashboardId="+url.QueryEscape(id))
	if code != http.StatusOK {
		t.Fatalf("export: %d %s", code, body)
	}
	value := hdr.Get(MissingAssetsHeader)
	if len(value) > 1024 {
		t.Errorf("the missing-pictures header is %d bytes, over 1 KB: a reverse proxy may refuse the download", len(value))
	}
	raw, err := url.PathUnescape(value)
	if err != nil {
		t.Fatal(err)
	}
	var all struct {
		Count int                 `json:"count"`
		Lists []string            `json:"lists"`
		Named []map[string]string `json:"named"`
	}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		t.Fatalf("header %q: %v", raw, err)
	}
	if all.Count != 201 || !slices.Equal(all.Lists, []string{"backgrounds", "icons"}) {
		t.Errorf("header says %d missing in %v, want 201 in [backgrounds icons]", all.Count, all.Lists)
	}
	if len(all.Named) == 0 || len(all.Named) > 5 {
		t.Errorf("header names %d pictures, want 1 to 5", len(all.Named))
	}
	for _, m := range all.Named {
		if m["list"] == "" || m["reason"] != store.MissingGone || !strings.HasPrefix(m["name"], long) && m["name"] != "Plex" {
			t.Errorf("named %v", m)
		}
	}
	if f := exportedFile(t, body); len(f.Pictures) != 0 {
		t.Errorf("the file carries %d pictures it said were missing", len(f.Pictures))
	}
}

// Export is JSON only, of one dashboard or all of them: a YAML export, an export with neither, and an unknown scope
// are refused.
func TestExportTablesJSONOnly(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	for _, q := range []string{"?scope=dashboards&format=yaml", "?format=json&scope=dashboards", "", "?scope=everything"} {
		code, body, hdr := exportGet(t, h, "/api/config/export"+q)
		switch q {
		case "?format=json&scope=dashboards":
			if code != http.StatusOK || hdr.Get("Content-Type") != "application/json" {
				t.Errorf("%s: %d %q", q, code, hdr.Get("Content-Type"))
			}
		default:
			if code != http.StatusBadRequest || hdr.Get("Content-Disposition") != "" {
				t.Errorf("%s: %d %s", q, code, body)
			}
		}
	}
}

// An export of every dashboard is named by the one namer, dated in the HOPS time zone (owner 2026-12-05), as the
// browser names it, with or without format=json (was TestExportConfig's scoped half, on the old copy; its unscoped
// export of everything is gone, controller 2026-12-13; phase 3.9 b12r).
func TestExportTablesAllIsNamedForTheDay(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	for _, q := range []string{"?scope=dashboards", "?scope=dashboards&format=json"} {
		code, body, hdr := exportGet(t, h, "/api/config/export"+q)
		want := `attachment; filename="hops-all-dashboards-` + time.Now().In(hopstime.Zone()).Format("2006-01-02")
		if cd := hdr.Get("Content-Disposition"); code != http.StatusOK || !strings.HasPrefix(cd, want) {
			t.Errorf("%s: %d %q (%.200s), want it to start %q", q, code, cd, body, want)
		}
	}
}
