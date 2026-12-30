package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The converter reads what released HOPS wrote (and the built-in Sample), nothing else (Task 9.02, A02-8): a setting
// only a 3.2 development build ever had is, in a file edited by hand, a setting HOPS doesn't know: listed as one,
// never read, and never dropped without a word.

func wantUnknown(t *testing.T, doc configdoc.Obj, id string, fields ...string) *converted {
	t.Helper()
	got := mustConvert(t, doc, nil)
	for _, field := range fields {
		if c := changeOf(t, got, id, field); c.Kind != ChangeUnknownField {
			t.Errorf("%s: %+v, want it listed as a setting HOPS doesn't know", field, c)
		}
	}
	return got
}

func TestConvertKnowsNoRemoteScriptTile(t *testing.T) {
	got := wantUnknown(t, doc3(t, `{"id": "s", "kind": "tile", "type": "sshScript", "name": "Back up", "url": "https://nas.example.com",
		"computer": "h1", "action": "backup", "showOutput": false, "whenClicked": "confirm", "stopAfterMinutes": 5, "signedInOnly": false,
		"placement": {"x": 0, "y": 0, "w": 4, "h": 4}}`, ""),
		"s", "computer", "action", "showOutput", "whenClicked", "stopAfterMinutes", "signedInOnly")
	if it := itemOf(t, got, "s"); it.Kind != KindLink || it.Link == nil || it.Link.URL != "https://nas.example.com" {
		t.Errorf("%+v, want a link tile, as every released HOPS drew it", it)
	}
	if c := changeOf(t, got, "s", "type"); c.Kind != ChangeUnknownValue || c.Reason != reasonReadLink {
		t.Errorf("its kind: %+v", c)
	}
}

func TestConvertKnowsNoCheckRulesOfATilesOwn(t *testing.T) {
	got := wantUnknown(t, doc3(t, link("a", "0", `"statusCheck": {"enabled": true, "timeoutSeconds": 5, "mustContain": "ok", "upCodes": "200"}`), ""),
		"a", "timeoutSeconds", "mustContain", "upCodes")
	if l := itemOf(t, got, "a").Link; !l.StatusCheck || l.TimeoutSeconds != nil || l.MustContain != "" || l.UpCodes != nil {
		t.Errorf("%+v, want its check on, by the dashboard's rules", l)
	}
}
