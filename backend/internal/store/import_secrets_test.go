package store

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.9 b12s: an older file loses every password and key as it is read, in HOPS 2's shape and 3.x's alike; a
// picture the file carries is still found by its address without the key; a skipped dashboard's places aren't listed.
func TestImportSecretsStrippedAsTheFileIsRead(t *testing.T) {
	doc := configdoc.Obj{}
	if err := json.Unmarshal([]byte(`{"dashboards": [
		{"name": "Two", "iconUrl": "https://cdn.example.com/d.png?token=SECRET-D", "tabs": [
			{"name": "T", "background": {"type": "slideshow", "images": ["https://cdn.example.com/1.png?sig=SECRET-S1", "https://cdn.example.com/2.png?sig=SECRET-S2"]},
			 "groups": [{"name": "G", "iconUrl": "https://cdn.example.com/g.png?apikey=SECRET-G", "entries": [
				{"name": "Plex", "url": "https://u:SECRET-PW@plex.example.com/?X-Plex-Token=SECRET-P&a=1"}]}]}]},
		{"name": "Three", "tabs": [{"name": "T", "root": {"children": [
			{"kind": "folder", "name": "F", "content": {"children": [
				{"kind": "tile", "name": "Deep", "awayUrl": "https://away.example.com/?token=SECRET-A"}]}}]}}]}
	]}`), &doc); err != nil {
		t.Fatal(err)
	}
	s := StripDocSecrets(doc)
	raw, _ := json.Marshal(doc)
	if strings.Contains(string(raw), "SECRET") {
		t.Fatalf("a secret is left: %s", raw)
	}
	if !strings.Contains(string(raw), `https://plex.example.com/?a=1`) {
		t.Errorf("the rest of the address was lost: %s", raw)
	}
	got := []string{}
	for _, p := range s.Places {
		got = append(got, p.Dashboard+"/"+p.Kind+"/"+p.Name+":"+strings.Join(p.Address, ",")+"|"+strings.Join(p.Away, ",")+"|"+
			strings.Join(p.Icon, ",")+"|"+strings.Join(p.Background, ","))
	}
	want := []string{"Two/dashboard/Two:||token|", "Two/tab/T:|||sig", "Two/folder/G:||apikey|",
		"Two/tile/Plex:" + configdoc.LoginPart + ",X-Plex-Token|||", "Three/tile/Deep:|token||"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || s.Dashboards != 2 {
		t.Errorf("places:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if kept := onlyChosenSecrets(s, []ImportChoice{{Do: ImportSkip}, {Do: ImportAdd}}); len(kept.Places) != 1 || kept.Places[0].Name != "Deep" {
		t.Errorf("with the first dashboard skipped: %+v", kept.Places)
	}

	pics := filePictures{"https://cdn.example.com/d.png?token=SECRET-D": map[string]any{"data": "aGk="}}
	pics.stripSecrets()
	if _, ok, _ := pics.Picture("icons", "https://cdn.example.com/d.png"); !ok || len(pics) != 1 {
		t.Errorf("the carried picture isn't found by its address without the key: %v", pics)
	}
}
