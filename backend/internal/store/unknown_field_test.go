package store

import "testing"

func TestUnknownFieldSaysWhere(t *testing.T) {
	cases := []struct{ raw, field, where string }{
		{`{"id":"d","slug":"x","tabs":[]}`, "slug", "the dashboard"},
		{`{"id":"d","tabs":[{"name":"Main","order":1,"items":[]}]}`, "order", `the "Main" tab`},
		{`{"id":"d","tabs":[{"name":"Main","items":[{"kind":"folder","name":"Box","folder":{"items":[
			{"kind":"link","name":"Router","link":{"url":"http://a.lan","showStatus":true}}]}}]}]}`, "showStatus", `the tile "Router" on the "Main" tab`},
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
