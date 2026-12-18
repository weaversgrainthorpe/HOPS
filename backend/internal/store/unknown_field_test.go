package store

import "testing"

func TestUnknownFieldSaysWhere(t *testing.T) {
	cases := []struct{ raw, field, where string }{
		{`{"id":"d","slug":"x","tabs":[]}`, "slug", "the dashboard"},
		{`{"id":"d","tabs":[{"name":"Main","order":1,"items":[]}]}`, "order", `the "Main" tab`},
		{`{"id":"d","tabs":[{"name":"Main","items":[{"kind":"folder","name":"Box","folder":{"items":[
			{"kind":"link","name":"Router","link":{"url":"http://a.lan","showStatus":true}}]}}]}]}`, "showStatus", `the tile "Router" in the folder "Box" on the "Main" tab`},
		{`{"id":"d","tabs":[{"name":"Main","items":[{"kind":"folder","name":"Box","folder":{"colour":"red","items":[]}}]}]}`, "colour", `the folder "Box" on the "Main" tab`},
		{`{"id":"d","background":{"kind":"color","value":"#000"},"tabs":[]}`, "value", "the dashboard"},
	}
	for _, c := range cases {
		field, where, ok := UnknownField([]byte(c.raw))
		if !ok || field != c.field || where != c.where {
			t.Errorf("%s: got %q %q %v, want %q %q", c.raw, field, where, ok, c.field, c.where)
		}
	}
	if _, _, ok := UnknownField([]byte(`{"id":"d","name":"n","tabs":[{"id":"t","items":[{"id":"i","kind":"link","link":{"url":"http://a.lan"}}]}]}`)); ok {
		t.Error("a dashboard of known fields was said to have an unknown one")
	}
}

func TestDashboardAnswerOnlyIsTheReadsOwnFields(t *testing.T) {
	got := DashboardAnswerOnly()
	want := []string{"display", "icons", "backgrounds", "signedOutView"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestMissingFieldSaysWhere(t *testing.T) {
	field, where, ok := MissingField([]byte(`{"id":"d","name":"D","path":"/d","position":0,"revision":1,"adminOnly":false,"tabs":[{"id":"t","name":"Main",
		"stopsStatusChecks":false,"items":[{"id":"b","kind":"folder","name":"Box","placement":{"x":0,"y":0,"w":12,"h":12},
		"folder":{"open":true,"stopsStatusChecks":false,"items":[{"id":"i","kind":"folder","name":"Inner",
		"folder":{"open":false,"stopsStatusChecks":false,"items":[]}}],"showTitle":true}}]}]}`))
	if !ok || field != "showTitle" || where != `the folder "Inner" in the folder "Box" on the "Main" tab` {
		t.Errorf("got %q %q %v, want showTitle on the inner folder", field, where, ok)
	}
	if _, _, ok := MissingField([]byte(`{"id":"d","name":"D","path":"/d","position":0,"revision":1,"adminOnly":false,"tabs":[{"id":"t","name":"Main",
		"stopsStatusChecks":false,"items":[{"id":"b","kind":"folder","name":"Box","placement":{"x":0,"y":0,"w":12,"h":12},
		"folder":{"open":true,"showTitle":false,"stopsStatusChecks":false,"items":[]}}]}]}`)); ok {
		t.Error("a folder that says showTitle false was said to leave it out")
	}
}

// A required field sent as null is left out (Go reads null as empty, so "tabs": null would save a dashboard with no
// tabs, and "items": null a tab or folder with nothing in it); an empty list is a value, as released 3.1 had it.
func TestMissingFieldNullIsLeftOut(t *testing.T) {
	for _, c := range []struct{ raw, field, where string }{
		{`{"id":"d","name":"D","path":"/d","position":0,"revision":1,"adminOnly":false,"tabs":null}`, "tabs", "the dashboard"},
		{`{"id":"d","name":"D","path":"/d","position":0,"revision":1,"adminOnly":false,"tabs":[{"id":"t","name":"Main",
			"stopsStatusChecks":false,"items":null}]}`, "items", `the "Main" tab`},
		{`{"id":"d","name":null,"path":"/d","position":0,"revision":1,"adminOnly":false,"tabs":[]}`, "name", "the dashboard"},
	} {
		field, where, ok := MissingField([]byte(c.raw))
		if !ok || field != c.field || where != c.where {
			t.Errorf("%s: got %q %q %v, want %q on %s", c.raw, field, where, ok, c.field, c.where)
		}
	}
	if f, w, ok := MissingField([]byte(`{"id":"d","name":"D","path":"/d","position":0,"revision":1,"adminOnly":false,"tabs":[]}`)); ok {
		t.Errorf("tabs [] (an empty dashboard) was said to leave out %q on %s", f, w)
	}
}
