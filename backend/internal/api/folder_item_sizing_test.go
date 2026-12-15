package api

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// A folder's itemSizing ("own": each item at its own size; "one": all at
// contentSize) and its 3 × 3 closed preview (minimisedIcon "contents9") save;
// any other itemSizing is refused by name with nothing stored; Discovery
// promote makes its folders "own" (a folder made in 3.2).

// wireFolderOf is the folder part of d's first folder (wireItemOfKind), as the tables send it.
func wireFolderOf(t *testing.T, d map[string]any) map[string]any {
	t.Helper()
	f, _ := wireItemOfKind(d, "folder")["folder"].(map[string]any)
	if f == nil {
		t.Fatalf("no folder on dashboard %v", d["id"])
	}
	return f
}

// refusedOnTables fails unless a save of dashboard dash was refused with want, word for word, in plain words, and
// the log's line logMsg names the dashboard and has logHas (the rule or the value: review 3.6c list r17, R17-2).
func refusedOnTables(t *testing.T, what string, code int, resp map[string]any, logs *bytes.Buffer, dash, want, logMsg, logHas string) {
	t.Helper()
	if code != 400 || resp["error"] != want {
		t.Fatalf("%s: %d %v, want 400 %q", what, code, resp, want)
	}
	noDeveloperWords(t, what, want)
	loggedLine(t, what, logs, logMsg, "dashboard="+dash)
	if !strings.Contains(logs.String(), logHas) {
		t.Errorf("%s: the log doesn't have %q:\n%s", what, logHas, logs)
	}
}

// On the tables: both read back from the store.
func TestPut_FolderItemSizingOwnOneSaved(t *testing.T) {
	for _, v := range []string{"own", "one"} {
		t.Run(v, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			f := wireFolderOf(t, d)
			f["itemSizing"] = v
			f["minimisedIcon"] = "contents9"
			if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
				t.Fatalf("save: %d %v", code, resp)
			}
			got := wireFolderOf(t, v3Body(t, c, "d1"))
			if got["itemSizing"] != v || got["minimisedIcon"] != "contents9" {
				t.Errorf("stored itemSizing %v minimisedIcon %v, want %s and contents9", got["itemSizing"], got["minimisedIcon"], v)
			}
		})
	}
}

// On the tables a choice HOPS doesn't know is refused naming the folder, its tab and the choice's own label; a value
// that isn't text is a page HOPS can't read. An empty one is no choice of its own, as absent is (the wire form leaves
// an unset one out): it saves, and the read leaves it out (as newItemSize's "").
func TestPut_FolderItemSizingOtherValuesRefused(t *testing.T) {
	const unknown = `Couldn't save the dashboard, nothing was changed: the folder "Group" on the "Tab" tab: its "When open, its tiles are" choice isn't one HOPS knows; choose another.`
	const unreadable = "Not saved: HOPS couldn't read what this page sent; reload the page and try again."
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	for _, tc := range []struct {
		bad                  any
		want, logMsg, logHas string
	}{
		{"each", unknown, "a dashboard change was refused", "folders.item_sizing"},
		{"<b>", unknown, "a dashboard change was refused", "folders.item_sizing"},
		{2, unreadable, "dashboard save: unreadable dashboard", "itemSizing"},
	} {
		d := v3Body(t, c, "d1")
		wireFolderOf(t, d)["itemSizing"] = tc.bad
		logs := problemLog(t)
		code, resp := v3Put(c, "d1", d, d["revision"])
		what := fmt.Sprintf("itemSizing %#v", tc.bad)
		refusedOnTables(t, what, code, resp, logs, "d1", tc.want, tc.logMsg, tc.logHas)
		assertNothingChanged(t, db, before, what)
	}
	d := v3Body(t, c, "d1")
	wireFolderOf(t, d)["itemSizing"] = ""
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("an empty itemSizing: %d %v", code, resp)
	}
	if got, has := wireFolderOf(t, v3Body(t, c, "d1"))["itemSizing"]; has {
		t.Fatalf("an empty itemSizing was kept as %q", got)
	}
}
