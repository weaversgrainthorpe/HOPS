package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A name in a message reads as it was typed, in quotes: never with code escapes for a quote, a backslash, a no-break
// space (sites' own page titles hold them) or the joiners inside an emoji.
func TestNamesInMessagesReadAsTyped(t *testing.T) {
	const name = "Dad's \"Big\" C:\\Media 👨‍👩‍👧 My\u00a0Lab"
	const want = `"` + name + `"`
	long := strings.Repeat("x", maxDescriptionRunes+1)
	said := map[string]string{
		"an address another dashboard has": fmt.Sprint(pathClash([]store.IndexEntry{{ID: "other", Name: name, Path: "/home"}}, "", "/home").body["detail"]),
		"a text too long": fmt.Sprint(dashboardBounds(&store.Dashboard{ID: "d", Name: "Home", Path: "/home", Tabs: []*store.Tab{{ID: "t", Name: "Main",
			Items: []*store.Item{{ID: "i", Kind: store.KindLink, Name: name, Description: long}}}}}, nil, store.NameInEditMode).body["error"]),
		"a new dashboard's address": validatePromoteTarget(&promoteTarget{NewDashboard: &newDashboardInput{Name: name, Path: "/api/x"}, NewTab: &newNamedInput{Name: "T"}}).Error(),
		"a row's settings":          fmt.Sprint(rowTileRefusal(name, "http://192.0.2.5/", "no").body["error"]),
		"a row already a tile":      resultAddedWords(&store.ResultAdded{Name: name, URL: "http://192.0.2.5/"}),
		"an icon not fetched again": pageIconNote(name, "no"),
		"an icon HOPS can't use":    pageIconUnusableNote(name),
	}

	// Discovery's Add: a row that is a tile already, and a tab that is gone.
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	say := func(what string, method, path string, body any, status int) {
		t.Helper()
		code, answer := send(t, h, method, path, body, session, csrf)
		if code != status {
			t.Fatalf("%s: %d %v, want %d", what, code, answer, status)
		}
		said[what] = fmt.Sprint(answer["error"])
	}
	ids := latestRows(t, r, store.NewResult{Name: name, URL: "http://192.0.2.5/"}, store.NewResult{Name: name, URL: "http://192.0.2.6/"})
	editRow(t, r, ids[1], store.Edits{URL: "http://192.0.2.5/"})
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[0]), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	say("a ticked row at a tile's address", http.MethodPost, scanAddPath, scanAddBody(labTab, ids[1]), http.StatusConflict)
	lab := wireOf(t, h, session, "lab")
	lab["name"] = name
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/lab", saveBody(lab, lab["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("rename: %d %v", code, body)
	}
	say("a tab that is gone", http.MethodPost, scanAddPath, scanAddBody(map[string]any{"dashboardId": "lab", "tabId": "gone"}, ids[1]), http.StatusBadRequest)

	// Save as a new dashboard once HOPS's 50 numbers for the name are taken.
	lab = wireOf(t, h, session, "lab")
	for code := http.StatusOK; code == http.StatusOK; {
		var answer map[string]any
		if code, answer = send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(lab), session, csrf); code != http.StatusOK {
			said["every name taken"] = fmt.Sprint(answer["error"])
		}
	}
	for what, text := range said {
		if !strings.Contains(text, want) {
			t.Errorf("%s: %s\ndoesn't hold %s", what, text, want)
		}
	}
}
